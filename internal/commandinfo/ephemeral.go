package commandinfo

import (
	"slices"
	"strings"

	"github.com/disgoorg/disgo/discord"
)

// ephemeralOption lets a member see a command's reply alone, without posting it in the channel.
var ephemeralOption = discord.ApplicationCommandOptionBool{
	Name:        "ephemeral",
	Description: "Only show the reply to you",
}

// privateOption is the ephemeral option of the commands that are ephemeral by default, which a member turns off to
// post the reply in the channel.
var privateOption = discord.ApplicationCommandOptionBool{
	Name:        "ephemeral",
	Description: "Only show the reply to you, on unless you turn it off",
}

// ephemeralByDefault are the commands, by path, whose replies only the member who ran them sees unless they turn the
// ephemeral option off, because they manage things or are about moderation instead of posting something for the
// channel. A path covers its subcommands, and the modals whose custom id starts with it.
var ephemeralByDefault = []string{
	"/settings",
	"/mod",
	"/tags",
	"/player/muted",
	"/playlist",
	"/playlists",
	"/liked-songs",
	"/steal-emote",
}

// alwaysEphemeral are the commands, by path, whose replies only the member who ran them sees, with no option to
// change it: a report is between the reporter and the moderators. The message and user commands can't have options
// anyway, and /report asks for the reason in a modal, whose interaction doesn't have the option.
var alwaysEphemeral = []string{
	"/report",
	"/Report message",
	"/Report user",
}

func IsAlwaysEphemeral(path string) bool {
	return hasPathPrefix(alwaysEphemeral, path)
}

func IsEphemeralByDefault(path string) bool {
	return hasPathPrefix(ephemeralByDefault, path)
}

func hasPathPrefix(prefixes []string, path string) bool {
	return slices.ContainsFunc(prefixes, func(prefix string) bool {
		return path == prefix || strings.HasPrefix(path, prefix+"/")
	})
}

// withEphemeral adds the ephemeral option to the named subcommands of a command. With none named, it goes to every
// subcommand, or to the command itself if it has none, since Discord doesn't allow options next to subcommands.
// Commands that are ephemeral by default get an option that says so.
func withEphemeral(command discord.SlashCommandCreate, subcommands ...string) discord.SlashCommandCreate {
	options := slices.Clone(command.Options)
	hasSubcommands := slices.ContainsFunc(options, func(option discord.ApplicationCommandOption) bool {
		_, ok := option.(discord.ApplicationCommandOptionSubCommand)
		return ok
	})
	if !hasSubcommands {
		command.Options = append(options, optionFor("/"+command.Name))
		return command
	}
	for i, option := range options {
		if sub, ok := option.(discord.ApplicationCommandOptionSubCommand); ok && (len(subcommands) == 0 || slices.Contains(subcommands, sub.Name)) {
			sub.Options = append(slices.Clone(sub.Options), optionFor("/"+command.Name+"/"+sub.Name))
			options[i] = sub
		}
	}
	command.Options = options
	return command
}

// optionFor is the ephemeral option of the command or subcommand at path.
func optionFor(path string) discord.ApplicationCommandOptionBool {
	if IsEphemeralByDefault(path) {
		return privateOption
	}
	return ephemeralOption
}
