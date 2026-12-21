package commands

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// playlistCommand opens the playlist menu, where playlists are made, filled, played, renamed and deleted.
var playlistCommand = discord.SlashCommandCreate{
	Name:        "playlist",
	Description: "Shows your playlists, to play, fill and change them",
}

// maxPlaylistName keeps playlist names short enough for Discord's select menus, like the website does.
const maxPlaylistName = 100

// The menu's actions that open a modal. The modal's custom id is the action's, so its submit lands next to it.
const playlistNewID = "/playlists/new"

// OnPlaylistNew asks for the name of a new playlist.
func (c *commands) OnPlaylistNew(e *handler.ComponentEvent) error {
	return e.Modal(discord.NewModalCreate(playlistNewID, "New playlist",
		discord.NewLabel("Name", discord.NewShortTextInput("name").WithMaxLength(maxPlaylistName)),
	))
}

// OnPlaylistNewModal makes the playlist and opens it in the menu.
func (c *commands) OnPlaylistNewModal(e *handler.ModalEvent) error {
	name := strings.TrimSpace(e.Data.Text("name"))
	if name == "" {
		return e.CreateMessage(ui.CreateError("A playlist needs a name"))
	}
	playlist, err := c.Database.CreatePlaylist(e.Ctx, dbsqlc.CreatePlaylistParams{Name: name, UserID: int64(e.User().ID)})
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to create playlist", err))
	}
	list, err := c.playlistView(e.Ctx, e.User().ID, e.GuildID(), playlist.ID, 0, "Created the playlist. Add songs from the menu.")
	if err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	return e.UpdateMessage(ui.UpdateList(c.withWebPlayer(e.GuildID(), list)))
}

// OnPlaylistRename asks for the playlist's new name.
func (c *commands) OnPlaylistRename(e *handler.ComponentEvent) error {
	playlist, err := c.ownPlaylist(e.Ctx, e.User().ID, playlistVar(e.Vars))
	if err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	return e.Modal(discord.NewModalCreate(e.Data.CustomID(), "Rename "+ui.Trim(playlist.Name, 38),
		discord.NewLabel("Name", discord.NewShortTextInput("name").WithMaxLength(maxPlaylistName).WithValue(playlist.Name)),
	))
}

func (c *commands) OnPlaylistRenameModal(e *handler.ModalEvent) error {
	playlistID := playlistVar(e.Vars)
	name := strings.TrimSpace(e.Data.Text("name"))
	if name == "" {
		return e.CreateMessage(ui.CreateError("A playlist needs a name"))
	}
	if _, err := c.ownPlaylist(e.Ctx, e.User().ID, playlistID); err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	if _, err := c.Database.RenamePlaylist(e.Ctx, dbsqlc.RenamePlaylistParams{ID: playlistID, UserID: int64(e.User().ID), Name: name}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to rename the playlist", err))
	}
	list, err := c.playlistView(e.Ctx, e.User().ID, e.GuildID(), playlistID, pageVar(e.Vars), "Renamed the playlist")
	if err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	return e.UpdateMessage(ui.UpdateList(c.withWebPlayer(e.GuildID(), list)))
}

// OnPlaylistAdd asks for a song to add, as a link or a search like /play takes.
func (c *commands) OnPlaylistAdd(e *handler.ComponentEvent) error {
	playlist, err := c.ownPlaylist(e.Ctx, e.User().ID, playlistVar(e.Vars))
	if err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	sources := make([]discord.StringSelectMenuOption, len(searchSources))
	for i, source := range searchSources {
		sources[i] = discord.NewStringSelectMenuOption(source.Name, source.Value)
	}
	return e.Modal(discord.NewModalCreate(e.Data.CustomID(), "Add to "+ui.Trim(playlist.Name, 38),
		discord.NewLabel("Song", discord.NewShortTextInput("query").WithPlaceholder("A link, or what to search for")).
			WithDescription("A link to a playlist or album adds all of its songs"),
		discord.NewLabel("Search on", discord.NewStringSelectMenu("source", "The usual search", sources...).
			WithRequired(false).
			WithMinValues(0)).
			WithDescription("Only used when the song isn't a link"),
	))
}

// OnPlaylistAddModal loads the songs and adds them. Loading can take a while, so it defers and redraws the menu after.
func (c *commands) OnPlaylistAddModal(e *handler.ModalEvent) error {
	playlistID := playlistVar(e.Vars)
	query := strings.TrimSpace(e.Data.Text("query"))
	if query == "" {
		return e.CreateMessage(ui.CreateError("Type a link or what to search for"))
	}
	var source string
	if values := e.Data.StringValues("source"); len(values) > 0 {
		source = values[0]
	}
	if _, err := c.ownPlaylist(e.Ctx, e.User().ID, playlistID); err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	node := c.Lavalink.BestNode()
	if node == nil {
		return e.CreateMessage(ui.CreateError(bot.ErrWaiting.Message))
	}
	if err := e.DeferUpdateMessage(); err != nil {
		return err
	}

	// Failures go to a follow-up only the user sees, so the menu stays as it was.
	fail := func(message discord.MessageCreate) error {
		_, err := e.CreateFollowupMessage(onlyYou(message))
		return err
	}
	tracks, _, err := c.LoadQuery(e.Ctx, node, query, source)
	if errors.Is(err, bot.ErrNoResults) {
		return fail(ui.CreateError("No results found for %s", query))
	}
	if err != nil {
		return fail(ui.CreateErr("Failed to load `%s`", err, query))
	}
	if err = c.Database.AddTracksToPlaylist(e.Ctx, playlistID, tracks); err != nil {
		return fail(ui.CreateErr("Failed to add the songs", err))
	}

	notice := fmt.Sprintf("Added %d %s", len(tracks), songs(len(tracks)))
	if len(tracks) == 1 {
		notice = "Added " + tracks[0].Info.Title
	}
	list, err := c.playlistView(e.Ctx, e.User().ID, e.GuildID(), playlistID, lastPage, notice)
	if err != nil {
		return fail(libraryError(err, "Failed to get playlist"))
	}
	_, err = e.UpdateInteractionResponse(ui.UpdateList(c.withWebPlayer(e.GuildID(), list)))
	return err
}

// lastPage is a page past every list, which Paginate turns into the last one: where added songs show up.
const lastPage = 1 << 30

// OnPlaylistAddPlaying adds the song playing in this server.
func (c *commands) OnPlaylistAddPlaying(e *handler.ComponentEvent) error {
	playlistID := playlistVar(e.Vars)
	if _, err := c.ownPlaylist(e.Ctx, e.User().ID, playlistID); err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	track := c.playingTrack(e.GuildID())
	if track == nil {
		return e.CreateMessage(ui.CreateError("Nothing is playing right now"))
	}
	if err := c.Database.AddTracksToPlaylist(e.Ctx, playlistID, []lavalink.Track{*track}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to add the song", err))
	}
	return c.updatePlaylistView(e, playlistID, lastPage, "Added "+track.Info.Title)
}

// playingTrack is the song playing in the guild, or nil outside one or when nothing plays.
func (c *commands) playingTrack(guildID *snowflake.ID) *lavalink.Track {
	if guildID == nil {
		return nil
	}
	if player := c.Lavalink.ExistingPlayer(*guildID); player != nil {
		return player.Track
	}
	return nil
}

// OnPlaylistPlayShared plays a playlist that someone else shared with this server.
func (c *commands) OnPlaylistPlayShared(e *handler.ComponentEvent) error {
	playlistID, _ := strconv.ParseInt(selected(e), 10, 64)
	// The id comes from the menu, but a playlist can be unshared since it was drawn.
	if ok, err := c.canPlayPlaylist(e.Ctx, e.User().ID, *e.GuildID(), playlistID); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get playlist", err))
	} else if !ok {
		return e.CreateMessage(ui.CreateError("That playlist isn't shared with this server any more"))
	}
	playlist, tracks, err := c.Database.LoadPlaylist(e.Ctx, playlistID)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get playlist", err))
	}
	return c.playFromMenu(e, tracks, fmt.Sprintf(" from playlist `%s`", playlist.Name))
}

// sharedPlaylists are the playlists others shared with the guild, for the menu to play, at most a select menu's worth.
func (c *commands) sharedPlaylists(ctx context.Context, userID snowflake.ID, guildID *snowflake.ID) []discord.StringSelectMenuOption {
	if guildID == nil {
		return nil
	}
	shared, err := c.Database.ListGuildPlaylists(ctx, int64(*guildID))
	if err != nil {
		return nil
	}
	var options []discord.StringSelectMenuOption
	for _, playlist := range shared {
		if playlist.UserID == int64(userID) || len(options) == 25 {
			continue
		}
		options = append(options, ui.Option(playlist.Name, strconv.FormatInt(playlist.ID, 10),
			fmt.Sprintf("%d %s", playlist.Tracks, songs(int(playlist.Tracks)))))
	}
	return options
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
