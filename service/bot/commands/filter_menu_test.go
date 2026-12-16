package commands

import (
	"strings"
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgolink/v4/lavalink"

	"github.com/kittybot-org/kittybot/internal/db"
	"github.com/kittybot-org/kittybot/internal/filters"
)

// TestFilterEditor checks that every button does something, and that Discord takes the message.
func TestFilterEditor(t *testing.T) {
	for _, current := range []lavalink.Filters{{}, filters.Presets[0].Filters, {Equalizer: &lavalink.Equalizer{0.9}}} {
		ids, buttons := map[string]bool{}, 0
		container := filterEditor(current, []db.FilterPreset{{ID: 1, Name: "Mine", Filters: current}, {ID: 2, Name: "Same", Filters: current}}, "https://example.com/player/1")[0].(discord.ContainerComponent)
		for _, component := range container.Components {
			row, ok := component.(discord.ActionRowComponent)
			if !ok {
				continue
			}
			for _, item := range row.Components {
				id := item.(interface{ GetCustomID() string }).GetCustomID()
				if ids[id] {
					t.Errorf("%s is there twice", id)
				}
				ids[id] = true
				if edit, ok := strings.CutPrefix(id, filterEditID); ok {
					buttons++
					if _, ok := filters.Edit(current, edit); !ok {
						t.Errorf("button %s does nothing", id)
					}
				}
			}
		}
		if buttons != 11 {
			t.Errorf("%d buttons", buttons)
		}
	}
}
