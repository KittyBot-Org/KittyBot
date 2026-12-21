package commands

import (
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"

	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

func (c *commands) OnPlayerForward(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return c.seekBy(e, lavalink.Duration(data.Int("seconds"))*lavalink.Second)
}

func (c *commands) OnPlayerRewind(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return c.seekBy(e, -lavalink.Duration(data.Int("seconds"))*lavalink.Second)
}

func (c *commands) seekBy(e *handler.CommandEvent, delta lavalink.Duration) error {
	player := c.Lavalink.Player(*e.GuildID())
	if player.Track == nil {
		return e.CreateMessage(ui.CreateError("There is no song playing right now."))
	}
	newPos := c.SongPosition(player) + delta
	if newPos < 0 {
		newPos = 0
	}
	if newPos >= player.Track.Info.Length && !player.Track.Info.IsStream {
		track, err := lavaqueue.QueueNextTrack(e.Ctx, player.Node, *e.GuildID(), 1)
		if err != nil && !bot.IsNotFound(err) {
			return e.CreateMessage(ui.CreateErr("Failed to skip to the next song", err))
		}
		if track == nil {
			// The queue is empty, so let the current song run out instead.
			if err = c.Seek(e.Ctx, player, player.Track.Info.Length); err != nil {
				return e.CreateMessage(ui.CreateErr("Failed to seek", err))
			}
			return e.CreateMessage(ui.Create(ui.Icon(ui.IconNext) + " Skipped to the end of the song."))
		}
		return e.CreateMessage(c.createPlayer(*e.GuildID(), playing(*track)))
	}
	if err := c.Seek(e.Ctx, player, newPos); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to seek", err))
	}
	return e.CreateMessage(c.createPlayer(*e.GuildID(), ui.Player{Content: fmt.Sprintf(ui.Icon(ui.IconSeek)+" Seeked to %s.", ui.FormatDuration(newPos)), Paused: player.Paused}))
}
