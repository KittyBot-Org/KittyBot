package commands

import (
	"context"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/snowflake/v2"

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

// musicChannelsOnly keeps music commands, buttons and menus to the guild's music text channels, when it has some.
func (c *commands) musicChannelsOnly(next handler.Handler) handler.Handler {
	return func(e *handler.InteractionEvent) error {
		if err := c.checkMusicChannel(e.Ctx, e.Interaction); err != nil {
			return e.Respond(discord.InteractionResponseTypeCreateMessage, onlyYou(ui.CreateError(err.Error())))
		}
		return next(e)
	}
}

// checkMusicChannel says where music commands work when the interaction comes from another channel.
func (c *commands) checkMusicChannel(ctx context.Context, interaction discord.Interaction) error {
	guildID := interaction.GuildID()
	if guildID == nil || interaction.Member() == nil {
		return nil
	}
	return c.CheckMusicTextChannel(ctx, *guildID, interaction.Channel().ID(), interaction.Member().Permissions)
}

// ownMenusOnly keeps a member's playlist and liked songs menus theirs when they post them in the channel: the menus
// show the playlists and songs of whoever clicks, so someone else clicking would swap in their own. Others are told to
// open their own instead. The Like button of the player isn't part of a menu, anyone can use it.
func ownMenusOnly(command string) handler.Middleware {
	return func(next handler.Handler) handler.Handler {
		return func(e *handler.InteractionEvent) error {
			if owner := menuOwner(e.Interaction); owner != 0 && owner != e.User().ID {
				return e.Respond(discord.InteractionResponseTypeCreateMessage, onlyYou(ui.CreateError(
					"This menu belongs to %s. Use %s to open your own.", discord.UserMention(owner), command,
				)))
			}
			return next(e)
		}
	}
}

// menuOwner is the member who opened the menu a component or modal interaction comes from, or 0 when it isn't from a
// menu, or the menu doesn't say who opened it.
func menuOwner(interaction discord.Interaction) snowflake.ID {
	var message *discord.Message
	switch i := interaction.(type) {
	case discord.ComponentInteraction:
		if i.Data.CustomID() == "/liked-songs/add" {
			return 0
		}
		message = &i.Message
	case discord.ModalSubmitInteraction:
		message = i.Message
	}
	if message == nil || message.InteractionMetadata == nil {
		return 0
	}
	return message.InteractionMetadata.User.ID
}
