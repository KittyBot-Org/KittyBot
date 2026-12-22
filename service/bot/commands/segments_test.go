package commands

import (
	"testing"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

func TestSegmentLine(t *testing.T) {
	// The second starts within the first, so 5 of its seconds are counted already.
	got := segmentLine([]botwire.Segment{
		{Label: "Sponsors", Start: 0, End: 20_000},
		{Label: "Intros", Start: 15_000, End: 30_000},
		{Label: "Sponsors", Start: 60_000, End: 90_000},
	})
	if want := "-# SponsorBlock skips 01:00 · Sponsors, Intros"; got != want {
		t.Errorf("segmentLine = %q, want %q", got, want)
	}
}
