package bot

import (
	"testing"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/sponsorblock-plugin"
)

func TestSegmentsFollowTheSong(t *testing.T) {
	b := &Bot{}
	player := &disgolink.Player{GuildID: 1, Track: &lavalink.Track{Encoded: "a"}}
	b.onSegmentsLoaded(player, 1, []sponsorblock.Segment{
		{Category: sponsorblock.SegmentCategoryOutro, Start: 60 * lavalink.Second, End: 70 * lavalink.Second},
		{Category: sponsorblock.SegmentCategorySponsor, Start: 10 * lavalink.Second, End: 20 * lavalink.Second},
	})
	got := b.Segments(player)
	if len(got) != 2 || got[0].Label != "Sponsors" || got[0].Start != 10_000 || got[0].End != 20_000 || got[1].Label != "Outros" {
		t.Fatalf("segments of the playing song: %+v", got)
	}
	player.Track = &lavalink.Track{Encoded: "b"}
	if got = b.Segments(player); got != nil {
		t.Errorf("the next song got the segments of the one before: %+v", got)
	}
}

// TestSegmentSkippedMovesThePlayer skips a segment, which Lavalink does on its own.
func TestSegmentSkippedMovesThePlayer(t *testing.T) {
	_, node := newFakeQueue(t)
	b := &Bot{Lavalink: node.Client}
	player := node.Client.PlayerOnNode(node, 1)
	player.Track = &lavalink.Track{Info: lavalink.TrackInfo{Length: 300 * lavalink.Second}}
	player.State.Position, player.State.Time = 10*lavalink.Second, lavalink.Timestamp{Time: time.Now()}

	b.onSegmentSkipped(player, sponsorblock.Segment{Start: 10 * lavalink.Second, End: 40 * lavalink.Second})
	if got := b.SongPosition(player); got < 40*lavalink.Second || got > 41*lavalink.Second {
		t.Errorf("position after the skip = %s, want 40s", got)
	}
	// Live lyrics read the player's own position.
	if got := player.Position(); got < 40*lavalink.Second || got > 41*lavalink.Second {
		t.Errorf("the player's position after the skip = %s, want 40s", got)
	}
}
