package commands

import (
	"testing"

	"github.com/disgoorg/disgolink/v4/lavalink"
)

func TestFindTrackRef(t *testing.T) {
	track := func(id string) lavalink.Track { return lavalink.Track{Info: lavalink.TrackInfo{Identifier: id}} }
	tracks := []lavalink.Track{track("a"), track("b"), track("c")}

	if got := findTrackRef(tracks, trackRef(1, tracks[1])); got != 1 {
		t.Errorf("same position: got %d, want 1", got)
	}
	// "a" was removed since the menu was drawn, so "c" moved from 2 to 1.
	if got := findTrackRef(tracks[1:], trackRef(2, tracks[2])); got != 1 {
		t.Errorf("moved: got %d, want 1", got)
	}
	if got := findTrackRef(tracks[1:], trackRef(0, tracks[0])); got != -1 {
		t.Errorf("removed: got %d, want -1", got)
	}
	if got := findTrackRef(tracks, "junk"); got != -1 {
		t.Errorf("junk: got %d, want -1", got)
	}
}
