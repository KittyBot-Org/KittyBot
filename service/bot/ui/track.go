package ui

import (
	"fmt"
	"strings"

	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavasrc-plugin"
)

// FormatTrack formats a track as markdown, linking the artist and album when LavaSrc provides them.
func FormatTrack(track lavalink.Track, position lavalink.Duration) string {
	var lavasrcInfo lavasrc.TrackInfo
	_ = track.PluginInfo.Unmarshal(&lavasrcInfo)

	title := strings.TrimPrefix(strings.TrimPrefix(track.Info.Title, "https://"), "http://")
	formatted := fmt.Sprintf("`%s`", title)
	if track.Info.URI != nil {
		formatted = fmt.Sprintf("[`%s`](<%s>)", title, *track.Info.URI)
	}

	if track.Info.Author != "" && track.Info.Author != "Unknown Author" {
		if lavasrcInfo.ArtistURL != "" {
			formatted += fmt.Sprintf(" - [`%s`](<%s>)", track.Info.Author, lavasrcInfo.ArtistURL)
		} else {
			formatted += fmt.Sprintf(" - `%s`", track.Info.Author)
		}
	}

	switch {
	case track.Info.IsStream:
		formatted += " `LIVE`"
	case position > 0:
		formatted += fmt.Sprintf(" `%s/%s`", FormatDuration(position), FormatDuration(track.Info.Length))
	default:
		formatted += fmt.Sprintf(" `%s`", FormatDuration(track.Info.Length))
	}

	if lavasrcInfo.AlbumName != "" {
		if lavasrcInfo.AlbumURL != "" {
			formatted += fmt.Sprintf(" - [`%s`](<%s>)", lavasrcInfo.AlbumName, lavasrcInfo.AlbumURL)
		} else {
			formatted += fmt.Sprintf(" - `%s`", lavasrcInfo.AlbumName)
		}
	}
	return formatted
}

// TrackArtwork returns the track's artwork, falling back to the LavaSrc artist artwork.
func TrackArtwork(track lavalink.Track) string {
	if track.Info.ArtworkURL != nil && *track.Info.ArtworkURL != "" {
		return *track.Info.ArtworkURL
	}
	var lavasrcInfo lavasrc.TrackInfo
	_ = track.PluginInfo.Unmarshal(&lavasrcInfo)
	return lavasrcInfo.ArtistArtworkURL
}

// FormatPlaylist returns the playlist type (playlist, album, artist, ...) and its formatted name.
func FormatPlaylist(playlist lavalink.Playlist) (string, string) {
	var lavasrcInfo lavasrc.PlaylistInfo
	_ = playlist.PluginInfo.Unmarshal(&lavasrcInfo)

	playlistType := "playlist"
	if lavasrcInfo.Type != "" {
		playlistType = string(lavasrcInfo.Type)
	}

	name := playlist.Info.Name
	if lavasrcInfo.Type == lavasrc.PlaylistTypeArtist {
		name = lavasrcInfo.Author
	} else if lavasrcInfo.Author != "" {
		name = lavasrcInfo.Author + " - " + name
	}
	if lavasrcInfo.URL != "" {
		return playlistType, fmt.Sprintf("[`%s`](<%s>)", name, lavasrcInfo.URL)
	}
	return playlistType, fmt.Sprintf("`%s`", name)
}

func FormatDuration(duration lavalink.Duration) string {
	if duration == 0 {
		return "00:00"
	}
	return fmt.Sprintf("%02d:%02d", duration.Minutes(), duration.SecondsPart())
}

func Trim(s string, length int) string {
	r := []rune(s)
	if len(r) > length {
		return string(r[:length-1]) + "…"
	}
	return s
}
