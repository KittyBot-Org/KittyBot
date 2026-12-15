package commands

import (
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/lavaqueue-plugin"

	"github.com/kittybot-org/kittybot/service/bot/ui"
)

func (c *commands) OnHistoryClear(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if err := lavaqueue.ClearHistory(e.Ctx, c.Lavalink.Player(*e.GuildID()).Node, *e.GuildID()); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to clear history", err))
	}

	return e.CreateMessage(ui.Createf("Cleared history"))
}
