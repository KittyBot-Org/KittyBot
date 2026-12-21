package bot

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/disgoorg/lavalyrics-plugin"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

// Lyrics come from the LavaLyrics plugin of the music servers, which asks the sources LavaSrc knows in the order the
// music servers set, LRCLIB first. The bot skips the track's own source, so a Spotify song doesn't ask Spotify before
// LRCLIB. Synced lyrics say when each line is sung, which the website's player follows along.

// lyricsAge is how long the bot remembers a song's lyrics, or that it has none.
const lyricsAge = 30 * time.Minute

// ErrNoMusicServer is returned when no music server can answer.
var ErrNoMusicServer = errors.New("no music server is available right now")

// Lyrics finds the lyrics of the encoded track, nil when nobody has any.
func (b *Bot) Lyrics(ctx context.Context, encoded string) (*botwire.Lyrics, error) {
	return b.lyrics.Get(encoded, func() (*botwire.Lyrics, error) {
		node := b.Lavalink.BestNode()
		if node == nil {
			return nil, ErrNoMusicServer
		}
		// The lyrics are remembered for everyone, so they don't end with the request that asked first.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		// skipTrackSource leaves the track's own source out, so the music servers' order decides, LRCLIB first.
		lyrics, err := lavalyrics.GetLyrics(ctx, node.Rest, encoded, true)
		if err != nil {
			// LavaLyrics answers a song nobody has lyrics for with a 404.
			if IsNotFound(err) {
				return nil, nil
			}
			return nil, err
		}
		return wireLyrics(lyrics), nil
	})
}

// wireLyrics turns LavaLyrics' lyrics into the bot's, nil when there are none.
func wireLyrics(lyrics *lavalyrics.Lyrics) *botwire.Lyrics {
	if lyrics == nil {
		return nil
	}
	wire := &botwire.Lyrics{
		Source:   lyrics.SourceName,
		Provider: lyrics.Provider,
		Text:     strings.TrimSpace(lyrics.Text),
		Lines:    []botwire.LyricsLine{},
	}
	var text []string
	for _, line := range lyrics.Lines {
		wire.Lines = append(wire.Lines, botwire.LyricsLine{
			Start:    line.Timestamp.Milliseconds(),
			Duration: line.Duration.Milliseconds(),
			Line:     line.Line,
		})
		text = append(text, line.Line)
	}
	// Some sources only have the lines.
	if wire.Text == "" {
		wire.Text = strings.TrimSpace(strings.Join(text, "\n"))
	}
	if wire.Text == "" {
		return nil
	}
	return wire
}

func (b *Bot) onLyrics(ctx context.Context, request botwire.LyricsRequest) botwire.LyricsResponse {
	if request.Track == "" {
		return botwire.LyricsResponse{Error: playerError(botwire.ErrorBadRequest, "Tell me which song")}
	}
	lyrics, err := b.Lyrics(ctx, request.Track)
	if errors.Is(err, ErrNoMusicServer) {
		return botwire.LyricsResponse{Error: playerError(botwire.ErrorFailed, "No music server is available right now")}
	}
	if err != nil {
		slog.ErrorContext(ctx, "failed to get lyrics", tint.Err(err))
		return botwire.LyricsResponse{Error: playerError(botwire.ErrorFailed, "Failed to get the lyrics, please try again")}
	}
	return botwire.LyricsResponse{Lyrics: lyrics}
}
