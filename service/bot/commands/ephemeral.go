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

// alwaysEphemeral are the commands, by path, whose replies only the member who ran them sees, because they manage
// things or are about moderation instead of posting something for the channel. A path covers its subcommands, and
// the modals whose custom id starts with it.
var alwaysEphemeral = []string{
	"/settings",
	"/mod",
	"/tags",
	"/report",
	"/Report message",
	"/Report user",
	"/player/muted",
	"/playlists/list",
	"/playlists/show",
	"/playlists/create",
	"/playlists/delete",
	"/playlists/add",
	"/playlists/remove",
	"/liked-songs/show",
	"/liked-songs/remove",
	"/liked-songs/clear",
	"/steal-emote",
}

func isAlwaysEphemeral(path string) bool {
	return slices.ContainsFunc(alwaysEphemeral, func(prefix string) bool {
		return path == prefix || strings.HasPrefix(path, prefix+"/")
	})
}

// withEphemeral adds the ephemeral option to the named subcommands of a command. With none named, it goes to every
// subcommand, or to the command itself if it has none, since Discord doesn't allow options next to subcommands.
func withEphemeral(command discord.SlashCommandCreate, subcommands ...string) discord.SlashCommandCreate {
	options := slices.Clone(command.Options)
	hasSubcommands := slices.ContainsFunc(options, func(option discord.ApplicationCommandOption) bool {
		_, ok := option.(discord.ApplicationCommandOptionSubCommand)
		return ok
	})
	if !hasSubcommands {
		command.Options = append(options, ephemeralOption)
		return command
	}
	for i, option := range options {
		if sub, ok := option.(discord.ApplicationCommandOptionSubCommand); ok && (len(subcommands) == 0 || slices.Contains(subcommands, sub.Name)) {
			sub.Options = append(slices.Clone(sub.Options), ephemeralOption)
			options[i] = sub
		}
	}
	command.Options = options
	return command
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
			if ephemeral, _ := data.OptBool("ephemeral"); ephemeral {
				return true
			}
			return isAlwaysEphemeral(data.CommandPath())
		}
		// Message and user commands have no subcommands, so their name is their path.
		return isAlwaysEphemeral("/" + interaction.Data.CommandName())
	case discord.ModalSubmitInteraction:
		// Modals opened by an always ephemeral command, like /tags publish, answer the same way.
		return isAlwaysEphemeral(interaction.Data.CustomID)
	}
	return false
}
