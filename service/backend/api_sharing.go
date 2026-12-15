package backend

import (
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

// Playlists are shared two ways: by a secret link anyone can open, and with servers, where every member sees them in
// the player and can play them. Only the owner changes a playlist; others can save a copy.

// sharedPlaylist is a playlist someone else made, as people it was shared with see it.
type sharedPlaylist struct {
	ID     int64          `json:"id"`
	Name   string         `json:"name"`
	Owner  userInfo       `json:"owner"`
	Query  string         `json:"query,omitempty"`
	Count  int64          `json:"tracks_count"`
	Tracks []playlistSong `json:"tracks,omitempty"`
}

// handleSharePlaylistLink gives one of the user's playlists a share link, keeping the one it has.
func (s *Server) handleSharePlaylistLink(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	playlist, ok := s.ownPlaylist(w, r, current)
	if !ok {
		return
	}
	code, err := s.Database.GetPlaylistShareCode(r.Context(), playlist.ID)
	if err == nil && code == "" {
		code = rand.Text()
		_, err = s.Database.SetPlaylistShareCode(r.Context(), dbsqlc.SetPlaylistShareCodeParams{
			ShareCode: pgtype.Text{String: code, Valid: true},
			ID:        playlist.ID,
			UserID:    int64(current.UserID),
		})
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to share playlist", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to share the playlist")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"share_code": code})
}

// handleUnsharePlaylistLink removes a playlist's share link, so the old link stops working.
func (s *Server) handleUnsharePlaylistLink(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	playlist, ok := s.ownPlaylist(w, r, current)
	if !ok {
		return
	}
	if _, err := s.Database.SetPlaylistShareCode(r.Context(), dbsqlc.SetPlaylistShareCodeParams{ID: playlist.ID, UserID: int64(current.UserID)}); err != nil {
		slog.ErrorContext(r.Context(), "failed to unshare playlist", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to stop sharing the playlist")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSharedPlaylist shows a playlist by its share link. It needs no login.
func (s *Server) handleSharedPlaylist(w http.ResponseWriter, r *http.Request) {
	playlist, err := s.Database.GetPlaylistByShareCode(r.Context(), pgtype.Text{String: r.PathValue("code"), Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "This playlist isn't shared (any more)")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load shared playlist", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the playlist")
		return
	}
	s.writeSharedPlaylist(w, r, playlist.ID, playlist.Name, playlist.UserID, "")
}

func (s *Server) writeSharedPlaylist(w http.ResponseWriter, r *http.Request, id int64, name string, owner int64, query string) {
	songs, err := s.playlistSongs(r.Context(), id)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load playlist tracks", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the playlist")
		return
	}
	writeJSON(w, http.StatusOK, sharedPlaylist{
		ID:     id,
		Name:   name,
		Owner:  s.userInfoOf(r, snowflake.ID(owner)),
		Query:  query,
		Count:  int64(len(songs)),
		Tracks: songs,
	})
}

// handleGuildPlaylists lists the playlists shared with a server.
func (s *Server) handleGuildPlaylists(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	rows, err := s.Database.ListGuildPlaylists(r.Context(), int64(guild.ID))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load server playlists", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the server's playlists")
		return
	}
	playlists := make([]sharedPlaylist, len(rows))
	for i, row := range rows {
		playlists[i] = sharedPlaylist{
			ID:    row.ID,
			Name:  row.Name,
			Owner: s.userInfoOf(r, snowflake.ID(row.UserID)),
			Query: "playlist:" + strconv.FormatInt(row.ID, 10),
			Count: row.Tracks,
		}
	}
	writeJSON(w, http.StatusOK, playlists)
}

// guildPlaylistID reads the playlist in the path; ok is false when it isn't a number.
func guildPlaylistID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("playlist"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "Playlist not found")
		return 0, false
	}
	return id, true
}

// handleGuildPlaylist shows the songs of a playlist shared with the server.
func (s *Server) handleGuildPlaylist(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	id, ok := guildPlaylistID(w, r)
	if !ok {
		return
	}
	shared, err := s.Database.IsPlaylistSharedWithGuild(r.Context(), dbsqlc.IsPlaylistSharedWithGuildParams{PlaylistID: id, GuildID: int64(guild.ID)})
	if err == nil && !shared {
		writeError(w, http.StatusNotFound, "That playlist isn't shared with this server")
		return
	}
	var playlist dbsqlc.GetPlaylistRow
	if err == nil {
		playlist, err = s.Database.GetPlaylist(r.Context(), id)
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load server playlist", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the playlist")
		return
	}
	s.writeSharedPlaylist(w, r, playlist.ID, playlist.Name, playlist.UserID, "playlist:"+strconv.FormatInt(playlist.ID, 10))
}

// handleShareGuildPlaylist shares one of the user's playlists with a server they are in.
func (s *Server) handleShareGuildPlaylist(w http.ResponseWriter, r *http.Request, current *session, _ login, guild guildAccess) {
	playlist, ok := s.ownPlaylist(w, r, current)
	if !ok {
		return
	}
	if err := s.Database.SharePlaylistWithGuild(r.Context(), dbsqlc.SharePlaylistWithGuildParams{PlaylistID: playlist.ID, GuildID: int64(guild.ID)}); err != nil {
		slog.ErrorContext(r.Context(), "failed to share playlist with server", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to share the playlist")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleUnshareGuildPlaylist takes a playlist out of a server. The owner can, and so can the server's moderators,
// who keep shared playlists in check.
func (s *Server) handleUnshareGuildPlaylist(w http.ResponseWriter, r *http.Request, current *session, _ login, guild guildAccess) {
	id, ok := guildPlaylistID(w, r)
	if !ok {
		return
	}
	if guild.Access < accessModerator {
		playlist, err := s.Database.GetPlaylist(r.Context(), id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && playlist.UserID != int64(current.UserID)) {
			writeError(w, http.StatusForbidden, "Only its owner and moderators can take a playlist out of the server")
			return
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "failed to load playlist", tint.Err(err))
			writeError(w, http.StatusInternalServerError, "Failed to load the playlist")
			return
		}
	}
	if err := s.Database.UnsharePlaylistFromGuild(r.Context(), dbsqlc.UnsharePlaylistFromGuildParams{PlaylistID: id, GuildID: int64(guild.ID)}); err != nil {
		slog.ErrorContext(r.Context(), "failed to unshare playlist from server", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to take the playlist out of the server")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
