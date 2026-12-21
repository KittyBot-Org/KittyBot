package commands

import (
	"strings"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"

	"github.com/kittybot-org/kittybot/internal/votelinks"
)

func TestAboutView(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	for name, tt := range map[string]struct {
		info      about
		wantLinks int
		wantVote  string
	}{
		"every link, voted": {about{Website: "https://w", Votes: []votelinks.Link{{Name: "top.gg", URL: "https://t"}, {Name: "discordbotlist.com", URL: "https://d"}},
			Privacy: "https://p", Support: "https://s", VoteExpiry: now.Add(time.Hour)}, 5, "Your vote lasts until"},
		"only votes":          {about{Votes: []votelinks.Link{{Name: "top.gg", URL: "https://t"}}}, 1, "You haven't voted"},
		"no links, vote over": {about{VoteExpiry: now.Add(-time.Hour)}, 0, "You haven't voted"},
	} {
		t.Run(name, func(t *testing.T) {
			container := aboutView(tt.info, now)[0].(discord.ContainerComponent)
			var text string
			links := 0
			for _, sub := range container.Components {
				switch c := sub.(type) {
				case discord.TextDisplayComponent:
					text += c.Content
				case discord.SectionComponent:
					for _, inner := range c.Components {
						if display, ok := inner.(discord.TextDisplayComponent); ok {
							text += display.Content
						}
					}
				case discord.ActionRowComponent:
					for _, inner := range c.Components {
						button, ok := inner.(discord.ButtonComponent)
						if !ok || button.URL == "" {
							t.Errorf("want only link buttons, got %+v", inner)
						}
						links++
					}
				}
			}
			if links != tt.wantLinks {
				t.Errorf("got %d link buttons, want %d", links, tt.wantLinks)
			}
			if !strings.Contains(text, tt.wantVote) {
				t.Errorf("text %q doesn't say %q", text, tt.wantVote)
			}
		})
	}
}
