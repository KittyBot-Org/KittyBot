package commands

import (
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"go.gopad.dev/fuzzysearch/fuzzy"

	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

var queueCommand = discord.SlashCommandCreate{
	Name:        "queue",
	Description: "Lets you manage the queue",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionSubCommand{
			Name:        "clear",
			Description: "Clears the queue",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "remove",
			Description: "Removes a song from the queue",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "song",
					Description:  "The song to remove",
					Required:     true,
					Autocomplete: true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "shuffle",
			Description: "Shuffles the queue",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "show",
			Description: "Shows the queue",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "history",
			Description: "Shows the songs played before",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "clear-history",
			Description: "Clears the songs played before",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "repeat",
			Description: "Sets whether the song or the queue repeats",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionString{
					Name:        "mode",
					Description: "What repeats",
					Required:    true,
					Choices: []discord.ApplicationCommandOptionChoiceString{
						{
							Name:  "Normal",
							Value: string(lavaqueue.QueueTypeNormal),
						},
						{
							Name:  "Repeat Track",
							Value: string(lavaqueue.QueueTypeRepeatTrack),
						},
						{
							Name:  "Repeat Queue",
							Value: string(lavaqueue.QueueTypeRepeatQueue),
						},
					},
				},
			},
		},
	},
}

func (c *commands) OnQueueType(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	queueType := lavaqueue.QueueType(data.String("mode"))

	if _, err := lavaqueue.UpdateQueue(e.Ctx, player.Node, *e.GuildID(), lavaqueue.QueueUpdate{
		Mode: &queueType,
	}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to update player", err))
	}

	var emoji string
	switch queueType {
	case lavaqueue.QueueTypeNormal:
		emoji = ui.Icon(ui.IconPlay)
	case lavaqueue.QueueTypeRepeatTrack:
		emoji = "🔂"
	case lavaqueue.QueueTypeRepeatQueue:
		emoji = "🔁"
	}
	return e.CreateMessage(ui.Createf("%s Changed the queue type to `%s`", emoji, queueType))
}

func (c *commands) OnQueueShuffle(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	if err := lavaqueue.ShuffleQueue(e.Ctx, player.Node, *e.GuildID()); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to shuffle queue", err))
	}

	return e.CreateMessage(ui.Create(ui.Icon(ui.IconShuffle) + " Shuffled queue"))
}

func (c *commands) OnQueueClear(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	if err := lavaqueue.ClearQueue(e.Ctx, player.Node, *e.GuildID()); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to clear queue", err))
	}

	return e.CreateMessage(ui.Create(ui.Icon(ui.IconClear) + " Cleared queue"))
}

func (c *commands) OnQueueRemove(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	trackID := data.Int("song")

	player := c.Lavalink.Player(*e.GuildID())
	if err := bot.RemoveQueueTrack(e.Ctx, player.Node, *e.GuildID(), trackID); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to remove song", err))
	}

	return e.CreateMessage(ui.Createf("Removed song from queue"))
}

type Track lavalink.Track

func (t Track) FilterValue() string {
	return t.Encoded
}

func (c *commands) OnQueueAutocomplete(e *handler.AutocompleteEvent) error {
	player := c.Lavalink.ExistingPlayer(*e.GuildID())
	queue, err := lavaqueue.GetQueue(e.Ctx, player.Node, *e.GuildID())
	if err != nil {
		return e.AutocompleteResult(nil)
	}

	tracks := make([]Track, len(queue.Tracks))
	for i, track := range queue.Tracks {
		tracks[i] = Track(track)
	}

	ranks := fuzzy.RankFindFold(e.Data.String("query"), tracks)

	choices := make([]discord.AutocompleteChoice, len(ranks))
	for i, rank := range ranks {
		choices[i] = discord.AutocompleteChoiceInt{
			Name:  ui.Trim(fmt.Sprintf("%d. %s", i+1, rank.Target.Info.Title), 100),
			Value: rank.OriginalIndex,
		}
	}
	return e.AutocompleteResult(choices)
}
