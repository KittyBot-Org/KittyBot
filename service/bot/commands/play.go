package commands

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/json"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybotgo/service/bot"
	"github.com/kittybot-org/kittybotgo/service/bot/db/dbsqlc"
	"github.com/kittybot-org/kittybotgo/service/bot/ui"
)

var (
	urlPattern    = regexp.MustCompile("^https?://[-a-zA-Z0-9+&@#/%?=~_|!:,.;]*[-a-zA-Z0-9+&@#/%=~_|]?")
	searchPattern = regexp.MustCompile(`^(.{2})(search|isrc):(.+)`)
	queryTypes    = []string{"liked_track", "playlist", "play_history"}
)

func (c *commands) OnPlayerPlay(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	query := data.String("query")

	var (
		id       int
		loadType string
	)
	parts := strings.SplitN(query, ":", 2)
	if len(parts) == 2 && slices.Contains(queryTypes, parts[0]) {
		if loadID, err := strconv.Atoi(parts[1]); err == nil {
			id = loadID
			loadType = parts[0]
		}
	} else if !urlPattern.MatchString(query) && !searchPattern.MatchString(query) {
		if source, ok := data.OptString("source"); ok {
			query = lavalink.SearchType(source).Apply(query)
		} else {
			query = lavalink.SearchTypeYouTube.Apply(query)
		}
	}

	voiceState, ok := c.Discord.Caches.VoiceState(*e.GuildID(), e.User().ID)
	if !ok {
		return e.CreateMessage(ui.CreateError("You are not in a voice channel"))
	}

	channel, _ := c.Discord.Caches.Channel(*voiceState.ChannelID)
	selfMember, err := c.Discord.Rest.GetMember(*e.GuildID(), c.Discord.ID())
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get current member", err))
	}

	perms := c.Discord.Caches.MemberPermissionsInChannel(channel, *selfMember)
	if !perms.Has(discord.PermissionConnect) || !perms.Has(discord.PermissionSpeak) {
		return e.CreateMessage(ui.CreateError("I don't have permission to join or speak in the channel"))
	}

	player := c.Lavalink.Player(*e.GuildID())

	if err := e.DeferCreateMessage(false); err != nil {
		return err
	}

	switch loadType {
	case "liked_track":
		row, err := c.Database.GetLikedTrack(e.Ctx, int64(id))
		if err != nil {
			_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to get liked song", err))
			return err
		}
		track, err := decodeTrack(row.Track)
		if err != nil {
			_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to get liked song", err))
			return err
		}
		track = refreshTrack(e.Ctx, player.Node, track)
		return c.handleTracks(e, *voiceState.ChannelID, "", track)

	case "playlist":
		playlist, playlistTracks, err := c.Database.LoadPlaylist(e.Ctx, int64(id))
		if err != nil {
			_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to get playlist", err))
			return err
		}
		return c.handleTracks(e, *voiceState.ChannelID, fmt.Sprintf(" from playlist `%s`", playlist.Name), playlistTracks...)

	case "play_history":
		row, err := c.Database.GetPlayHistoryTrack(e.Ctx, int64(id))
		if err != nil {
			_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to get play history song", err))
			return err
		}
		track, err := decodeTrack(row.Track)
		if err != nil {
			_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to get play history song", err))
			return err
		}
		track = refreshTrack(e.Ctx, player.Node, track)
		return c.handleTracks(e, *voiceState.ChannelID, "", track)
	}

	var loadErr error
	player.Node.Rest.LoadTracksHandler(e.Ctx, query, disgolink.NewTrackLoadingResultHandler(
		func(track lavalink.Track) {
			loadErr = c.handleTracks(e, *voiceState.ChannelID, "", track)
		},
		func(playlist lavalink.Playlist) {
			playlistType, name := ui.FormatPlaylist(playlist)
			loadErr = c.handleTracks(e, *voiceState.ChannelID, fmt.Sprintf(" from %s %s", playlistType, name), playlist.Tracks...)
		},
		func(tracks []lavalink.Track) {
			loadErr = c.handleTracks(e, *voiceState.ChannelID, "", tracks[0])
		},
		func() {
			_, loadErr = e.UpdateInteractionResponse(ui.UpdateError("No results found for %s", query))
		},
		func(err error) {
			_, loadErr = e.UpdateInteractionResponse(ui.UpdateErr("Failed to load `%s`", err, query))
		},
	))

	return loadErr
}

// handleTracks queues tracks and replies with the player. source describes where the tracks came from, e.g. " from album `x`".
func (c *commands) handleTracks(e *handler.CommandEvent, channelID snowflake.ID, source string, tracks ...lavalink.Track) error {
	if err := c.connectVoice(e, channelID); err != nil {
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to join the voice channel", err))
		return err
	}

	userData, _ := json.Marshal(bot.UserData{
		Requester: e.User().ID,
	})

	queueTracks := make([]lavaqueue.QueueTrack, len(tracks))
	for i, track := range tracks {
		queueTracks[i] = lavaqueue.QueueTrack{
			Encoded:  track.Encoded,
			UserData: userData,
		}
	}

	player := c.Lavalink.Player(*e.GuildID())
	track, err := lavaqueue.AddQueueTracks(e.Ctx, player.Node, *e.GuildID(), queueTracks)
	if err != nil {
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("An error occurred playing the song", err))
		return err
	}

	go func() {
		if err := c.Database.AddPlayHistoryTracks(context.Background(), int64(e.User().ID), tracks); err != nil {
			slog.Error("error adding play history songs", tint.Err(err))
		}
	}()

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
