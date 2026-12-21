package ui

import (
	"testing"

	"github.com/disgoorg/disgo/discord"
)

func TestPaginate(t *testing.T) {
	tests := []struct {
		name                           string
		total, page                    int
		wantPage, wantPages, wantStart int
		wantEnd                        int
	}{
		{"empty", 0, 0, 0, 1, 0, 0},
		{"first page", 25, 0, 0, 3, 0, 10},
		{"last page is short", 25, 2, 2, 3, 20, 25},
		{"gone page becomes the last", 25, 7, 2, 3, 20, 25},
		{"negative page becomes the first", 25, -1, 0, 3, 0, 10},
		{"exact pages", 20, 1, 1, 2, 10, 20},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page, pages, start, end := Paginate(tt.total, tt.page)
			if page != tt.wantPage || pages != tt.wantPages || start != tt.wantStart || end != tt.wantEnd {
				t.Errorf("Paginate(%d, %d) = %d, %d, %d, %d, want %d, %d, %d, %d", tt.total, tt.page, page, pages, start, end, tt.wantPage, tt.wantPages, tt.wantStart, tt.wantEnd)
			}
		})
	}
}

// More goes into an overflow menu at the end of the buttons, and gets a row of its own without buttons.
func TestListMore(t *testing.T) {
	item := discord.NewLinkMenuActionItem("Web player", "https://example.com")
	for name, tt := range map[string]struct {
		buttons   []discord.ActionRowSubComponent
		wantItems int
	}{
		"after the buttons": {[]discord.ActionRowSubComponent{discord.NewSecondaryButton("A", "/a")}, 2},
		"on its own":        {nil, 1},
	} {
		t.Run(name, func(t *testing.T) {
			list := List{Title: "T", Pages: 1, PageID: func(int) string { return "" }, Buttons: tt.buttons, More: []discord.MenuActionItemComponent{item}}
			subs := list.components()[0].(discord.ContainerComponent).Components
			row, ok := subs[len(subs)-1].(discord.ActionRowComponent)
			if !ok {
				t.Fatalf("last component is %T, want an action row", subs[len(subs)-1])
			}
			if len(row.Components) != tt.wantItems {
				t.Fatalf("row has %d components, want %d", len(row.Components), tt.wantItems)
			}
			if _, ok := row.Components[len(row.Components)-1].(discord.OverflowMenuComponent); !ok {
				t.Errorf("last in the row is %T, want an overflow menu", row.Components[len(row.Components)-1])
			}
		})
	}
}
