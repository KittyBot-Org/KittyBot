package commands

import (
	"slices"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/rest"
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

func isAlwaysEphemeral(path string) bool {
	return hasPathPrefix(alwaysEphemeral, path)
}

func isEphemeralByDefault(path string) bool {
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
	if isEphemeralByDefault(path) {
		return privateOption
	}
	return ephemeralOption
}

// ephemeralReplies makes a command's replies ephemeral when it is always ephemeral or its ephemeral option is set.
// It runs before autoDefer, so an automatic deferral is ephemeral as well.
// The option is ignored when the reply is going to ask a DJ, who couldn't see it otherwise.
func (c *commands) ephemeralReplies(next handler.Handler) handler.Handler {
	return func(e *handler.InteractionEvent) error {
		if !isEphemeral(e.Interaction) || c.asksDJ(e) {
			return next(e)
		}

		respond := e.Respond
		e.Respond = func(responseType discord.InteractionResponseType, response discord.InteractionResponseData, opts ...rest.RequestOpt) error {
			switch responseType {
			case discord.InteractionResponseTypeDeferredCreateMessage:
				message, _ := response.(discord.MessageCreate)
				message.Flags = message.Flags.Add(discord.MessageFlagEphemeral)
				response = message
			case discord.InteractionResponseTypeCreateMessage:
				if message, ok := response.(discord.MessageCreate); ok {
					message.Flags = message.Flags.Add(discord.MessageFlagEphemeral)
					response = message
				}
			}
			return respond(responseType, response, opts...)
		}
		return next(e)
	}
}

// asksDJ reports whether a command's reply will be a proposal: it changes the music, and a DJ has to approve it.
func (c *commands) asksDJ(e *handler.InteractionEvent) bool {
	interaction, ok := e.Interaction.(discord.ApplicationCommandInteraction)
	if !ok || e.GuildID() == nil {
		return false
	}
	data, ok := interaction.Data.(discord.SlashCommandInteractionData)
	return ok && slices.Contains(proposableCommands, data.CommandPath()) && !c.mayControl(e.Ctx, *e.GuildID(), e.Member())
}

func isEphemeral(interaction discord.Interaction) bool {
	switch interaction := interaction.(type) {
	case discord.ApplicationCommandInteraction:
		if data, ok := interaction.Data.(discord.SlashCommandInteractionData); ok {
			path := data.CommandPath()
			if isAlwaysEphemeral(path) {
				return true
			}
			if ephemeral, ok := data.OptBool("ephemeral"); ok {
				return ephemeral
			}
			return isEphemeralByDefault(path)
		}
		// Message and user commands have no subcommands, so their name is their path.
		return isAlwaysEphemeral("/" + interaction.Data.CommandName())
	case discord.ModalSubmitInteraction:
		// A modal opened from a menu answers the way the menu was shown, ephemeral or in the channel.
		if interaction.Message != nil {
			return interaction.Message.Flags.Has(discord.MessageFlagEphemeral)
		}
		// Other modals opened from an ephemeral command, like /report, answer the same way.
		return isAlwaysEphemeral(interaction.Data.CustomID) || isEphemeralByDefault(interaction.Data.CustomID)
	}
	return false
}
