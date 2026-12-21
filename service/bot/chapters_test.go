package bot

import (
	"testing"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/sponsorblock-plugin"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

func TestCurrentChapter(t *testing.T) {
	chapters := []botwire.Chapter{{Start: 0}, {Start: 60_000}, {Start: 120_000}}
	tests := map[lavalink.Duration]int{
		0:                    0,
		59 * lavalink.Second: 0,
		60 * lavalink.Second: 1,
		10 * lavalink.Minute: 2,
	}
	for position, want := range tests {
		if got := CurrentChapter(chapters, position); got != want {
			t.Errorf("CurrentChapter at %s = %d, want %d", position, got, want)
		}
	}
	if got := CurrentChapter([]botwire.Chapter{{Start: 5_000}}, 0); got != -1 {
		t.Errorf("before the first chapter got %d, want -1", got)
	}
}

func TestChaptersFollowTheSong(t *testing.T) {
	b := &Bot{}
	player := &disgolink.Player{GuildID: 1, Track: &lavalink.Track{Encoded: "a"}}
	b.onChaptersLoaded(player, 1, []sponsorblock.Chapter{{Name: "Intro", Start: 0, End: 30 * lavalink.Second}})
	if got := b.Chapters(player); len(got) != 1 || got[0].Name != "Intro" || got[0].End != 30_000 {
		t.Fatalf("chapters of the playing song: %+v", got)
	}
	player.Track = &lavalink.Track{Encoded: "b"}
	if got := b.Chapters(player); got != nil {
		t.Errorf("the next song got the chapters of the one before: %+v", got)
	}
}

func TestChaptersFailedFollowTheSong(t *testing.T) {
	b := &Bot{}
	player := &disgolink.Player{GuildID: 1, Track: &lavalink.Track{Encoded: "a"}}
	if b.ChaptersFailed(player) {
		t.Fatal("failed before anything loaded")
	}
	b.onChaptersLoadFailed(player, 1, "boom")
	if !b.ChaptersFailed(player) || b.Chapters(player) != nil {
		t.Fatal("the failure isn't kept for the playing song")
	}
	player.Track = &lavalink.Track{Encoded: "b"}
	if b.ChaptersFailed(player) {
		t.Error("the next song got the failure of the one before")
	}
	b.onChaptersLoaded(player, 1, nil)
	if b.ChaptersFailed(player) {
		t.Error("loaded chapters still count as failed")
	}
}
