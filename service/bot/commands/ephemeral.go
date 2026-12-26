package commands

import (
	"slices"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/rest"

	"github.com/kittybot-org/kittybot/internal/commandinfo"
)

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
			if commandinfo.IsAlwaysEphemeral(path) {
				return true
			}
			if ephemeral, ok := data.OptBool("ephemeral"); ok {
				return ephemeral
			}
			return commandinfo.IsEphemeralByDefault(path)
		}
		// Message and user commands have no subcommands, so their name is their path.
		return commandinfo.IsAlwaysEphemeral("/" + interaction.Data.CommandName())
	case discord.ModalSubmitInteraction:
		// A modal opened from a menu answers the way the menu was shown, ephemeral or in the channel.
		if interaction.Message != nil {
			return interaction.Message.Flags.Has(discord.MessageFlagEphemeral)
		}
		// Other modals opened from an ephemeral command, like /report, answer the same way.
		return commandinfo.IsAlwaysEphemeral(interaction.Data.CustomID) || commandinfo.IsEphemeralByDefault(interaction.Data.CustomID)
	}
	return false
}
