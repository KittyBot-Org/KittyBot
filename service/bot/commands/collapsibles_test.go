package commands

import (
	"testing"
	"unicode/utf8"

	"github.com/disgoorg/disgo/discord"

	"github.com/kittybot-org/kittybot/internal/commandinfo"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/service/bot"
)

// walk calls f with every component of a message, nested ones included. SubComponents already goes deep.
func walk(components []discord.LayoutComponent, f func(discord.Component)) {
	for _, c := range components {
		f(c)
		if parent, ok := c.(discord.ComponentIter); ok {
			for sub := range parent.SubComponents() {
				f(sub)
			}
		}
	}
}

// checkLimits fails when a message breaks Discord's limits for components v2 messages and collapsibles.
func checkLimits(t *testing.T, components []discord.LayoutComponent) {
	t.Helper()
	count, text := 0, 0
	walk(components, func(c discord.Component) {
		count++
		switch c := c.(type) {
		case discord.TextDisplayComponent:
			text += utf8.RuneCountInString(c.Content)
		case discord.CollapsibleComponent:
			if len(c.Items) < 1 || len(c.Items) > 10 {
				t.Errorf("collapsible has %d items, Discord takes 1 to 10", len(c.Items))
			}
			for _, item := range c.Items {
				if n := utf8.RuneCountInString(item.Label); n < 1 || n > 100 {
					t.Errorf("collapsible label %q has %d characters, Discord takes 1 to 100", item.Label, n)
				}
				if n := utf8.RuneCountInString(item.Description); n > 100 {
					t.Errorf("collapsible description %q has %d characters, Discord takes up to 100", item.Description, n)
				}
				if len(item.Components) == 0 {
					t.Errorf("collapsible item %q is empty", item.Label)
				}
			}
		}
	})
	if count > 40 {
		t.Errorf("message has %d components, Discord takes 40", count)
	}
	if text > 4000 {
		t.Errorf("message has %d characters of text, Discord takes 4000", text)
	}
}

func TestHelpView(t *testing.T) {
	c := &commands{&bot.Bot{Config: bot.Config{Links: bot.LinksConfig{WebsiteURL: "https://example.com"}}}}
	view := c.helpView()
	checkLimits(t, view)

	items := 0
	walk(view, func(c discord.Component) {
		if collapsible, ok := c.(discord.CollapsibleComponent); ok {
			items += len(collapsible.Items)
		}
	})
	if items != len(commandinfo.Categories) {
		t.Errorf("got %d collapsible items, want one for each of the %d categories", items, len(commandinfo.Categories))
	}
}

func TestSettingsPanel(t *testing.T) {
	// Every setting the panel changes is in a group, so the panel opens where the change was made.
	for column := range settingLabels {
		if settingGroups[column] == "" {
			t.Errorf("%s is in no settings group", column)
		}
	}

	settings := dbsqlc.Guild{JoinMessage: string(make([]rune, 2000)), LeaveMessage: string(make([]rune, 2000))}
	for _, changed := range []string{"", "dj_mode_enabled", "moderation_log_channel_id", "join_message"} {
		panel := settingsPanel(settings, "notice", changed)
		checkLimits(t, panel)

		var open []string
		walk(panel, func(c discord.Component) {
			if collapsible, ok := c.(discord.CollapsibleComponent); ok {
				for _, item := range collapsible.Items {
					if item.Expanded {
						open = append(open, item.Label)
					}
				}
			}
		})
		want := 1
		if changed == "" {
			want = 0
		}
		if len(open) != want || want == 1 && open[0] != string(settingGroups[changed]) {
			t.Errorf("changed %q: open groups %v, want %q", changed, open, settingGroups[changed])
		}
	}
}
