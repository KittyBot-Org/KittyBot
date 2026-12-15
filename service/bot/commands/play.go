package commands

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

func (c *commands) OnPlayerPlay(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	query := data.String("query")
	source, _ := data.OptString("source")

	channelID, err := c.PlayChannel(*e.GuildID(), e.User().ID)
	if err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}

	canJoin, err := c.CanJoin(*e.GuildID(), channelID)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get current member", err))
	}
	if !canJoin {
		return e.CreateMessage(ui.CreateError("I don't have permission to join or speak in the channel"))
	}

	// Say so before deferring when they have to wait, so it doesn't show in the channel.
	mayPlay := c.mayControl(e.Ctx, *e.GuildID(), e.Member())
	if !mayPlay {
		if err = c.CheckProposer(*e.GuildID(), e.User().ID); err != nil {
			return e.CreateMessage(ui.CreateError(err.Error()))
		}
	}

	player := c.Lavalink.Player(*e.GuildID())

	if err := e.DeferCreateMessage(false); err != nil {
		return err
	}

	tracks, description, err := c.LoadQuery(e.Ctx, player.Node, query, source)
	if errors.Is(err, bot.ErrNoResults) {
		_, err = e.UpdateInteractionResponse(ui.UpdateError("No results found for %s", query))
		return err
	}
	if err != nil {
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to load `%s`", err, query))
		return err
	}
	if !mayPlay {
		return replyDeferred(e, c.proposeTracks(e.Ctx, e.ApplicationCommandInteraction, tracks, description))
	}
	return c.handleTracks(e, channelID, description, tracks...)
}

// handleTracks queues tracks and replies with the player. source describes where the tracks came from, e.g. " from album `x`".
func (c *commands) handleTracks(e *handler.CommandEvent, channelID snowflake.ID, source string, tracks ...lavalink.Track) error {
	if err := c.ConnectVoice(e.Ctx, *e.GuildID(), channelID); err != nil {
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to join the voice channel", err))
		return err
	}

	track, err := c.QueueTracks(e.Ctx, *e.GuildID(), e.User().ID, tracks)
	if err != nil {
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("An error occurred playing the song", err))
		return err
	}

	_, err = e.UpdateInteractionResponse(ui.UpdatePlayer(queued(track, tracks, source)))
	return err
}

func (c *commands) OnPlayerPlayAutocomplete(e *handler.AutocompleteEvent) error {
	query := e.Data.String("query")

	limit := 24
	if strings.TrimSpace(query) == "" {
		limit = 25
	}

	tracks, err := c.Database.SearchPlay(e.Ctx, dbsqlc.SearchPlayParams{
		UserID:      int64(e.User().ID),
		Query:       query,
		ResultLimit: int32(limit),
	})
	if err != nil {
		slog.Error("error searching play", tint.Err(err))
		return e.AutocompleteResult(nil)
	}

	choices := make([]discord.AutocompleteChoice, 0, 25)
	if limit == 24 {
		choices = append(choices, discord.AutocompleteChoiceString{
			Name:  ui.Trim(fmt.Sprintf("🔎 %s", query), 100),
			Value: query,
		})
	}

	for _, track := range tracks {
		var prefix string
		switch track.Type {
		case "liked_track":
			prefix = "❤ "
		case "play_history":
			prefix = "🕒 "
		case "playlist":
			prefix = "📜 "
		}

		choices = append(choices, discord.AutocompleteChoiceString{
			Name:  ui.Trim(prefix+playName(track.Name), 100),
			Value: fmt.Sprintf("%s:%d", track.Type, track.ID),
		})
	}

	return e.AutocompleteResult(choices)
}

func playName(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []byte:
		return string(typed)
	default:
		return fmt.Sprint(typed)
	}
}
