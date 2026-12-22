package backend

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nats-io/nats.go"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

const (
	sessionCookie = "kittybot_session"
	stateCookie   = "kittybot_oauth_state"
	// sessionDuration is how long a login lasts.
	sessionDuration = 30 * 24 * time.Hour
	// refreshBefore is how long before the Discord token runs out it is refreshed.
	refreshBefore = 5 * time.Minute
)

// session is a logged in user. AccessToken is empty for dev logins, which never talked to Discord's OAuth2.
type session struct {
	ID          string
	UserID      snowflake.ID
	AccessToken string
}

type sessionKey struct{}

func sessionFrom(ctx context.Context) *session {
	s, _ := ctx.Value(sessionKey{}).(*session)
	return s
}

func randomToken(bytes int) string {
	buf := make([]byte, bytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func (s *Server) redirectURI() string {
	return s.Config.Backend.PublicURL + "/auth/callback"
}

func (s *Server) setCookie(w http.ResponseWriter, name string, value string, path string, maxAge time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearCookie(w http.ResponseWriter, name string, path string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: path, MaxAge: -1, HttpOnly: true, Secure: s.secureCookies, SameSite: http.SameSiteLaxMode})
}

// safeRedirect keeps redirects after a login on this site: only paths, no other hosts.
func safeRedirect(target string) string {
	if !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.HasPrefix(target, "/\\") {
		return "/guilds"
	}
	return target
}

// handleLogin sends the user to Discord to log in. rd is where to go back to afterwards.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	state := randomToken(16)
	// The state cookie ties Discord's answer to this browser, and remembers where to go back to.
	s.setCookie(w, stateCookie, state+"|"+url.QueryEscape(safeRedirect(r.URL.Query().Get("rd"))), "/auth", 10*time.Minute)
	http.Redirect(w, r, discord.AuthorizeURL(discord.QueryValues{
		"client_id":     s.ApplicationID.String(),
		"redirect_uri":  s.redirectURI(),
		"response_type": "code",
		"scope":         string(discord.OAuth2ScopeIdentify) + " " + string(discord.OAuth2ScopeGuilds),
		"state":         state,
		"prompt":        "none",
	}), http.StatusFound)
}

// handleCallback is where Discord sends the user back to after logging in.
func (s *Server) handleCallback(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(stateCookie)
	s.clearCookie(w, stateCookie, "/auth")
	query := r.URL.Query()
	if query.Get("error") != "" {
		// The user said no on Discord's page.
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	if err != nil {
		http.Redirect(w, r, "/?login_error=expired", http.StatusFound)
		return
	}
	state, redirect, _ := strings.Cut(cookie.Value, "|")
	if state == "" || state != query.Get("state") {
		http.Redirect(w, r, "/?login_error=state", http.StatusFound)
		return
	}
	if redirect, err = url.QueryUnescape(redirect); err != nil {
		redirect = "/guilds"
	}

	token, err := s.Rest.GetAccessToken(s.ApplicationID, s.Config.Discord.Secret, query.Get("code"), s.redirectURI(), rest.WithCtx(r.Context()))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to exchange login code", tint.Err(err))
		http.Redirect(w, r, "/?login_error=discord", http.StatusFound)
		return
	}
	user, err := s.Rest.GetCurrentUser(token.AccessToken, rest.WithCtx(r.Context()))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to get the logged in user", tint.Err(err))
		http.Redirect(w, r, "/?login_error=discord", http.StatusFound)
		return
	}

	if err = s.createSession(w, r, user.ID, token.AccessToken, token.RefreshToken, token.ExpiresIn); err != nil {
		slog.ErrorContext(r.Context(), "failed to create session", tint.Err(err))
		http.Redirect(w, r, "/?login_error=session", http.StatusFound)
		return
	}
	slog.InfoContext(r.Context(), "user logged in", slog.String("user_id", user.ID.String()))
	http.Redirect(w, r, safeRedirect(redirect), http.StatusFound)
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request, userID snowflake.ID, accessToken string, refreshToken string, expiresIn time.Duration) error {
	id := randomToken(32)
	if err := s.Database.CreateSession(r.Context(), dbsqlc.CreateSessionParams{
		ID:              id,
		UserID:          int64(userID),
		AccessToken:     accessToken,
		RefreshToken:    refreshToken,
		TokenExpiration: pgtype.Timestamp{Time: time.Now().Add(expiresIn).UTC(), Valid: true},
		ExpiresAt:       pgtype.Timestamp{Time: time.Now().Add(sessionDuration).UTC(), Valid: true},
	}); err != nil {
		return err
	}
	s.setCookie(w, sessionCookie, id, "/", sessionDuration)
	return nil
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if current := sessionFrom(r.Context()); current != nil {
		if err := s.Database.DeleteSession(r.Context(), current.ID); err != nil {
			slog.ErrorContext(r.Context(), "failed to delete session", tint.Err(err))
		}
		s.logins.Forget(current.ID)
	}
	s.clearCookie(w, sessionCookie, "/")
	w.WriteHeader(http.StatusNoContent)
}

// loadSession puts the logged in user into the request context, refreshing their Discord token when it's about to run out.
func (s *Server) loadSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || cookie.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		row, err := s.Database.GetSession(r.Context(), cookie.Value)
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				slog.ErrorContext(r.Context(), "failed to load session", tint.Err(err))
				writeError(w, http.StatusInternalServerError, "Failed to load your login")
				return
			}
			s.clearCookie(w, sessionCookie, "/")
			next.ServeHTTP(w, r)
			return
		}

		current := &session{ID: row.ID, UserID: snowflake.ID(row.UserID), AccessToken: row.AccessToken}
		if row.RefreshToken != "" && time.Until(row.TokenExpiration.Time) < refreshBefore {
			if !s.refreshSession(r.Context(), current, row.RefreshToken) {
				s.clearCookie(w, sessionCookie, "/")
				next.ServeHTTP(w, r)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, current)))
	})
}

// refreshSession gets a new Discord token for the session. It returns false when the login is gone, like when the
// user removed the app's access, and deletes the session then.
func (s *Server) refreshSession(ctx context.Context, current *session, refreshToken string) bool {
	token, err := s.Rest.RefreshAccessToken(s.ApplicationID, s.Config.Discord.Secret, refreshToken, rest.WithCtx(ctx))
	if err != nil {
		var restErr *rest.Error
		if errors.As(err, &restErr) && restErr.Response != nil && restErr.Response.StatusCode < 500 {
			_ = s.Database.DeleteSession(ctx, current.ID)
			return false
		}
		// Discord is having trouble; carry on with the old token for now.
		slog.ErrorContext(ctx, "failed to refresh login", tint.Err(err))
		return true
	}
	if err = s.Database.UpdateSessionTokens(ctx, dbsqlc.UpdateSessionTokensParams{
		ID:              current.ID,
		AccessToken:     token.AccessToken,
		RefreshToken:    token.RefreshToken,
		TokenExpiration: pgtype.Timestamp{Time: time.Now().Add(token.ExpiresIn).UTC(), Valid: true},
	}); err != nil {
		slog.ErrorContext(ctx, "failed to store refreshed login", tint.Err(err))
	}
	current.AccessToken = token.AccessToken
	return true
}

// login is what Discord says about a logged in user.
type login struct {
	User   discord.User
	Guilds []discord.OAuth2Guild
}

// onMemberChanged forgets the logins of those whose roles or permissions changed.
func (s *Server) onMemberChanged(msg *nats.Msg) {
	var changed botwire.MemberChanged
	if err := json.Unmarshal(msg.Data, &changed); err != nil {
		slog.Error("failed to read a member change", tint.Err(err))
		return
	}
	s.logins.ForgetFunc(func(_ string, info login) bool {
		if changed.UserID != 0 {
			return info.User.ID == changed.UserID
		}
		return slices.ContainsFunc(info.Guilds, func(guild discord.OAuth2Guild) bool { return guild.ID == changed.GuildID })
	})
}

// errLoginExpired means Discord no longer accepts the session's token.
var errLoginExpired = errors.New("login expired")

const (
	// staleLoginAge is how old a login may be for the music player, on top of the minute it is kept. Its buttons would feel slow
	// if every click after a break waited for Discord, and the bot checks itself who may do what.
	staleLoginAge = 10 * time.Minute
	// discordTimeout is how long a lookup several requests wait for may take.
	discordTimeout = 10 * time.Second
)

// login returns the session's user and guilds, cached for a minute: Discord rate limits these hard. With stale, an older
// answer is fine and gets renewed for the next request.
func (s *Server) login(ctx context.Context, current *session, stale bool) (login, error) {
	get := s.logins.Get
	if stale {
		get = s.logins.GetStale
	}
	return get(current.ID, func() (login, error) {
		// Others wait for this too, so it doesn't end with the request.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), discordTimeout)
		defer cancel()
		if current.AccessToken == "" {
			// Only the dev login makes sessions without a token; other builds don't trust them.
			if !devBuild {
				return login{}, errLoginExpired
			}
			return s.devLogin(ctx, current)
		}
		user, err := s.Rest.GetCurrentUser(current.AccessToken, rest.WithCtx(ctx))
		if err != nil {
			return login{}, s.loginError(ctx, current, err)
		}
		guilds, err := s.Rest.GetCurrentUserGuilds(current.AccessToken, 0, 0, 200, 0, false, rest.WithCtx(ctx))
		if err != nil {
			return login{}, s.loginError(ctx, current, err)
		}
		return login{User: user.User, Guilds: guilds}, nil
	})
}

func (s *Server) loginError(ctx context.Context, current *session, err error) error {
	var restErr *rest.Error
	if errors.As(err, &restErr) && restErr.Response != nil && restErr.Response.StatusCode == http.StatusUnauthorized {
		_ = s.Database.DeleteSession(ctx, current.ID)
		return errLoginExpired
	}
	return err
}

// devLogin is the login of a session made without Discord, which only devs get: they see every guild the bot is in.
func (s *Server) devLogin(ctx context.Context, current *session) (login, error) {
	user, err := s.user(ctx, current.UserID)
	if err != nil {
		return login{}, err
	}
	var guilds []discord.OAuth2Guild
	for guild := range s.Cache.Guilds() {
		guilds = append(guilds, discord.OAuth2Guild{ID: guild.ID, Name: guild.Name, Icon: guild.Icon, Permissions: discord.PermissionsAll})
	}
	return login{User: user, Guilds: guilds}, nil
}

// requireLogin answers 401 unless someone is logged in, and hands their session and login to h.
func (s *Server) requireLogin(h func(w http.ResponseWriter, r *http.Request, current *session, info login)) http.HandlerFunc {
	return s.requireLoginAge(false, h)
}

// requireLoginAge is requireLogin, where stale accepts an older login, see login.
func (s *Server) requireLoginAge(stale bool, h func(w http.ResponseWriter, r *http.Request, current *session, info login)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		current := sessionFrom(r.Context())
		if current == nil {
			writeError(w, http.StatusUnauthorized, "Please log in")
			return
		}
		info, err := s.login(r.Context(), current, stale)
		if errors.Is(err, errLoginExpired) {
			s.clearCookie(w, sessionCookie, "/")
			writeError(w, http.StatusUnauthorized, "Please log in again")
			return
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "failed to load login from discord", tint.Err(err))
			writeError(w, http.StatusInternalServerError, "Discord didn't answer, please try again")
			return
		}
		h(w, r, current, info)
	}
}
