package commands

import (
	"fmt"
	"slices"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"

	"github.com/kittybot-org/kittybot/internal/commandinfo"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// /bot help shows the categories, and a category's commands with their subcommands once picked from the menu. The
// menu's value is the category, so the bot keeps nothing between clicks.

func (c *commands) OnBotHelp(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return e.CreateMessage(ui.CreateComponents(c.helpView("")...))
}

func (c *commands) OnBotHelpSelect(e *handler.ComponentEvent) error {
	return e.UpdateMessage(ui.UpdateComponents(c.helpView(selected(e))...))
}

func (c *commands) helpView(category string) []discord.LayoutComponent {
	index := slices.IndexFunc(commandinfo.Categories, func(c commandinfo.Category) bool { return c.Name == category })

	var body string
	if index < 0 {
		lines := []string{"## KittyBot commands", "Pick a category below to see what each command does."}
		for _, category := range commandinfo.Categories {
			names := make([]string, len(category.Commands))
			for i, name := range category.Commands {
				names[i] = commandMention(name)
			}
			lines = append(lines, fmt.Sprintf("%s **%s** · %s", category.Emoji, category.Name, strings.Join(names, " ")))
		}
		body = strings.Join(lines, "\n")
	} else {
		category := commandinfo.Categories[index]
		lines := []string{fmt.Sprintf("## %s %s", category.Emoji, category.Name)}
		for _, name := range category.Commands {
			lines = append(lines, helpLines(name)...)
		}
		body = ui.Trim(strings.Join(lines, "\n"), 3500)
	}

	options := make([]discord.StringSelectMenuOption, len(commandinfo.Categories))
	for i, category := range commandinfo.Categories {
		options[i] = discord.NewStringSelectMenuOption(category.Name, category.Name).
			WithEmoji(discord.ComponentEmoji{Name: category.Emoji}).
			WithDefault(i == index)
	}
	components := []discord.ContainerSubComponent{
		discord.NewTextDisplay(body),
		discord.NewSmallSeparator(),
		discord.NewActionRow(discord.NewStringSelectMenu("/bot/help", "Pick a category", options...)),
	}
	if website := strings.TrimRight(c.Config.Links.WebsiteURL, "/"); website != "" {
		components = append(components, discord.NewActionRow(discord.NewLinkButton("All commands on the website", website+"/commands")))
	}
	return []discord.LayoutComponent{ui.Container(ui.PrimaryColor, components...)}
}

// commandMention names a command the way a member uses it: slash commands with a slash, message and user commands by
// where Discord puts them.
func commandMention(name string) string {
	if _, ok := commandinfo.ContextDescriptions[name]; ok {
		return "`Apps › " + name + "`"
	}
	return "`/" + name + "`"
}

// helpLines lists a command, or each of its subcommands, with its description.
func helpLines(name string) []string {
	if description, ok := commandinfo.ContextDescriptions[name]; ok {
		return []string{fmt.Sprintf("%s · %s", commandMention(name), description)}
	}
	for _, command := range Commands {
		slash, ok := command.(discord.SlashCommandCreate)
		if !ok || slash.Name != name {
			continue
		}
		var lines []string
		for _, option := range slash.Options {
			switch option := option.(type) {
			case discord.ApplicationCommandOptionSubCommand:
				lines = append(lines, fmt.Sprintf("`/%s %s` · %s", name, option.Name, option.Description))
			case discord.ApplicationCommandOptionSubCommandGroup:
				for _, sub := range option.Options {
					lines = append(lines, fmt.Sprintf("`/%s %s %s` · %s", name, option.Name, sub.Name, sub.Description))
				}
			}
		}
		if len(lines) == 0 {
			lines = []string{fmt.Sprintf("`/%s` · %s", name, slash.Description)}
		}
		return lines
	}
	return nil
}
