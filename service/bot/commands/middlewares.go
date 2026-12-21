package commands

import (
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/disgolink"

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

// leaveVoice gets the bot out of its voice channel when it has no working player, for whoever is in that channel.
// Nothing plays, so DJ mode doesn't apply. player is the player without a music server, or nil.
func (c *commands) leaveVoice(e *handler.InteractionEvent, player *disgolink.Player) error {
	guildID := *e.GuildID()
	if err := c.CheckVoice(guildID, e.User().ID); err != nil {
		return e.Respond(discord.InteractionResponseTypeCreateMessage, ui.CreateError(err.Error()))
	}
	if player != nil {
		if err := c.DestroyPlayer(e.Ctx, player); err != nil {
			return e.Respond(discord.InteractionResponseTypeCreateMessage, ui.CreateErr("Failed to stop the player", err))
		}
	}
	c.PlayerStopped(guildID)
	if err := c.Discord.UpdateVoiceState(e.Ctx, guildID, nil, false, false); err != nil {
		return e.Respond(discord.InteractionResponseTypeCreateMessage, ui.CreateErr("Failed to disconnect from the voice channel", err))
	}
	return e.Respond(discord.InteractionResponseTypeCreateMessage, ui.Create(ui.Icon(ui.IconStop)+" Left the voice channel."))
}

func (c *commands) OnHasPlayer(next handler.Handler) handler.Handler {
	return func(e *handler.InteractionEvent) error {
		player := c.Lavalink.ExistingPlayer(*e.GuildID())
		if player == nil || player.Node == nil {
			// Stopping still gets the bot out of a voice channel it is stuck in without a player.
			if stopsPlayer(e.Interaction) && c.InVoice(*e.GuildID()) {
				return c.leaveVoice(e, player)
			}
			return e.Respond(discord.InteractionResponseTypeCreateMessage, ui.CreateError("No player found"))
		}
		// Without a music server only stopping works.
		if c.Waiting(*e.GuildID()) && !stopsPlayer(e.Interaction) {
			return e.Respond(discord.InteractionResponseTypeCreateMessage, ui.CreateError(bot.ErrWaiting.Message))
		}
		return next(e)
	}
}
