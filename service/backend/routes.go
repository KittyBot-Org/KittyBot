package backend

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/service/backend/frontend"
)

func (s *Server) routes() (http.Handler, error) {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("GET /api/shards", s.handleShards)
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/filters", s.handleFilterPresets)
	mux.HandleFunc("GET /api/commands", s.handleCommands)
	mux.HandleFunc("GET /invite", s.handleInvite)
	mux.HandleFunc("GET /support", s.handleSupport)

	mux.HandleFunc("GET /auth/login", s.handleLogin)
	mux.HandleFunc("GET /auth/callback", s.handleCallback)
	mux.HandleFunc("POST /auth/logout", s.handleLogout)
	s.registerDevRoutes(mux)

	mux.HandleFunc("GET /api/me", s.handleMe)
	mux.HandleFunc("GET /api/me/library", s.requireLogin(s.handleLibrary))
	mux.HandleFunc("GET /api/me/voice", s.requireLogin(s.handleVoiceGuilds))
	mux.HandleFunc("GET /api/search", s.requireLogin(s.handleSearch))
	mux.HandleFunc("GET /api/lyrics", s.requireLogin(s.handleLyrics))
	mux.HandleFunc("GET /api/me/filters", s.requireLogin(s.handleSavedFilters))
	mux.HandleFunc("POST /api/me/filters", s.requireLogin(s.handleSaveFilters))
	mux.HandleFunc("DELETE /api/me/filters/{preset}", s.requireLogin(s.handleDeleteFilters))
	mux.HandleFunc("POST /api/me/playlists", s.requireLogin(s.handleCreatePlaylist))
	mux.HandleFunc("POST /api/me/playlists/{playlist}/tracks", s.requireLogin(s.handleAddPlaylistTracks))
	mux.HandleFunc("GET /api/me/playlists/{playlist}/tracks", s.requireLogin(s.handlePlaylistTracks))
	mux.HandleFunc("PATCH /api/me/playlists/{playlist}", s.requireLogin(s.handleRenamePlaylist))
	mux.HandleFunc("DELETE /api/me/playlists/{playlist}", s.requireLogin(s.handleDeletePlaylist))
	mux.HandleFunc("DELETE /api/me/playlists/{playlist}/tracks/{track}", s.requireLogin(s.handleRemovePlaylistTrack))
	mux.HandleFunc("PATCH /api/me/playlists/{playlist}/tracks/{track}", s.requireLogin(s.handleMovePlaylistTrack))
	mux.HandleFunc("DELETE /api/me/liked/{track}", s.requireLogin(s.handleRemoveLikedTrack))
	mux.HandleFunc("PUT /api/me/playlists/{playlist}/link", s.requireLogin(s.handleSharePlaylistLink))
	mux.HandleFunc("DELETE /api/me/playlists/{playlist}/link", s.requireLogin(s.handleUnsharePlaylistLink))
	mux.HandleFunc("GET /api/shared/playlists/{code}", s.handleSharedPlaylist)
	mux.HandleFunc("GET /api/guilds", s.requireLogin(s.handleGuilds))
	mux.HandleFunc("GET /api/guilds/{guild}", s.requireGuild(accessMember, s.handleGuild))
	mux.HandleFunc("GET /api/guilds/{guild}/overview", s.requireGuild(accessMember, s.handleOverview))

	mux.HandleFunc("GET /api/guilds/{guild}/channels", s.requireGuild(accessModerator, s.handleChannels))
	mux.HandleFunc("GET /api/guilds/{guild}/roles", s.requireGuild(accessAdmin, s.handleRoles))
	mux.HandleFunc("GET /api/guilds/{guild}/settings", s.requireGuild(accessAdmin, s.handleGetSettings))
	mux.HandleFunc("PATCH /api/guilds/{guild}/settings", s.requireGuild(accessAdmin, s.handlePatchSettings))

	mux.HandleFunc("GET /api/guilds/{guild}/tags", s.requireGuild(accessAdmin, s.handleTags))
	mux.HandleFunc("POST /api/guilds/{guild}/tags", s.requireGuild(accessAdmin, s.handleCreateTag))
	mux.HandleFunc("PATCH /api/guilds/{guild}/tags/{tag}", s.requireGuild(accessAdmin, s.handleUpdateTag))
	mux.HandleFunc("DELETE /api/guilds/{guild}/tags/{tag}", s.requireGuild(accessAdmin, s.handleDeleteTag))
	mux.HandleFunc("POST /api/guilds/{guild}/tags/{tag}/publish", s.requireGuild(accessAdmin, s.handlePublishTag))
	mux.HandleFunc("DELETE /api/guilds/{guild}/tags/{tag}/publish", s.requireGuild(accessAdmin, s.handleUnpublishTag))

	mux.HandleFunc("GET /api/guilds/{guild}/reports", s.requireGuild(accessModerator, s.handleReports))
	mux.HandleFunc("POST /api/guilds/{guild}/reports/{report}/confirm", s.requireGuild(accessModerator, s.handleConfirmReport))
	mux.HandleFunc("DELETE /api/guilds/{guild}/reports/{report}", s.requireGuild(accessModerator, s.handleDeleteReport))
	mux.HandleFunc("POST /api/guilds/{guild}/reports/{report}/actions", s.requireGuild(accessModerator, s.handleReportAction))

	mux.HandleFunc("GET /api/guilds/{guild}/playlists", s.requireGuild(accessMember, s.handleGuildPlaylists))
	mux.HandleFunc("GET /api/guilds/{guild}/playlists/{playlist}", s.requireGuild(accessMember, s.handleGuildPlaylist))
	mux.HandleFunc("PUT /api/guilds/{guild}/playlists/{playlist}", s.requireGuild(accessMember, s.handleShareGuildPlaylist))
	mux.HandleFunc("DELETE /api/guilds/{guild}/playlists/{playlist}", s.requireGuild(accessMember, s.handleUnshareGuildPlaylist))

	mux.HandleFunc("GET /api/guilds/{guild}/player", s.requirePlayer(s.handlePlayer))
	mux.HandleFunc("GET /api/guilds/{guild}/player/events", s.requirePlayer(s.handlePlayerEvents))
	mux.HandleFunc("POST /api/guilds/{guild}/player/{action}", s.requirePlayer(s.handlePlayerCommand))

	mux.HandleFunc("GET /api/dev/guilds", s.requireLogin(s.handleDevGuilds))
	mux.HandleFunc("POST /api/dev/nodes/move", s.requireLogin(s.handleDevMoveNode))

	mux.HandleFunc("POST /webhooks/votes/{botlist}", s.handleVote)

	// Unknown API paths are errors, not the website.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "Not found")
	})

	spa, err := frontend.Handler()
	if err != nil {
		return nil, err
	}
	if dist, err := frontend.Dist(); err == nil {
		if _, err = fs.Stat(dist, "index.html"); err != nil {
			slog.Warn("the website isn't built into this binary, run npm run generate in service/backend/frontend first")
		}
	}
	mux.Handle("/", spa)

	return securityHeaders(s.sameOrigin(s.loadSession(gzipJSON(mux)))), nil
}

// handleDevMoveNode moves KittyBot's players off a Lavalink node, for the bot's developers. from and to are the addresses
// of nodes. Without to, the bot picks the one with the least to do.
func (s *Server) handleDevMoveNode(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	if !s.isDev(current.UserID) {
		writeError(w, http.StatusForbidden, "Only KittyBot's developers can do this")
		return
	}
	var request botwire.NodeMoveRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.From == "" {
		writeError(w, http.StatusBadRequest, "Tell me which node to move the players off")
		return
	}
	slog.InfoContext(r.Context(), "a dev moves all players off a lavalink node", slog.String("user_id", current.UserID.String()), slog.String("from", request.From), slog.String("to", request.To))
	response, err := botwire.RequestNodeMove(r.Context(), s.NATS, request)
	if err != nil {
		writeBotError(w, r, err)
		return
	}
	// With several bots, some may have moved theirs anyway.
	if response.Error != nil && response.Moved == 0 {
		writeError(w, playerStatus(response.Error.Code), response.Error.Message)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"players": response.Players, "moved": response.Moved})
}

type devGuild struct {
	ID          Snowflake `json:"id"`
	Name        string    `json:"name"`
	IconURL     *string   `json:"icon_url"`
	Members     int       `json:"members"`
	Playing     bool      `json:"playing"`
	QueueSize   int       `json:"queue_size"`
	HistorySize int       `json:"history_size"`
}

// handleDevGuilds lists the guilds with a player, for the bot's developers.
func (s *Server) handleDevGuilds(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	if !s.isDev(current.UserID) {
		writeError(w, http.StatusForbidden, "Only KittyBot's developers can see this")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	stats, err := botwire.RequestStats(ctx, s.NATS, botwire.StatsRequest{Details: true})
	if err != nil {
		writeBotError(w, r, err)
		return
	}
	guilds := make([]devGuild, 0, len(stats.Guilds))
	for _, player := range stats.Guilds {
		entry := devGuild{ID: Snowflake(player.GuildID), Name: player.GuildID.String(), Playing: player.Playing, QueueSize: player.QueueSize, HistorySize: player.HistorySize}
		if guild, ok := s.Cache.Guild(player.GuildID); ok {
			entry.Name = guild.Name
			entry.IconURL = guild.IconURL()
			entry.Members = guild.MemberCount
		}
		guilds = append(guilds, entry)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"guilds":       guilds,
		"total_guilds": s.Cache.GuildsLen(),
		"players":      stats.Players,
		"nodes":        stats.Nodes,
		"version":      stats.Version,
		"commit":       stats.Commit,
		"started":      stats.Started,
	})
}
