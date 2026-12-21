package bot

import (
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/disgoorg/sponsorblock-plugin"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

// YouTube videos can have chapters, which the SponsorBlock plugin loads once a song starts. The player shows them and
// jumps to them.

// trackChapters are the chapters of the song that played when they loaded.
type trackChapters struct {
	encoded  string
	chapters []botwire.Chapter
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

// Chapters are the chapters of the playing song, none when it has none or they didn't load.
func (b *Bot) Chapters(player *disgolink.Player) []botwire.Chapter {
	if player == nil || player.Track == nil {
		return nil
	}
	stored, ok := b.chapters.Load(player.GuildID)
	if !ok {
		return nil
	}
	// They are of an earlier song until the playing one's load.
	if found := stored.(trackChapters); found.encoded == player.Track.Encoded {
		return found.chapters
	}
	return nil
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
