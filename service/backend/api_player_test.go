package backend

import (
	"testing"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

func TestWithoutMutes(t *testing.T) {
	player := &botwire.Player{DJ: &botwire.DJMode{Enabled: true, Muted: []botwire.Mute{{UserID: 1}}}}
	stripped := withoutMutes(player)
	if len(stripped.DJ.Muted) != 0 || !stripped.DJ.Enabled {
		t.Errorf("stripped = %#v", stripped.DJ)
	}
	if len(player.DJ.Muted) != 1 {
		t.Error("changed the player itself")
	}
}
