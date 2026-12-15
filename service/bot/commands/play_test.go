package commands

import (
	"strings"
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgolink/v4/lavalink"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

func choicesOf(prefix string, count int) []discord.AutocompleteChoice {
	choices := make([]discord.AutocompleteChoice, count)
	for i := range choices {
		choices[i] = discord.AutocompleteChoiceString{Name: prefix, Value: prefix}
	}
	return choices
}

func TestPlayChoices(t *testing.T) {
	count := func(choices []discord.AutocompleteChoice, name string) (n int) {
		for _, choice := range choices {
			if choice.(discord.AutocompleteChoiceString).Name == name {
				n++
			}
		}
		return n
	}
	tests := []struct {
		name                 string
		query                string
		saved, found         int
		wantSaved, wantFound int
	}{
		{"nothing typed", "", 25, 0, 25, 0},
		{"the search found nothing", "song", 25, 0, 24, 0},
		{"a full search leaves some saved songs", "song", 25, 18, 6, 18},
		{"a small search leaves more", "song", 25, 4, 20, 4},
		{"nothing saved", "song", 0, 18, 0, 18},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			choices := playChoices(tt.query, choicesOf("saved", tt.saved), choicesOf("found", tt.found))
			if len(choices) > 25 || count(choices, "saved") != tt.wantSaved || count(choices, "found") != tt.wantFound {
				t.Errorf("%d choices, %d saved, %d found", len(choices), count(choices, "saved"), count(choices, "found"))
			}
		})
	}
	if choices := playChoices(strings.Repeat("x", 101), nil, nil); len(choices) != 0 {
		t.Error("offered a query Discord refuses")
	}
}

func TestFoundChoices(t *testing.T) {
	link, long := "https://x/song", "https://x/"+strings.Repeat("y", 100)
	tracks := []lavalink.Track{{Info: lavalink.TrackInfo{Title: "Long", URI: &long}}}
	for range 20 {
		tracks = append(tracks, lavalink.Track{Info: lavalink.TrackInfo{Title: "Song", Author: "Band", URI: &link}})
	}
	collections := []botwire.Collection{{Type: "album", Name: "Album", Author: "Band", URL: "https://x/album"}}
	for range 10 {
		collections = append(collections, botwire.Collection{Type: "artist", Name: "Band", URL: "https://x/artist"})
	}
	choices := foundChoices(tracks, collections)
	if len(choices) != 7+1+3 {
		t.Fatalf("%d choices", len(choices))
	}
	if first := choices[0].(discord.AutocompleteChoiceString); first.Name != "🎵 Song - Band" || first.Value != link {
		t.Errorf("first = %#v", first)
	}
	if album := choices[7].(discord.AutocompleteChoiceString); album.Name != "💿 Album - Band" {
		t.Errorf("album = %#v", album)
	}
}
