package commands

import (
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"

	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// notifyPlayer tells the website about the guild's player after every interaction there,
// since commands and buttons change it without Lavalink sending an event, like pausing does.
func (c *commands) notifyPlayer(next handler.Handler) handler.Handler {
	return func(e *handler.InteractionEvent) error {
		err := next(e)
		if guildID := e.GuildID(); guildID != nil && c.Lavalink.ExistingPlayer(*guildID) != nil {
			c.PlayerChanged(*guildID)
		}
		return err
	}
}

// stopsPlayer is whether the interaction is /player stop or the stop button.
func stopsPlayer(interaction discord.Interaction) bool {
	switch i := interaction.(type) {
	case discord.ApplicationCommandInteraction:
		data, ok := i.Data.(discord.SlashCommandInteractionData)
		return ok && data.CommandPath() == "/player/stop"
	case discord.ComponentInteraction:
		return i.Data.CustomID() == "/player/stop"
	}
	return false
}

func (c *commands) OnHasPlayer(next handler.Handler) handler.Handler {
	return func(e *handler.InteractionEvent) error {
		player := c.Lavalink.ExistingPlayer(*e.GuildID())
		if player == nil || player.Node == nil {
			return e.Respond(discord.InteractionResponseTypeCreateMessage, ui.CreateError("No player found"))
		}
		// Without a music server only stopping works.
		if c.Waiting(*e.GuildID()) && !stopsPlayer(e.Interaction) {
			return e.Respond(discord.InteractionResponseTypeCreateMessage, ui.CreateError(bot.ErrWaiting.Message))
		}
		return next(e)
	}
}
