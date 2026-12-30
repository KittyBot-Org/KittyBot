package commands

import (
	"fmt"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"

	"github.com/kittybot-org/kittybot/internal/commandinfo"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// /help shows each category in a collapsible with its commands and their subcommands. Discord opens and closes
// them without asking the bot.

func (c *commands) OnBotHelp(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return e.CreateMessage(ui.CreateComponents(c.helpView()...))
}

// OnBotHelpSelect answers the category menu of help messages sent before the collapsibles, by replacing them.
func (c *commands) OnBotHelpSelect(e *handler.ComponentEvent) error {
	return e.UpdateMessage(ui.UpdateComponents(c.helpView()...))
}

func (c *commands) helpView() []discord.LayoutComponent {
	items := make([]discord.CollapsibleItem, len(commandinfo.Categories))
	for i, category := range commandinfo.Categories {
		names := make([]string, len(category.Commands))
		var lines []string
		for j, name := range category.Commands {
			names[j] = commandName(name)
			lines = append(lines, helpLines(name)...)
		}
		items[i] = discord.NewCollapsibleItem(category.Name, discord.NewTextDisplay(strings.Join(lines, "\n"))).
			WithDescription(ui.Trim(strings.Join(names, " "), 100))
	}

	components := []discord.ContainerSubComponent{
		discord.NewTextDisplay("## " + ui.Icon(ui.IconKitty) + " KittyBot commands\nOpen a category to see what each command does."),
		discord.NewCollapsible(items...),
	}
	if website := strings.TrimRight(c.Config.Links.WebsiteURL, "/"); website != "" {
		components = append(components, discord.NewActionRow(discord.NewLinkButton("All commands on the website", website+"/commands").WithEmoji(ui.Emoji(ui.IconCommands))))
	}
	return []discord.LayoutComponent{ui.Container(ui.PrimaryColor, components...)}
}

// commandName names a command in plain text, for where markdown doesn't show.
func commandName(name string) string {
	if _, ok := commandinfo.ContextDescriptions[name]; ok {
		return name
	}
	return "/" + name
}

// commandMention names a command the way a member uses it: slash commands with a slash, message and user commands by
// where Discord puts them.
func commandMention(name string) string {
	if _, ok := commandinfo.ContextDescriptions[name]; ok {
		return "`Apps › " + name + "`"
	}
	return ui.Command(name)
}

// helpLines lists a command, or each of its subcommands, with its description.
func helpLines(name string) []string {
	if description, ok := commandinfo.ContextDescriptions[name]; ok {
		return []string{fmt.Sprintf("%s · %s", commandMention(name), description)}
	}
	for _, command := range commandinfo.Commands {
		slash, ok := command.(discord.SlashCommandCreate)
		if !ok || slash.Name != name {
			continue
		}
		var lines []string
		for _, option := range slash.Options {
			switch option := option.(type) {
			case discord.ApplicationCommandOptionSubCommand:
				lines = append(lines, fmt.Sprintf("%s · %s", ui.Command(name+" "+option.Name), option.Description))
			case discord.ApplicationCommandOptionSubCommandGroup:
				for _, sub := range option.Options {
					lines = append(lines, fmt.Sprintf("%s · %s", ui.Command(name+" "+option.Name+" "+sub.Name), sub.Description))
				}
			}
		}
		if len(lines) == 0 {
			lines = []string{fmt.Sprintf("%s · %s", ui.Command(name), slash.Description)}
		}
		return lines
	}
	return nil
}
