package backend

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/jackc/pgx/v5"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/db"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

// maxPlaylistName keeps playlist names short enough for Discord's autocomplete and select menus.
const maxPlaylistName = 100

// maxPlaylistAdd caps how many songs one request adds, so a saved queue fits in one request.
const maxPlaylistAdd = 500

type createPlaylist struct {
	Name string `json:"name"`
	// Tracks are added to the new playlist right away, like when saving the queue.
	Tracks []botwire.Track `json:"tracks"`
}

// handleCreatePlaylist creates a playlist for the user, optionally with songs in it.
func (s *Server) handleCreatePlaylist(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	var body createPlaylist
	if !decodeJSON(w, r, &body) {
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > maxPlaylistName {
		writeError(w, http.StatusBadRequest, "Playlist names are 1 to 100 characters")
		return
	}
	tracks, ok := playlistTracks(w, body.Tracks)
	if !ok {
		return
	}
	playlist, err := s.Database.CreatePlaylist(r.Context(), dbsqlc.CreatePlaylistParams{Name: name, UserID: int64(current.UserID)})
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to create playlist", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to create the playlist")
		return
	}
	if err = s.Database.AddTracksToPlaylist(r.Context(), playlist.ID, tracks); err != nil {
		slog.ErrorContext(r.Context(), "failed to add playlist songs", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Created the playlist, but failed to add the songs")
		return
	}
	writeJSON(w, http.StatusCreated, libraryPlaylist{
		ID:     playlist.ID,
		Name:   playlist.Name,
		Query:  "playlist:" + strconv.FormatInt(playlist.ID, 10),
		Tracks: len(tracks),
	})
}

type addPlaylistTracks struct {
	Tracks []botwire.Track `json:"tracks"`
}

// handleAddPlaylistTracks adds songs to one of the user's playlists.
func (s *Server) handleAddPlaylistTracks(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	playlistID, err := strconv.ParseInt(r.PathValue("playlist"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "Playlist not found")
		return
	}
	var body addPlaylistTracks
	if !decodeJSON(w, r, &body) {
		return
	}
	tracks, ok := playlistTracks(w, body.Tracks)
	if !ok {
		return
	}
	if len(tracks) == 0 {
		writeError(w, http.StatusBadRequest, "There are no songs to add")
		return
	}
	playlist, err := s.Database.GetPlaylist(r.Context(), playlistID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && playlist.UserID != int64(current.UserID)) {
		writeError(w, http.StatusNotFound, "Playlist not found")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load playlist", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the playlist")
		return
	}
	if err = s.Database.AddTracksToPlaylist(r.Context(), playlist.ID, tracks); err != nil {
		slog.ErrorContext(r.Context(), "failed to add playlist songs", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to add the songs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": len(tracks)})
}

// playlistTracks turns the songs the website sends into Lavalink tracks. The encoded track is what plays; the rest
// only shows in lists, and a user can only put songs into their own playlists, so it is stored as sent.
func playlistTracks(w http.ResponseWriter, wire []botwire.Track) ([]lavalink.Track, bool) {
	if len(wire) > maxPlaylistAdd {
		writeError(w, http.StatusBadRequest, "That's too many songs at once")
		return nil, false
	}
	tracks := make([]lavalink.Track, 0, len(wire))
	for _, track := range wire {
		if track.Encoded == "" {
			writeError(w, http.StatusBadRequest, "A song is missing its track data")
			return nil, false
		}
		info := lavalink.TrackInfo{
			Title:      track.Title,
			Author:     track.Author,
			Length:     lavalink.Duration(track.Length),
			IsStream:   track.IsStream,
			SourceName: track.SourceName,
		}
		if track.URI != "" {
			info.URI = &track.URI
		}
		if track.ArtworkURL != "" {
			info.ArtworkURL = &track.ArtworkURL
		}
		if track.ISRC != "" {
			info.ISRC = &track.ISRC
		}
		tracks = append(tracks, lavalink.Track{Encoded: track.Encoded, Info: info})
	}
	return tracks, true
}

// ownPlaylist loads one of the user's playlists from the path, answering 404 for other people's.
func (s *Server) ownPlaylist(w http.ResponseWriter, r *http.Request, current *session) (dbsqlc.GetPlaylistRow, bool) {
	playlistID, err := strconv.ParseInt(r.PathValue("playlist"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "Playlist not found")
		return dbsqlc.GetPlaylistRow{}, false
	}
	playlist, err := s.Database.GetPlaylist(r.Context(), playlistID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && playlist.UserID != int64(current.UserID)) {
		writeError(w, http.StatusNotFound, "Playlist not found")
		return dbsqlc.GetPlaylistRow{}, false
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load playlist", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the playlist")
		return dbsqlc.GetPlaylistRow{}, false
	}
	return playlist, true
}

// playlistSong is a song in a playlist; ID removes it.
type playlistSong struct {
	ID    int64         `json:"id"`
	Track botwire.Track `json:"track"`
}

// handlePlaylistTracks lists the songs of one of the user's playlists, in order.
func (s *Server) handlePlaylistTracks(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	playlist, ok := s.ownPlaylist(w, r, current)
	if !ok {
		return
	}
	songs, err := s.playlistSongs(r.Context(), playlist.ID)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load playlist tracks", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the playlist")
		return
	}
	shareCode, err := s.Database.GetPlaylistShareCode(r.Context(), playlist.ID)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load playlist share code", tint.Err(err))
	}
	guildIDs, err := s.Database.ListPlaylistGuilds(r.Context(), playlist.ID)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load playlist servers", tint.Err(err))
	}
	guilds := make([]Snowflake, len(guildIDs))
	for i, id := range guildIDs {
		guilds[i] = Snowflake(id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": playlist.ID, "name": playlist.Name, "tracks": songs, "share_code": shareCode, "guilds": guilds})
}

// playlistSongs loads the songs of a playlist, in order.
func (s *Server) playlistSongs(ctx context.Context, playlistID int64) ([]playlistSong, error) {
	rows, err := s.Database.ListPlaylistTracks(ctx, playlistID)
	if err != nil {
		return nil, err
	}
	songs := make([]playlistSong, 0, len(rows))
	for _, row := range rows {
		var track lavalink.Track
		if err = json.Unmarshal(row.Track, &track); err != nil {
			continue
		}
		wire := botwire.NewTrack(track)
		// With the encoded track, the website plays single songs and copies them to other playlists.
		wire.Encoded = track.Encoded
		songs = append(songs, playlistSong{ID: row.ID, Track: wire})
	}
	return songs, nil
}

type renamePlaylist struct {
	Name string `json:"name"`
}

func (s *Server) handleRenamePlaylist(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	playlist, ok := s.ownPlaylist(w, r, current)
	if !ok {
		return
	}
	var body renamePlaylist
	if !decodeJSON(w, r, &body) {
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > maxPlaylistName {
		writeError(w, http.StatusBadRequest, "Playlist names are 1 to 100 characters")
		return
	}
	if _, err := s.Database.RenamePlaylist(r.Context(), dbsqlc.RenamePlaylistParams{ID: playlist.ID, UserID: int64(current.UserID), Name: name}); err != nil {
		slog.ErrorContext(r.Context(), "failed to rename playlist", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to rename the playlist")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeletePlaylist(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	playlist, ok := s.ownPlaylist(w, r, current)
	if !ok {
		return
	}
	if err := s.Database.DeletePlaylist(r.Context(), dbsqlc.DeletePlaylistParams{ID: playlist.ID, UserID: int64(current.UserID)}); err != nil {
		slog.ErrorContext(r.Context(), "failed to delete playlist", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to delete the playlist")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRemovePlaylistTrack(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	if _, ok := s.ownPlaylist(w, r, current); !ok {
		return
	}
	trackID, err := strconv.ParseInt(r.PathValue("track"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "Song not found")
		return
	}
	// The query only removes songs from the user's own playlists.
	if err = s.Database.RemovePlaylistTrack(r.Context(), dbsqlc.RemovePlaylistTrackParams{ID: trackID, UserID: int64(current.UserID)}); err != nil {
		slog.ErrorContext(r.Context(), "failed to remove playlist song", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to remove the song")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRemoveLikedTrack removes one of the user's liked songs.
func (s *Server) handleRemoveLikedTrack(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	trackID, err := strconv.ParseInt(r.PathValue("track"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "Song not found")
		return
	}
	if err = s.Database.RemoveLikedTrack(r.Context(), dbsqlc.RemoveLikedTrackParams{ID: trackID, UserID: int64(current.UserID)}); err != nil {
		slog.ErrorContext(r.Context(), "failed to remove liked song", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to remove the song")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type movePlaylistTrack struct {
	// To is the index the song moves to.
	To int `json:"to"`
}

func (s *Server) handleMovePlaylistTrack(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	playlist, ok := s.ownPlaylist(w, r, current)
	if !ok {
		return
	}
	trackID, err := strconv.ParseInt(r.PathValue("track"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "Song not found")
		return
	}
	var body movePlaylistTrack
	if !decodeJSON(w, r, &body) {
		return
	}
	err = s.Database.MovePlaylistTrack(r.Context(), playlist.ID, trackID, body.To)
	if errors.Is(err, db.ErrTrackNotInPlaylist) {
		writeError(w, http.StatusNotFound, "That song isn't in the playlist any more")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to move playlist song", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to move the song")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
