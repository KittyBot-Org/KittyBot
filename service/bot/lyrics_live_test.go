package bot

import (
	"testing"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

func TestLyricsLine(t *testing.T) {
	lines := []botwire.LyricsLine{{Start: 1000}, {Start: 3000}, {Start: 3000}, {Start: 8000}}
	tests := []struct {
		position int64
		want     int
	}{
		{0, -1},
		{999, -1},
		{1000, 0},
		{2999, 0},
		// Lines starting together: the last of them.
		{3000, 2},
		{9000, 3},
	}
	for _, tt := range tests {
		if got := LyricsLine(lines, tt.position); got != tt.want {
			t.Errorf("at %d: got %d, want %d", tt.position, got, tt.want)
		}
	}
	if got := LyricsLine(nil, 5000); got != -1 {
		t.Errorf("no lines: got %d, want -1", got)
	}
}
