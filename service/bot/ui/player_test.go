package ui

import (
	"testing"

	"github.com/disgoorg/disgo/discord"
)

func TestPlayerControls(t *testing.T) {
	tests := []struct {
		name   string
		player Player
		want   []string
	}{
		{"no song actions", Player{Content: "x"}, []string{"Shuffle", "Repeat", "Queue", "Filters", "Stop"}},
		{"everything", Player{Content: "x", Like: true, Lyrics: true, WebPlayer: "https://example.com/player/1"}, []string{"Shuffle", "Repeat", "Queue", "Filters", "Like", "Lyrics", "Web player", "Stop"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			container := tt.player.components()[0].(discord.ContainerComponent)
			var rows []discord.ActionRowComponent
			for _, sub := range container.Components {
				if row, ok := sub.(discord.ActionRowComponent); ok {
					rows = append(rows, row)
				}
			}
			// Discord allows five buttons and overflow menus in a row.
			if len(rows) != 1 || len(rows[0].Components) > 5 {
				t.Fatalf("want the controls in one row of up to five, got %+v", rows)
			}

			row := rows[0].Components
			menu, ok := row[len(row)-1].(discord.OverflowMenuComponent)
			if !ok {
				t.Fatalf("want the overflow menu last, got %T", row[len(row)-1])
			}
			var labels []string
			for _, group := range menu.Groups {
				if len(group.Components) == 0 {
					t.Errorf("empty group in %+v", menu.Groups)
				}
				for _, item := range group.Components {
					labels = append(labels, item.Label)
					// Discord refuses link items with a custom id and other items without one.
					if (item.Style == discord.MenuActionItemStyleLink) != (item.URL != "") || (item.URL != "") == (item.CustomID != "") {
						t.Errorf("%s: style %d, url %q, custom id %q", item.Label, item.Style, item.URL, item.CustomID)
					}
				}
			}
			if len(labels) != len(tt.want) {
				t.Fatalf("got %v, want %v", labels, tt.want)
			}
			for i := range labels {
				if labels[i] != tt.want[i] {
					t.Fatalf("got %v, want %v", labels, tt.want)
				}
			}
		})
	}
}
