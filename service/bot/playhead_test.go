package bot

import (
	"testing"
	"time"

	"github.com/disgoorg/disgolink/v4/lavalink"
)

// TestSongPosition plays a song at changing speeds. Lavalink counts the seconds it played, and starts over at a seek.
func TestSongPosition(t *testing.T) {
	queue, node := newFakeQueue(t)
	b := &Bot{Lavalink: node.Client}
	player := node.Client.PlayerOnNode(node, 1)
	player.Track = &lavalink.Track{Info: lavalink.TrackInfo{Length: 300 * lavalink.Second}}
	// reports is Lavalink's next update.
	reports := func(seconds lavalink.Duration) {
		player.State.Position, player.State.Time = seconds*lavalink.Second, lavalink.Timestamp{Time: time.Now()}
	}
	expect := func(seconds lavalink.Duration) {
		t.Helper()
		if off := b.SongPosition(player) - seconds*lavalink.Second; off < -lavalink.Second || off > 2*lavalink.Second {
			t.Errorf("position = %s, want %ds", b.SongPosition(player), seconds)
		}
	}
	speed := func(speed float64, rate float64) {
		t.Helper()
		if err := b.SetFilters(t.Context(), player, lavalink.Filters{Timescale: &lavalink.Timescale{Speed: speed, Pitch: 1, Rate: rate}}); err != nil {
			t.Fatal(err)
		}
	}

	b.moved(player, b.playheads.started(1))
	reports(60)
	expect(60)
	// The 5 seconds that were ready still play at the old speed.
	speed(2, 1)
	expect(60)
	reports(63)
	expect(63)
	if _, speed, next := b.songProgress(player); speed != 1 || next < lavalink.Second || next > 3*lavalink.Second {
		t.Errorf("before the change: speed = %v, next = %s", speed, next)
	}
	reports(70)
	expect(75)
	if _, speed, next := b.songProgress(player); speed != 2 || next != 0 {
		t.Errorf("after the change: speed = %v, next = %s", speed, next)
	}
	// Two changes right after each other, where the first is only heard for a moment.
	speed(4, 1)
	reports(71)
	speed(0.5, 1)
	reports(80)
	// 5s at 2x, 1s at 4x and 4s at half the speed.
	expect(91)
	if len(queue.seeks) != 0 {
		t.Errorf("seeks = %v", queue.seeks)
	}
	// A seek drops what was ready, so the speed is the new one right away.
	speed(1, 2)
	if err := b.Seek(t.Context(), player, 200*lavalink.Second); err != nil {
		t.Fatal(err)
	}
	expect(200)
	// An update from before the seek doesn't move it back.
	reports(130)
	expect(200)
	reports(210)
	expect(220)
	// The next song starts over, at the speed that is still set.
	b.moved(player, b.playheads.started(1))
	reports(20)
	expect(40)
	b.playheads.startAt(1, 50*lavalink.Second)
	b.moved(player, b.playheads.started(1))
	reports(60)
	expect(70)
	reports(9999)
	expect(300)
}
