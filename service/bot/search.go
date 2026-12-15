package bot

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavasearch-plugin"
	"github.com/disgoorg/lavasrc-plugin"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

// collectionSources are where LavaSearch finds albums, artists and playlists for a search on a source. YouTube itself
// only has videos, so YouTube Music stands in for it. Other sources, like SoundCloud, only have songs.
var collectionSources = map[string]string{
	"ytsearch":  "ytmsearch",
	"ytmsearch": "ytmsearch",
	"spsearch":  "spsearch",
	"amsearch":  "amsearch",
	"dzsearch":  "dzsearch",
}

// collectionsTimeout is how long a search waits for albums, artists and playlists, which it can do without.
const collectionsTimeout = 5 * time.Second

var sourcePattern = regexp.MustCompile(`^([a-z]{2,3}search):(.+)$`)

// collectionQuery turns a search, see SearchQuery, into the one to find collections with. ok is false for links and
// for sources without any.
func collectionQuery(query string) (string, bool) {
	match := sourcePattern.FindStringSubmatch(query)
	if match == nil {
		return "", false
	}
	source, ok := collectionSources[match[1]]
	if !ok {
		return "", false
	}
	return source + ":" + match[2], true
}

// SearchCollections finds songs, albums, artists and playlists with LavaSearch. It finds nothing for links and sources
// without collections, and may find fewer songs than searching for songs alone. source is the search prefix for plain text.
func SearchCollections(ctx context.Context, node *disgolink.Node, query string, source string) ([]lavalink.Track, []botwire.Collection, error) {
	query, ok := collectionQuery(SearchQuery(query, source))
	if !ok {
		return nil, nil, nil
	}
	// Asking for texts too makes Spotify fail.
	types := []lavasearch.SearchType{lavasearch.SearchTypeTrack, lavasearch.SearchTypeAlbum, lavasearch.SearchTypeArtist, lavasearch.SearchTypePlaylist}
	result, err := lavasearch.LoadSearch(ctx, node.Rest, query, types)
	// YouTube Music now and then answers with something LavaSrc can't read, and asking again works.
	var lavalinkErr lavalink.Error
	if errors.As(err, &lavalinkErr) {
		result, err = lavasearch.LoadSearch(ctx, node.Rest, query, types)
	}
	if errors.Is(err, lavasearch.ErrEmptySearchResult) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var collections []botwire.Collection
	for _, found := range []struct {
		collectionType string
		playlists      []lavalink.Playlist
	}{{"album", result.Albums}, {"artist", result.Artists}, {"playlist", result.Playlists}} {
		for _, playlist := range found.playlists[:min(len(found.playlists), searchResults)] {
			if collection, ok := newCollection(found.collectionType, playlist); ok {
				collections = append(collections, collection)
			}
		}
	}
	return result.Tracks, collections, nil
}

// newCollection describes a found album, artist or playlist. Its songs load by its link, so ok is false without one.
func newCollection(collectionType string, playlist lavalink.Playlist) (botwire.Collection, bool) {
	var info lavasrc.PlaylistInfo
	_ = playlist.PluginInfo.Unmarshal(&info)
	if info.URL == "" {
		return botwire.Collection{}, false
	}
	collection := botwire.Collection{
		Type:       collectionType,
		Name:       playlist.Info.Name,
		Author:     info.Author,
		URL:        info.URL,
		ArtworkURL: info.ArtworkURL,
		Tracks:     info.TotalTracks,
	}
	if collection.Author == "Unknown Author" {
		collection.Author = ""
	}
	if collectionType == "artist" {
		// Their songs are the top tracks, and the name says so instead of who they are.
		collection.Name = strings.TrimSuffix(collection.Name, "'s Top Tracks")
		collection.Author = ""
	}
	return collection, true
}

// collectionsAsync looks for collections while the songs are searched. They are an extra, so without them, because it
// failed or took too long, the search still works.
func collectionsAsync(ctx context.Context, node *disgolink.Node, query string, source string) <-chan []botwire.Collection {
	found := make(chan []botwire.Collection, 1)
	go func() {
		ctx, cancel := context.WithTimeout(ctx, collectionsTimeout)
		defer cancel()
		_, collections, err := SearchCollections(ctx, node, query, source)
		if err != nil {
			slog.WarnContext(ctx, "failed to search albums, artists and playlists", slog.String("query", query), tint.Err(err))
		}
		found <- collections
	}()
	return found
}
