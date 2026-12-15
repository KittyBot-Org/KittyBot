//go:build dev

package backend

import (
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"
)

// devBuild is true in builds with -tags dev, which have the dev login.
const devBuild = true

// Dev-only login bypass, compiled only with `-tags dev`.
//
//	GET /auth/dev-login?user=<id>&rd=/guilds
//
// Logs in as one of the backend's dev_ids without Discord's OAuth2, the first one without user.
// Devs see every guild the bot is in. Only answers requests from a loopback address.
func (s *Server) registerDevRoutes(mux *http.ServeMux) {
	slog.Warn("dev login enabled: GET /auth/dev-login logs in as a dev without Discord (loopback only)")
	mux.HandleFunc("GET /auth/dev-login", s.handleDevLogin)
}

func (s *Server) handleDevLogin(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackRequest(r) {
		http.Error(w, "dev login is only available from localhost", http.StatusForbidden)
		return
	}
	if len(s.Config.Backend.DevIDs) == 0 {
		http.Error(w, "set backend.dev_ids to use the dev login", http.StatusBadRequest)
		return
	}
	userID := s.Config.Backend.DevIDs[0]
	if raw := r.URL.Query().Get("user"); raw != "" {
		id, err := snowflake.Parse(raw)
		if err != nil || !s.isDev(id) {
			http.Error(w, "user must be one of backend.dev_ids", http.StatusBadRequest)
			return
		}
		userID = id
	}
	if err := s.createSession(w, r, userID, "", "", sessionDuration); err != nil {
		slog.ErrorContext(r.Context(), "dev login: failed to create session", tint.Err(err))
		http.Error(w, "failed to create dev session", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, safeRedirect(r.URL.Query().Get("rd")), http.StatusFound)
}

// isLoopbackRequest is true when the TCP peer is loopback and no proxy header
// claims a non-loopback client (the Nuxt dev proxy runs on localhost).
func isLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return false
	}
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		for _, part := range strings.Split(fwd, ",") {
			if ip := net.ParseIP(strings.TrimSpace(part)); ip == nil || !ip.IsLoopback() {
				return false
			}
		}
	}
	return true
}
