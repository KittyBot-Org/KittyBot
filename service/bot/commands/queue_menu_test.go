package commands

import (
	"strings"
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

func TestFindMoveRef(t *testing.T) {
	track := func(identifier string) lavalink.Track {
		return lavalink.Track{Info: lavalink.TrackInfo{SourceName: "http", Identifier: identifier}}
	}
	tracks := []lavalink.Track{track("https://example.com/a.mp3"), track("b"), track("c")}
	ref := moveRef(0, tracks[0])
	if strings.Contains(ref, "/") {
		t.Fatalf("moveRef %q has a slash, which the modal's route can't take", ref)
	}
	if got := findMoveRef(tracks, ref); got != 0 {
		t.Fatalf("findMoveRef = %d, want 0", got)
	}
	// The song moved up since.
	if got := findMoveRef(tracks[1:], moveRef(2, tracks[2])); got != 1 {
		t.Fatalf("findMoveRef after a move = %d, want 1", got)
	}
	if got := findMoveRef(tracks[1:], ref); got != -1 {
		t.Fatalf("findMoveRef of a song that left = %d, want -1", got)
	}
}
