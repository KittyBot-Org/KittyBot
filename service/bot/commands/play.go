package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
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
	if err = c.CheckMusicVoice(e.Ctx, *e.GuildID(), channelID); err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}

	// Say so before deferring when they have to wait, so it doesn't show in the channel.
	mayPlay := c.mayControl(e.Ctx, *e.GuildID(), e.Member())
	if !mayPlay {
		if err = c.CheckProposer(*e.GuildID(), e.User().ID); err != nil {
			return e.CreateMessage(ui.CreateError(err.Error()))
		}
	}

	player := c.Lavalink.Player(*e.GuildID())
	if player.Node == nil || c.Waiting(*e.GuildID()) {
		return e.CreateMessage(ui.CreateError(bot.ErrWaiting.Message))
	}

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

	_, err = e.UpdateInteractionResponse(c.updatePlayer(*e.GuildID(), queued(track, tracks, source)))
	return err
}

const (
	// savedSuggestions is how many of the user's own songs and playlists show next to what a search finds.
	savedSuggestions = 6
	// suggestionsTimeout is how long the suggestions wait for a search. Discord drops answers after three seconds.
	suggestionsTimeout = 1800 * time.Millisecond
	// minSuggestionQuery is how much is typed before searching for it.
	minSuggestionQuery = 3
)

// OnPlayerPlayAutocomplete suggests the user's liked songs, playlists and history, and once they typed something,
// songs, albums, artists and playlists on the chosen source.
func (c *commands) OnPlayerPlayAutocomplete(e *handler.AutocompleteEvent) error {
	query := strings.TrimSpace(e.Data.String("query"))
	source := e.Data.String("source")

	found := make(chan []discord.AutocompleteChoice, 1)
	go func() { found <- c.searchSuggestions(e.Ctx, query, source) }()

	tracks, err := c.Database.SearchPlay(e.Ctx, dbsqlc.SearchPlayParams{
		UserID:      int64(e.User().ID),
		Query:       query,
		ResultLimit: 25,
	})
	if err != nil {
		slog.Error("error searching play", tint.Err(err))
	}
	saved := make([]discord.AutocompleteChoice, 0, len(tracks))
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

		saved = append(saved, discord.AutocompleteChoiceString{
			Name:  ui.Trim(prefix+playName(track.Name), 100),
			Value: fmt.Sprintf("%s:%d", track.Type, track.ID),
		})
	}
	return e.AutocompleteResult(playChoices(query, saved, <-found))
}

// playChoices puts the typed query first, then a few saved songs, then what the search found. What is left of
// Discord's 25 choices goes to more saved songs.
func playChoices(query string, saved []discord.AutocompleteChoice, found []discord.AutocompleteChoice) []discord.AutocompleteChoice {
	choices := make([]discord.AutocompleteChoice, 0, 25)
	if query != "" && len([]rune(query)) <= 100 {
		choices = append(choices, discord.AutocompleteChoiceString{
			Name:  ui.Trim(fmt.Sprintf("🔎 %s", query), 100),
			Value: query,
		})
	}
	first := min(len(saved), max(savedSuggestions, 25-len(choices)-len(found)))
	choices = append(choices, saved[:first]...)
	choices = append(choices, found...)
	return choices[:min(len(choices), 25)]
}

// searchSuggestions are the songs, albums, artists and playlists a search for query finds. It finds nothing rather than
// failing or taking too long.
func (c *commands) searchSuggestions(ctx context.Context, query string, source string) []discord.AutocompleteChoice {
	node := c.Lavalink.BestNode()
	if node == nil || len([]rune(query)) < minSuggestionQuery {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, suggestionsTimeout)
	defer cancel()
	tracks, collections, err := bot.SearchCollections(ctx, node, query, source)
	if err != nil {
		slog.DebugContext(ctx, "failed to search for suggestions", slog.String("query", query), tint.Err(err))
		return nil
	}
	return foundChoices(tracks, collections)
}

// foundChoices lists some songs, albums, artists and playlists, whose values are their links.
func foundChoices(tracks []lavalink.Track, collections []botwire.Collection) []discord.AutocompleteChoice {
	var choices []discord.AutocompleteChoice
	add := func(icon string, name string, author string, url string) bool {
		// Discord refuses the whole list for one value over 100 characters.
		if url == "" || len([]rune(url)) > 100 {
			return false
		}
		if author != "" {
			name += " - " + author
		}
		choices = append(choices, discord.AutocompleteChoiceString{Name: ui.Trim(icon+" "+name, 100), Value: url})
		return true
	}
	songs := 0
	for _, track := range tracks {
		if songs == 7 {
			break
		}
		if track.Info.URI != nil && add("🎵", track.Info.Title, track.Info.Author, *track.Info.URI) {
			songs++
		}
	}
	icons := map[string]string{"album": "💿", "artist": "🎤", "playlist": "📃"}
	limits := map[string]int{"album": 4, "artist": 3, "playlist": 4}
	for _, collection := range collections {
		if limits[collection.Type] > 0 && add(icons[collection.Type], collection.Name, collection.Author, collection.URL) {
			limits[collection.Type]--
		}
	}
	return choices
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
