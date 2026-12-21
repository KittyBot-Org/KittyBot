package bot

import (
	"log/slog"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/disgoorg/sponsorblock-plugin"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

// YouTube videos can have chapters, which the SponsorBlock plugin loads once a song starts. The player shows them and
// jumps to them, or that they couldn't be loaded.

// trackChapters are the chapters of the song that played when they loaded, or that they failed to load for it.
type trackChapters struct {
	encoded  string
	chapters []botwire.Chapter
	failed   bool
}

// onChaptersLoaded keeps the chapters of the playing song.
func (b *Bot) onChaptersLoaded(player *disgolink.Player, guildID snowflake.ID, chapters []sponsorblock.Chapter) {
	if player == nil || player.Track == nil {
		return
	}
	loaded := make([]botwire.Chapter, len(chapters))
	for i, chapter := range chapters {
		loaded[i] = botwire.Chapter{Name: chapter.Name, Start: chapter.Start.Milliseconds(), End: chapter.End.Milliseconds()}
	}
	b.chapters.Store(guildID, trackChapters{encoded: player.Track.Encoded, chapters: loaded})
}

// onChaptersLoadFailed keeps that the chapters of the playing song couldn't be loaded.
func (b *Bot) onChaptersLoadFailed(player *disgolink.Player, guildID snowflake.ID, message string) {
	if player == nil || player.Track == nil {
		return
	}
	slog.Warn("failed to load the chapters", slog.String("guild_id", guildID.String()), slog.String("track", player.Track.Info.Identifier), slog.String("err", message))
	b.chapters.Store(guildID, trackChapters{encoded: player.Track.Encoded, failed: true})
}

// playingChapters are the chapters stored for the playing song, false when there are none for it yet.
func (b *Bot) playingChapters(player *disgolink.Player) (trackChapters, bool) {
	if player == nil || player.Track == nil {
		return trackChapters{}, false
	}
	stored, ok := b.chapters.Load(player.GuildID)
	if !ok {
		return trackChapters{}, false
	}
	// They are of an earlier song until the playing one's load.
	found := stored.(trackChapters)
	return found, found.encoded == player.Track.Encoded
}

// Chapters are the chapters of the playing song, none when it has none or they didn't load.
func (b *Bot) Chapters(player *disgolink.Player) []botwire.Chapter {
	found, ok := b.playingChapters(player)
	if !ok {
		return nil
	}
	return found.chapters
}

// ChaptersFailed reports whether the playing song's chapters couldn't be loaded.
func (b *Bot) ChaptersFailed(player *disgolink.Player) bool {
	found, ok := b.playingChapters(player)
	return ok && found.failed
}

// CurrentChapter is the index of the chapter at the position, -1 when there is none.
func CurrentChapter(chapters []botwire.Chapter, position lavalink.Duration) int {
	ms := position.Milliseconds()
	for i := len(chapters) - 1; i >= 0; i-- {
		if chapters[i].Start <= ms {
			return i
		}
	}
	return -1
}
