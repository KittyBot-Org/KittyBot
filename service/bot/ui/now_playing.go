package ui

import (
	"fmt"
	"strings"

	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavasrc-plugin"
	"github.com/disgoorg/snowflake/v2"
)

// sourceNames maps Lavalink source names to how they're shown.
var sourceNames = map[string]string{
	"youtube":     "YouTube",
	"spotify":     "Spotify",
	"applemusic":  "Apple Music",
	"deezer":      "Deezer",
	"soundcloud":  "SoundCloud",
	"tidal":       "Tidal",
	"qobuz":       "Qobuz",
	"yandexmusic": "Yandex Music",
	"vkmusic":     "VK Music",
	"bandcamp":    "Bandcamp",
	"twitch":      "Twitch",
	"vimeo":       "Vimeo",
	"http":        "Link",
	"local":       "File",
}

// NowPlaying is the card shown for the track a player is playing.
type NowPlaying struct {
	Track lavalink.Track
	// Paused labels the card as paused instead of playing.
	Paused bool
	// Requester is the user who queued the track, if known.
	Requester snowflake.ID
}

// String formats the card as markdown: a small state label, the title as a heading, the artist and album, and a footer with the length, source and requester.
func (n NowPlaying) String() string {
	var lavasrcInfo lavasrc.TrackInfo
	_ = n.Track.PluginInfo.Unmarshal(&lavasrcInfo)

	label := Icon(IconMusic) + " Now playing"
	if n.Paused {
		label = Icon(IconPause) + " Paused"
	}

	var b strings.Builder
	b.WriteString("-# " + label + "\n")

	title := strings.TrimPrefix(strings.TrimPrefix(n.Track.Info.Title, "https://"), "http://")
	b.WriteString("### " + link(Trim(title, 80), n.Track.Info.URI) + "\n")

	var details []string
	if author := n.Track.Info.Author; author != "" && author != "Unknown Author" {
		details = append(details, "**"+linkString(author, lavasrcInfo.ArtistURL)+"**")
	}
	if lavasrcInfo.AlbumName != "" {
		details = append(details, linkString(lavasrcInfo.AlbumName, lavasrcInfo.AlbumURL))
	}
	if len(details) > 0 {
		b.WriteString(strings.Join(details, " · ") + "\n")
	}

	length := FormatDuration(n.Track.Info.Length)
	if n.Track.Info.IsStream {
		length = Icon(IconLive) + " LIVE"
	}
	footer := []string{length}
	if name, ok := sourceNames[n.Track.Info.SourceName]; ok {
		footer = append(footer, name)
	} else if n.Track.Info.SourceName != "" {
		footer = append(footer, n.Track.Info.SourceName)
	}
	if n.Requester != 0 {
		footer = append(footer, fmt.Sprintf("requested by <@%d>", n.Requester))
	}
	b.WriteString("-# " + strings.Join(footer, " · "))

	return b.String()
}

// link returns text as a markdown link to uri, or as plain text when there's no uri.
func link(text string, uri *string) string {
	if uri == nil {
		return escapeMarkdown(text)
	}
	return linkString(text, *uri)
}

// linkString returns text as a markdown link to uri, or as plain text when uri is empty.
func linkString(text string, uri string) string {
	if uri == "" {
		return escapeMarkdown(text)
	}
	return fmt.Sprintf("[%s](<%s>)", escapeMarkdown(text), uri)
}

var markdownEscaper = strings.NewReplacer(
	`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, "[", `\[`, "]", `\]`, ">", `\>`, "#", `\#`,
)

// escapeMarkdown escapes the characters Discord would read as markdown.
func escapeMarkdown(s string) string {
	return markdownEscaper.Replace(s)
}
