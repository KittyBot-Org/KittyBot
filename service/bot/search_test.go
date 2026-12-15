package bot

import (
	"testing"

	"github.com/disgoorg/disgolink/v4/lavalink"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

func TestCollectionQuery(t *testing.T) {
	for query, want := range map[string]string{
		SearchQuery("sleep token", ""):            "ytmsearch:sleep token",
		SearchQuery("sleep token", "spsearch"):    "spsearch:sleep token",
		SearchQuery("ytmsearch:a: b", "spsearch"): "ytmsearch:a: b",
		SearchQuery("sleep token", "scsearch"):    "",
		SearchQuery("sleep token", "dzisrc"):      "",
		"https://open.spotify.com/album/x":        "",
	} {
		if got, ok := collectionQuery(query); got != want || ok != (want != "") {
			t.Errorf("collectionQuery(%q) = %q, %t, want %q", query, got, ok, want)
		}
	}
}

func TestNewCollection(t *testing.T) {
	playlist := func(name string, info string) lavalink.Playlist {
		return lavalink.Playlist{Info: lavalink.PlaylistInfo{Name: name}, PluginInfo: lavalink.RawData(info)}
	}
	album, ok := newCollection("album", playlist("Even In Arcadia", `{"url":"https://x/1","author":"Sleep Token","totalTracks":10,"artworkUrl":"https://x/a.jpg"}`))
	if want := (botwire.Collection{Type: "album", Name: "Even In Arcadia", Author: "Sleep Token", URL: "https://x/1", ArtworkURL: "https://x/a.jpg", Tracks: 10}); !ok || album != want {
		t.Errorf("album = %#v, %t", album, ok)
	}
	artist, ok := newCollection("artist", playlist("Sleep Token's Top Tracks", `{"url":"https://x/2","author":"Unknown Author","totalTracks":null}`))
	if want := (botwire.Collection{Type: "artist", Name: "Sleep Token", URL: "https://x/2"}); !ok || artist != want {
		t.Errorf("artist = %#v, %t", artist, ok)
	}
	if _, ok = newCollection("album", playlist("No link", `{}`)); ok {
		t.Error("an album without a link can't be opened")
	}
}
