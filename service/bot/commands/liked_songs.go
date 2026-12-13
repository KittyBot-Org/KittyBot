package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/jackc/pgx/v5"

	"github.com/kittybot-org/kittybotgo/service/bot/db/dbsqlc"
	"github.com/kittybot-org/kittybotgo/service/bot/ui"
)

// trackRegex matches the first markdown link of a formatted track, which links the track itself.
// The link text may be wrapped in backticks and may contain escaped characters like \].
var trackRegex = regexp.MustCompile(`\[(?:\\.|[^\]\\])*]\(<(?P<url>[^>]+)>\)`)

var likedSongsCommand = discord.SlashCommandCreate{
	Name:        "liked-songs",
	Description: "Shows your liked songs.",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionSubCommand{
			Name:        "add",
			Description: "Adds a song to your liked songs.",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionString{
					Name:        "query",
					Description: "The song to add.",
					Required:    true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "remove",
			Description: "Removes a song from your liked songs.",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "song",
					Description:  "The song to remove.",
					Required:     true,
					Autocomplete: true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "show",
			Description: "Shows your liked songs.",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "clear",
			Description: "Clears your liked songs.",
		},
	},
}

func findTrackURL(content string) string {
	allMatches := trackRegex.FindAllStringSubmatch(content, -1)
	if allMatches == nil || len(allMatches) == 0 || len(allMatches[0]) == 0 {
		return ""
	}

	return allMatches[0][trackRegex.SubexpIndex("url")]
}

func (c *commands) OnLikedSongsAddButton(e *handler.ComponentEvent) error {
	var url string
	for component := range e.Message.AllComponents() {
		if text, ok := component.(discord.TextDisplayComponent); ok {
			if url = findTrackURL(text.Content); url != "" {
				break
			}
		}
	}
	if url == "" {
		return e.CreateMessage(ui.CreateError("Failed to find a song URL."))
	}

	likedTrack, err := c.Database.FindLikedTrack(e.Ctx, dbsqlc.FindLikedTrackParams{
		UserID: int64(e.User().ID),
		Uri:    url,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return e.CreateMessage(ui.CreateErr("Failed to like song", err))
	}

	if errors.Is(err, pgx.ErrNoRows) {
		if err = e.DeferCreateMessage(true); err != nil {
			return err
		}

		result, err := c.Lavalink.BestNode().Rest.LoadTracks(context.Background(), url)
		if err != nil {
			_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to like song", err))
			return err
		}

		var track lavalink.Track
		switch d := result.Data.(type) {
		case lavalink.Exception:
			_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to like song", err))
			return err
		case lavalink.Empty:
			_, err = e.UpdateInteractionResponse(ui.UpdateError("Failed to like song: No matches found."))
			return err
		case lavalink.Track:
			track = d
		case lavalink.Search:
			if len(d) == 0 {
				_, err = e.UpdateInteractionResponse(ui.UpdateError("Failed to like song: No matches found."))
				return err
			}
			track = d[0]
		case lavalink.Playlist:
			_, err = e.UpdateInteractionResponse(ui.UpdateError("Failed to like song: Playlists are not supported."))
			return err
		}

		encoded, err := json.Marshal(track)
		if err != nil {
			_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to like song", err))
			return err
		}
		if err = c.Database.AddLikedTrack(e.Ctx, dbsqlc.AddLikedTrackParams{
			UserID: int64(e.User().ID),
			Track:  encoded,
		}); err != nil {
			_, err = e.UpdateInteractionResponse(ui.UpdateError("Failed to add song to your liked songs. Please try again."))
			return err
		}
		_, err = e.UpdateInteractionResponse(ui.Updatef(ui.Icon(ui.IconLike)+" Added %s to your liked songs.", ui.FormatTrack(track, 0)))
		return err
	}

	if err = c.Database.RemoveLikedTrack(e.Ctx, likedTrack.ID); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to remove song from your liked songs", err))
	}
	removed, err := decodeTrack(likedTrack.Track)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to remove song from your liked songs", err))
	}

	create := ui.Createf(ui.Icon(ui.IconUnlike)+" Removed %s from your liked songs.", ui.FormatTrack(removed, 0))
	create.Flags = discord.MessageFlagEphemeral
	return e.CreateMessage(create)
}

func (c *commands) OnLikedSongsShow(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	likedTracks, err := c.Database.GetLikedTracks(e.Ctx, int64(e.User().ID))
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get liked songs", err))
	}

	if len(likedTracks) == 0 {
		return e.CreateMessage(ui.CreateError("You don't have any liked songs."))
	}

	content := fmt.Sprintf("Liked Songs(`%d`):\n", len(likedTracks))
	for i, row := range likedTracks {
		track, err := decodeTrack(row.Track)
		if err != nil {
			return e.CreateMessage(ui.CreateErr("Failed to get liked songs", err))
		}
		line := fmt.Sprintf("%d. %s\n", i+1, ui.FormatTrack(track, 0))
		if len([]rune(content))+len([]rune(line)) > 2000 {
			break
		}
		content += line
	}
	return e.CreateMessage(ui.Create(content))
}

func (c *commands) OnLikedSongsRemove(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	trackID := data.Int("song")

	if err := c.Database.RemoveLikedTrack(e.Ctx, int64(trackID)); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to remove song from your liked songs", err))
	}

	return e.CreateMessage(ui.Create("Removed song from your liked songs."))
}

func (c *commands) OnLikedSongsAutocomplete(e *handler.AutocompleteEvent) error {
	query := e.Data.String("song")
	likedTracks, err := c.Database.SearchLikedTracks(e.Ctx, dbsqlc.SearchLikedTracksParams{
		UserID:      int64(e.User().ID),
		Query:       query,
		ResultLimit: 25,
	})
	if err != nil {
		return e.AutocompleteResult(nil)
	}

	choices := make([]discord.AutocompleteChoice, len(likedTracks))
	for i, row := range likedTracks {
		track, err := decodeTrack(row.Track)
		if err != nil {
			return e.AutocompleteResult(nil)
		}
		choices[i] = discord.AutocompleteChoiceInt{
			Name:  ui.Trim(track.Info.Title, 100),
			Value: int(row.ID),
		}
	}
	return e.AutocompleteResult(choices)
}

func (c *commands) OnLikedSongsClear(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if err := c.Database.ClearLikedTracks(e.Ctx, int64(e.User().ID)); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to clear liked songs", err))
	}
	return e.CreateMessage(ui.Create("Cleared liked songs."))
}
