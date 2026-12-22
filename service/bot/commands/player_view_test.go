package commands

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

func TestWebPlayerLink(t *testing.T) {
	guildID := snowflake.ID(1)
	for _, tt := range []struct {
		website string
		want    string
	}{
		{"https://example.com/", `"url":"https://example.com/player/1"`},
		// Discord refuses a button without a link.
		{"", ""},
	} {
		c := &commands{&bot.Bot{Config: bot.Config{Links: bot.LinksConfig{WebsiteURL: tt.website}}}}
		for name, message := range map[string]any{
			"created player": c.createPlayer(guildID, ui.Player{Content: "x", Like: true}),
			"updated player": c.updatePlayer(guildID, ui.Player{Content: "x", Like: true}),
			"list":           ui.CreateList(c.withWebPlayer(&guildID, ui.List{Title: "x", Empty: "x"})),
		} {
			data, err := json.Marshal(message)
			if err != nil {
				t.Fatal(err)
			}
			if tt.want != "" && !strings.Contains(string(data), tt.want) || tt.want == "" && strings.Contains(string(data), "Web player") {
				t.Errorf("website %q: %s = %s", tt.website, name, data)
			}
		}
	}
}
