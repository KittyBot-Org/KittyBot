package commands

import (
	"context"
	"errors"
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/json"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

var playlistsCommand = discord.SlashCommandCreate{
	Name:        "playlists",
	Description: "Lets you manage your playlists",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionSubCommand{
			Name:        "list",
			Description: "List all your playlists",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "show",
			Description: "Shows a playlist",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "playlist",
					Description:  "The name of the playlist",
					Required:     true,
					Autocomplete: true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "create",
			Description: "Create a new playlist",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionString{
					Name:        "name",
					Description: "The name of the playlist",
					Required:    true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "delete",
			Description: "Delete a playlist",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "playlist",
					Description:  "The name of the playlist",
					Required:     true,
					Autocomplete: true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "add",
			Description: "Add a song to a playlist",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "playlist",
					Description:  "The name of the playlist",
					Required:     true,
					Autocomplete: true,
				},
				discord.ApplicationCommandOptionString{
					Name:         "query",
					Description:  "The link or query of the song",
					Required:     true,
					Autocomplete: true,
				},
				discord.ApplicationCommandOptionString{
					Name:        "source",
					Description: "The source to search on",
					Choices: []discord.ApplicationCommandOptionChoiceString{
						{
							Name:  "YouTube",
							Value: string(lavalink.SearchTypeYouTube),
						},
						{
							Name:  "YouTube Music",
							Value: string(lavalink.SearchTypeYouTubeMusic),
						},
						{
							Name:  "SoundCloud",
							Value: string(lavalink.SearchTypeSoundCloud),
						},
						{
							Name:  "Deezer",
							Value: "dzsearch",
						},
						{
							Name:  "Deezer ISRC",
							Value: "dzisrc",
						},
					},
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "play",
			Description: "Plays a playlist",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "playlist",
					Description:  "The name of the playlist",
					Required:     true,
					Autocomplete: true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "remove",
			Description: "Remove a song from a playlist",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "playlist",
					Description:  "The name of the playlist",
					Required:     true,
					Autocomplete: true,
				},
				discord.ApplicationCommandOptionInt{
					Name:         "song",
					Description:  "The name of the song",
					Required:     true,
					Autocomplete: true,
				},
			},
		},
	},
}

func (c *commands) OnPlaylistCreate(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	playlist, err := c.Database.CreatePlaylist(e.Ctx, dbsqlc.CreatePlaylistParams{
		Name:   data.String("name"),
		UserID: int64(e.User().ID),
	})
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to create playlist", err))
	}

	return e.CreateMessage(ui.Create(fmt.Sprintf("Created playlist: `%s`", playlist.Name)))
}

func (c *commands) OnPlaylistDelete(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if err := c.Database.DeletePlaylist(e.Ctx, dbsqlc.DeletePlaylistParams{
		ID:     int64(data.Int("playlist")),
		UserID: int64(e.User().ID),
	}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to delete playlist", err))
	}

	return e.CreateMessage(ui.Create(fmt.Sprintf("Deleted playlist")))
}

func (c *commands) OnPlaylistPlay(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	channelID, err := c.PlayChannel(*e.GuildID(), e.User().ID)
	if err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}

	playlistID := int64(data.Int("playlist"))
	// Anyone can type a playlist's id, so only the user's own playlists and those shared with this server play.
	if ok, err := c.canPlayPlaylist(e.Ctx, e.User().ID, *e.GuildID(), playlistID); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get playlist", err))
	} else if !ok {
		return e.CreateMessage(ui.CreateError("That isn't one of your playlists or one shared with this server"))
	}
	playlist, tracks, err := c.Database.LoadPlaylist(e.Ctx, playlistID)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get playlist", err))
	}

	if len(tracks) == 0 {
		return e.CreateMessage(ui.CreateError("Playlist is empty"))
	}
	source := fmt.Sprintf(" from playlist `%s`", playlist.Name)
	if !c.mayControl(e.Ctx, *e.GuildID(), e.Member()) {
		return e.CreateMessage(c.proposeTracks(e.Ctx, e.ApplicationCommandInteraction, tracks, source))
	}

	_, ok := c.Discord.Caches.VoiceState(*e.GuildID(), e.ApplicationID())
	if !ok {
		if err = c.Discord.UpdateVoiceState(context.Background(), *e.GuildID(), &channelID, false, false); err != nil {
			return e.CreateMessage(ui.CreateErr("Failed to join channel", err))
		}
	}

	userData, _ := json.Marshal(bot.UserData{Requester: e.User().ID})
	queueTracks := make([]lavaqueue.QueueTrack, len(tracks))
	for i, song := range tracks {
		queueTracks[i] = lavaqueue.QueueTrack{
			Encoded:  song.Encoded,
			UserData: userData,
		}
	}

	player := c.Lavalink.Player(*e.GuildID())
	track, err := lavaqueue.AddQueueTracks(e.Ctx, player.Node, *e.GuildID(), queueTracks)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to play the playlist", err))
	}

	return e.CreateMessage(ui.CreatePlayer(queued(track, tracks, source)))
}

func (c *commands) OnPlaylistAdd(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	playlistID := data.Int("playlist")
	query := data.String("query")

	source, _ := data.OptString("source")
	query = bot.SearchQuery(query, source)

	if err := e.DeferCreateMessage(false); err != nil {
		return err
	}

	result, err := c.Lavalink.BestNode().Rest.LoadTracks(context.Background(), query)
	if err != nil {
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to load song", err))
		return err
	}

	var tracks []lavalink.Track
	switch d := result.Data.(type) {
	case lavalink.Exception:
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to find song", err))
		return err
	case lavalink.Empty:
		_, err = e.UpdateInteractionResponse(ui.UpdateError("Failed to find song: No matches found."))
		return err
	case lavalink.Track:
		tracks = append(tracks, d)
	case lavalink.Search:
		if len(d) == 0 {
			_, err = e.UpdateInteractionResponse(ui.UpdateError("Failed to find song: No matches found."))
			return err
		}
		tracks = d[:1]
	case lavalink.Playlist:
		tracks = d.Tracks
	}

	if err = c.Database.AddTracksToPlaylist(e.Ctx, int64(playlistID), tracks); err != nil {
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to add song to playlist", err))
		return err
	}
	_, err = e.UpdateInteractionResponse(ui.Updatef("Added `%d` songs to playlist", len(tracks)))
	return err
}

func (c *commands) OnPlaylistRemove(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	trackID := data.Int("song")

	if err := c.Database.RemovePlaylistTrack(e.Ctx, dbsqlc.RemovePlaylistTrackParams{ID: int64(trackID), UserID: int64(e.User().ID)}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to remove song from playlist", err))
	}

	return e.CreateMessage(ui.Create("Removed song from playlist"))
}

func (c *commands) OnPlaylistRemoveAutocomplete(e *handler.AutocompleteEvent) error {
	option, ok := e.Data.Option("playlist")
	if ok && option.Focused {
		return c.OnPlaylistAutocomplete(e)
	}

	option, ok = e.Data.Option("song")
	if !ok || !option.Focused {
		return e.AutocompleteResult(nil)
	}

	playlistID := e.Data.Int("playlist")
	track := e.Data.String("song")

	rows, err := c.Database.SearchPlaylistTracks(e.Ctx, dbsqlc.SearchPlaylistTracksParams{
		PlaylistID:  int64(playlistID),
		Query:       track,
		ResultLimit: 25,
	})
	if err != nil {
		return e.AutocompleteResult(nil)
	}

	choices := make([]discord.AutocompleteChoice, len(rows))
	for i, row := range rows {
		song, err := bot.DecodeTrack(row.Track)
		if err != nil {
			return e.AutocompleteResult(nil)
		}
		choices[i] = discord.AutocompleteChoiceInt{
			Name:  ui.Trim(song.Info.Title, 100),
			Value: int(row.ID),
		}
	}
	return e.AutocompleteResult(choices)
}

func (c *commands) OnPlaylistAutocomplete(e *handler.AutocompleteEvent) error {
	// /playlists add also has the song to add, which autocompletes like /play.
	if e.Data.Focused().Name == "query" {
		return c.OnPlayerPlayAutocomplete(e)
	}
	playlists, err := c.Database.SearchPlaylists(e.Ctx, dbsqlc.SearchPlaylistsParams{
		UserID:      int64(e.User().ID),
		Query:       e.Data.String("playlist"),
		ResultLimit: 25,
	})
	if err != nil {
		return e.AutocompleteResult(nil)
	}

	choices := make([]discord.AutocompleteChoice, len(playlists))
	for i, playlist := range playlists {
		choices[i] = discord.AutocompleteChoiceInt{
			Name:  ui.Trim(playlist.Name, 100),
			Value: int(playlist.ID),
		}
	}
	return e.AutocompleteResult(choices)
}

// canPlayPlaylist reports whether the user may play a playlist in a server: their own, or one shared with it.
func (c *commands) canPlayPlaylist(ctx context.Context, userID snowflake.ID, guildID snowflake.ID, playlistID int64) (bool, error) {
	shared, err := c.Database.IsPlaylistSharedWithGuild(ctx, dbsqlc.IsPlaylistSharedWithGuildParams{PlaylistID: playlistID, GuildID: int64(guildID)})
	if err != nil || shared {
		return shared, err
	}
	playlist, err := c.Database.GetPlaylist(ctx, playlistID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil && playlist.UserID == int64(userID), err
}

// OnPlaylistPlayAutocomplete offers the user's playlists, then the ones others shared with this server.
func (c *commands) OnPlaylistPlayAutocomplete(e *handler.AutocompleteEvent) error {
	query := e.Data.String("playlist")
	own, err := c.Database.SearchPlaylists(e.Ctx, dbsqlc.SearchPlaylistsParams{UserID: int64(e.User().ID), Query: query, ResultLimit: 25})
	if err != nil {
		return e.AutocompleteResult(nil)
	}
	choices := make([]discord.AutocompleteChoice, 0, 25)
	for _, playlist := range own {
		choices = append(choices, discord.AutocompleteChoiceInt{Name: ui.Trim(playlist.Name, 100), Value: int(playlist.ID)})
	}
	if e.GuildID() != nil && len(choices) < 25 {
		shared, err := c.Database.SearchGuildPlaylists(e.Ctx, dbsqlc.SearchGuildPlaylistsParams{
			GuildID:     int64(*e.GuildID()),
			UserID:      int64(e.User().ID),
			Query:       query,
			ResultLimit: int32(25 - len(choices)),
		})
		if err == nil {
			for _, playlist := range shared {
				choices = append(choices, discord.AutocompleteChoiceInt{Name: ui.Trim(playlist.Name+" (shared in this server)", 100), Value: int(playlist.ID)})
			}
		}
	}
	return e.AutocompleteResult(choices)
}
