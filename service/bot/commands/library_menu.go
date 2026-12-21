package commands

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// The playlist and liked songs menus. They show the clicking user's own library, so a custom id only needs the page,
// and the playlist for a playlist's songs.

func (c *commands) OnPlaylistsList(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	list, err := c.playlistsList(e.Ctx, e.User().ID, e.GuildID(), 0, "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get playlists", err))
	}
	return e.CreateMessage(ui.CreateList(c.withWebPlayer(e.GuildID(), list)))
}

// playlistsList draws a page of the user's playlists, with the ones others shared with the guild to play.
func (c *commands) playlistsList(ctx context.Context, userID snowflake.ID, guildID *snowflake.ID, page int, notice string) (ui.List, error) {
	playlists, err := c.Database.GetPlaylists(ctx, int64(userID))
	if err != nil {
		return ui.List{}, err
	}
	page, pages, start, end := ui.Paginate(len(playlists), page)
	list := ui.List{
		Title:  fmt.Sprintf("Your playlists · %d", len(playlists)),
		Notice: notice,
		Empty:  "You have no playlists yet. Make one with New playlist in the menu.",
		Page:   page,
		Pages:  pages,
		PageID: func(page int) string { return fmt.Sprintf("/playlists/list/%d", page) },
	}
	var options []discord.StringSelectMenuOption
	for i, playlist := range playlists[start:end] {
		list.Lines = append(list.Lines, fmt.Sprintf("`%d.` %s", start+i+1, playlist.Name))
		options = append(options, ui.Option(playlist.Name, strconv.FormatInt(playlist.ID, 10), ""))
	}
	list.Selects = []ui.ListSelect{
		{CustomID: "/playlists/open", Placeholder: "Open a playlist", Options: options},
		{CustomID: "/playlists/play-shared", Placeholder: "Play one shared in this server", Options: c.sharedPlaylists(ctx, userID, guildID)},
	}
	list.More = []discord.MenuActionItemComponent{
		discord.NewDefaultMenuActionItem("New playlist", playlistNewID).
			WithDescription("Makes an empty playlist and opens it").
			WithEmoji(ui.Emoji(ui.IconAdd)),
	}
	return list, nil
}

func (c *commands) OnPlaylistsPage(e *handler.ComponentEvent) error {
	list, err := c.playlistsList(e.Ctx, e.User().ID, e.GuildID(), pageVar(e.Vars), "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get playlists", err))
	}
	return e.UpdateMessage(ui.UpdateList(c.withWebPlayer(e.GuildID(), list)))
}

func (c *commands) OnPlaylistOpen(e *handler.ComponentEvent) error {
	playlistID, _ := strconv.ParseInt(selected(e), 10, 64)
	return c.updatePlaylistView(e, playlistID, 0, "")
}

func (c *commands) OnPlaylistPage(e *handler.ComponentEvent) error {
	return c.updatePlaylistView(e, playlistVar(e.Vars), pageVar(e.Vars), "")
}

func (c *commands) updatePlaylistView(e *handler.ComponentEvent, playlistID int64, page int, notice string) error {
	list, err := c.playlistView(e.Ctx, e.User().ID, e.GuildID(), playlistID, page, notice)
	if err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	return e.UpdateMessage(ui.UpdateList(c.withWebPlayer(e.GuildID(), list)))
}

// errNotYours is returned for a playlist of someone else, which only its owner can open.
var errNotYours = errors.New("that playlist isn't yours")

// ownPlaylist loads one of the user's playlists.
func (c *commands) ownPlaylist(ctx context.Context, userID snowflake.ID, playlistID int64) (dbsqlc.GetPlaylistRow, error) {
	playlist, err := c.Database.GetPlaylist(ctx, playlistID)
	if err != nil {
		return dbsqlc.GetPlaylistRow{}, err
	}
	if playlist.UserID != int64(userID) {
		return dbsqlc.GetPlaylistRow{}, errNotYours
	}
	return playlist, nil
}

// playlistView draws a page of one of the user's playlists. In a guild where a song plays, the menu offers to add it.
func (c *commands) playlistView(ctx context.Context, userID snowflake.ID, guildID *snowflake.ID, playlistID int64, page int, notice string) (ui.List, error) {
	playlist, err := c.ownPlaylist(ctx, userID, playlistID)
	if err != nil {
		return ui.List{}, err
	}
	rows, err := c.Database.ListPlaylistTracks(ctx, playlistID)
	if err != nil {
		return ui.List{}, err
	}
	page, pages, start, end := ui.Paginate(len(rows), page)
	list := ui.List{
		Title:  fmt.Sprintf("%s · %d %s", playlist.Name, len(rows), songs(len(rows))),
		Notice: notice,
		Empty:  "This playlist is empty. Add songs from the menu.",
		Page:   page,
		Pages:  pages,
		PageID: func(page int) string { return fmt.Sprintf("/playlists/%d/page/%d", playlistID, page) },
	}
	var options []discord.StringSelectMenuOption
	for i, row := range rows[start:end] {
		track, err := bot.DecodeTrack(row.Track)
		if err != nil {
			return ui.List{}, err
		}
		list.Lines = append(list.Lines, fmt.Sprintf("`%d.` %s", start+i+1, ui.FormatTrack(track, 0)))
		options = append(options, ui.Option(fmt.Sprintf("%d. %s", start+i+1, track.Info.Title), strconv.FormatInt(row.ID, 10), track.Info.Author))
	}
	list.Selects = []ui.ListSelect{{CustomID: fmt.Sprintf("/playlists/%d/remove/%d", playlistID, page), Placeholder: "Remove a song", Options: options}}
	list.Buttons = []discord.ActionRowSubComponent{
		discord.NewPrimaryButton("Play", fmt.Sprintf("/playlists/%d/play", playlistID)).
			WithEmoji(ui.Emoji(ui.IconPlay)).
			WithDisabled(len(rows) == 0),
		discord.NewSecondaryButton("All playlists", "/playlists/list/0"),
	}
	list.More = []discord.MenuActionItemComponent{
		discord.NewDefaultMenuActionItem("Add songs", fmt.Sprintf("/playlists/%d/add/%d", playlistID, page)).
			WithDescription("Adds a song, or all of a playlist or album, by link or search").
			WithEmoji(ui.Emoji(ui.IconAdd)),
	}
	if track := c.playingTrack(guildID); track != nil {
		list.More = append(list.More, discord.NewDefaultMenuActionItem("Add the playing song", fmt.Sprintf("/playlists/%d/add-playing/%d", playlistID, page)).
			WithDescription(ui.Trim(track.Info.Title, 100)).
			WithEmoji(ui.Emoji(ui.IconMusic)))
	}
	list.More = append(list.More,
		discord.NewDefaultMenuActionItem("Rename", fmt.Sprintf("/playlists/%d/rename/%d", playlistID, page)).
			WithDescription("Gives the playlist a new name"),
		discord.NewDangerMenuActionItem("Delete playlist", fmt.Sprintf("/playlists/%d/delete-ask/%d", playlistID, page)).
			WithDescription("Asks first, a deleted playlist can't be brought back"),
	)
	return list, nil
}

func (c *commands) OnPlaylistRemoveSelect(e *handler.ComponentEvent) error {
	playlistID := playlistVar(e.Vars)
	if _, err := c.ownPlaylist(e.Ctx, e.User().ID, playlistID); err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	rowID, _ := strconv.ParseInt(selected(e), 10, 64)
	if err := c.Database.RemovePlaylistTrack(e.Ctx, dbsqlc.RemovePlaylistTrackParams{ID: rowID, UserID: int64(e.User().ID)}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to remove song from playlist", err))
	}
	return c.updatePlaylistView(e, playlistID, pageVar(e.Vars), "Removed the song")
}

func (c *commands) OnPlaylistPlayButton(e *handler.ComponentEvent) error {
	playlist, err := c.ownPlaylist(e.Ctx, e.User().ID, playlistVar(e.Vars))
	if err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	_, tracks, err := c.Database.LoadPlaylist(e.Ctx, playlist.ID)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get playlist", err))
	}
	return c.playFromMenu(e, tracks, fmt.Sprintf(" from playlist `%s`", playlist.Name))
}

// OnPlaylistDeleteAsk asks before deleting, since a playlist can't be brought back.
func (c *commands) OnPlaylistDeleteAsk(e *handler.ComponentEvent) error {
	playlistID := playlistVar(e.Vars)
	list, err := c.playlistView(e.Ctx, e.User().ID, e.GuildID(), playlistID, pageVar(e.Vars), "")
	if err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	list.Notice = "Delete this playlist? This can't be undone."
	list.Selects = nil
	list.More = nil
	list.Buttons = []discord.ActionRowSubComponent{
		discord.NewDangerButton("Yes, delete it", fmt.Sprintf("/playlists/%d/delete-yes", playlistID)),
		discord.NewSecondaryButton("Cancel", fmt.Sprintf("/playlists/%d/page/%d", playlistID, list.Page)),
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

func (c *commands) OnPlaylistDeleteYes(e *handler.ComponentEvent) error {
	playlist, err := c.ownPlaylist(e.Ctx, e.User().ID, playlistVar(e.Vars))
	if err != nil {
		return e.CreateMessage(libraryError(err, "Failed to get playlist"))
	}
	if err = c.Database.DeletePlaylist(e.Ctx, dbsqlc.DeletePlaylistParams{ID: playlist.ID, UserID: int64(e.User().ID)}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to delete playlist", err))
	}
	list, err := c.playlistsList(e.Ctx, e.User().ID, e.GuildID(), 0, fmt.Sprintf("Deleted playlist %s", playlist.Name))
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get playlists", err))
	}
	return e.UpdateMessage(ui.UpdateList(c.withWebPlayer(e.GuildID(), list)))
}

func (c *commands) OnLikedSongsShow(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	list, err := c.likedList(e.Ctx, e.User().ID, 0, "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get liked songs", err))
	}
	return e.CreateMessage(ui.CreateList(c.withWebPlayer(e.GuildID(), list)))
}

func (c *commands) likedList(ctx context.Context, userID snowflake.ID, page int, notice string) (ui.List, error) {
	rows, err := c.Database.GetLikedTracks(ctx, int64(userID))
	if err != nil {
		return ui.List{}, err
	}
	page, pages, start, end := ui.Paginate(len(rows), page)
	list := ui.List{
		Title:  fmt.Sprintf("Liked songs · %d", len(rows)),
		Notice: notice,
		Empty:  "You haven't liked any songs yet. Like the playing song with the " + ui.Icon(ui.IconLike) + " button.",
		Page:   page,
		Pages:  pages,
		PageID: func(page int) string { return fmt.Sprintf("/liked-songs/page/%d", page) },
	}
	var options []discord.StringSelectMenuOption
	for i, row := range rows[start:end] {
		track, err := bot.DecodeTrack(row.Track)
		if err != nil {
			return ui.List{}, err
		}
		list.Lines = append(list.Lines, fmt.Sprintf("`%d.` %s", start+i+1, ui.FormatTrack(track, 0)))
		options = append(options, ui.Option(fmt.Sprintf("%d. %s", start+i+1, track.Info.Title), strconv.FormatInt(row.ID, 10), track.Info.Author))
	}
	list.Selects = []ui.ListSelect{
		{CustomID: "/liked-songs/play", Placeholder: "Play a song", Options: options},
		{CustomID: fmt.Sprintf("/liked-songs/remove/%d", page), Placeholder: "Remove a song", Options: options},
	}
	if len(rows) > 0 {
		list.Buttons = []discord.ActionRowSubComponent{
			discord.NewPrimaryButton("Play all", "/liked-songs/play-all").WithEmoji(ui.Emoji(ui.IconPlay)),
		}
		list.More = []discord.MenuActionItemComponent{
			discord.NewDangerMenuActionItem("Clear", fmt.Sprintf("/liked-songs/clear-ask/%d", page)).
				WithDescription("Asks first, then removes all your liked songs").
				WithEmoji(ui.Emoji(ui.IconClear)),
		}
	}
	return list, nil
}

func (c *commands) updateLikedList(e *handler.ComponentEvent, notice string) error {
	list, err := c.likedList(e.Ctx, e.User().ID, pageVar(e.Vars), notice)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get liked songs", err))
	}
	return e.UpdateMessage(ui.UpdateList(c.withWebPlayer(e.GuildID(), list)))
}

func (c *commands) OnLikedSongsPage(e *handler.ComponentEvent) error {
	return c.updateLikedList(e, "")
}

func (c *commands) OnLikedSongsRemoveSelect(e *handler.ComponentEvent) error {
	rowID, _ := strconv.ParseInt(selected(e), 10, 64)
	if err := c.Database.RemoveLikedTrack(e.Ctx, dbsqlc.RemoveLikedTrackParams{ID: rowID, UserID: int64(e.User().ID)}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to remove song from your liked songs", err))
	}
	return c.updateLikedList(e, "Removed the song from your liked songs")
}

func (c *commands) OnLikedSongsPlaySelect(e *handler.ComponentEvent) error {
	rowID, _ := strconv.ParseInt(selected(e), 10, 64)
	row, err := c.Database.GetLikedTrack(e.Ctx, rowID)
	if err != nil || row.UserID != int64(e.User().ID) {
		return e.CreateMessage(ui.CreateError("That song isn't in your liked songs any more"))
	}
	track, err := bot.DecodeTrack(row.Track)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get liked songs", err))
	}
	return c.playFromMenu(e, []lavalink.Track{track}, "")
}

func (c *commands) OnLikedSongsPlayAll(e *handler.ComponentEvent) error {
	rows, err := c.Database.GetLikedTracks(e.Ctx, int64(e.User().ID))
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get liked songs", err))
	}
	tracks := make([]lavalink.Track, 0, len(rows))
	for _, row := range rows {
		track, err := bot.DecodeTrack(row.Track)
		if err != nil {
			return e.CreateMessage(ui.CreateErr("Failed to get liked songs", err))
		}
		tracks = append(tracks, track)
	}
	return c.playFromMenu(e, tracks, " from your liked songs")
}

// OnLikedSongsClearAsk asks before clearing, since liked songs can't be brought back.
func (c *commands) OnLikedSongsClearAsk(e *handler.ComponentEvent) error {
	list, err := c.likedList(e.Ctx, e.User().ID, pageVar(e.Vars), "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get liked songs", err))
	}
	list.Notice = "Remove all your liked songs? This can't be undone."
	list.Selects = nil
	list.More = nil
	list.Buttons = []discord.ActionRowSubComponent{
		discord.NewDangerButton("Yes, clear them", "/liked-songs/clear-yes"),
		discord.NewSecondaryButton("Cancel", fmt.Sprintf("/liked-songs/page/%d", list.Page)),
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

func (c *commands) OnLikedSongsClearYes(e *handler.ComponentEvent) error {
	if err := c.Database.ClearLikedTracks(e.Ctx, int64(e.User().ID)); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to clear liked songs", err))
	}
	return c.updateLikedList(e, "Cleared your liked songs")
}

// playFromMenu plays tracks in the clicking user's voice channel and posts the player in the channel, like /play.
// The menu itself stays as it is.
func (c *commands) playFromMenu(e *handler.ComponentEvent, tracks []lavalink.Track, source string) error {
	if len(tracks) == 0 {
		return e.CreateMessage(ui.CreateError("There is nothing to play"))
	}
	// The menus work anywhere, playing from them only where the music is.
	if err := c.checkMusicChannel(e.Ctx, e.ComponentInteraction); err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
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
	if !c.mayControl(e.Ctx, *e.GuildID(), e.Member()) {
		return e.CreateMessage(c.proposeTracks(e.Ctx, e.ComponentInteraction, tracks, source))
	}
	if err = e.DeferCreateMessage(false); err != nil {
		return err
	}
	if err = c.ConnectVoice(e.Ctx, *e.GuildID(), channelID); err != nil {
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

func playlistVar(vars map[string]string) int64 {
	id, _ := strconv.ParseInt(vars["playlist"], 10, 64)
	return id
}

// libraryError explains a playlist that is gone or someone else's, and reports other errors as they are.
func libraryError(err error, message string) discord.MessageCreate {
	if errors.Is(err, errNotYours) {
		return ui.CreateError("That playlist isn't yours")
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ui.CreateError("That playlist doesn't exist any more")
	}
	return ui.CreateErr(message, err)
}
