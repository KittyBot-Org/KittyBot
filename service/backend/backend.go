// Package backend serves the website and its API. It runs apart from the bot: it reads and writes the database
// itself, reads the gateway's cache, and asks the bot over NATS for anything about the music players.
package backend

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/nats-io/nats.go"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/cacheclient"
	"github.com/kittybot-org/kittybot/internal/db"
	"github.com/kittybot-org/kittybot/internal/logwebhook"
	"github.com/kittybot-org/kittybot/internal/moderation"
	"github.com/kittybot-org/kittybot/internal/otel"
	"github.com/kittybot-org/kittybot/internal/ttlcache"
)

type Server struct {
	Config  Config
	Version string
	Commit  string

	ApplicationID snowflake.ID
	Rest          rest.Rest
	Cache         *cacheclient.Client
	NATS          *nats.Conn
	Database      *db.DB
	Moderation    *moderation.Moderation
	// Log posts the votes to the team's log webhook.
	Log *logwebhook.Logger

	// secureCookies marks the cookies Secure when the website runs on https.
	secureCookies bool
	server        *http.Server
	ctx           context.Context
	cancel        context.CancelFunc

	// users caches the Discord users the website shows, like reported members and song requesters.
	users *ttlcache.Cache[snowflake.ID, discord.User]
	// logins caches what Discord says about a login: the user and their guilds.
	logins *ttlcache.Cache[string, login]
	// stats caches the numbers the home page shows, which take a walk over every guild.
	stats *ttlcache.Cache[string, stats]
	// status caches how everything is doing for the status page, shortly, since it is about right now.
	status  *ttlcache.Cache[string, serviceStatus]
	started time.Time
	// shardCount caches how many shards there are, and lastShardCount is the last known number.
	shardCount     *ttlcache.Cache[string, int]
	lastShardCount atomic.Int64
	// application caches the bot's application, which says whether it has the Server Members intent.
	application *ttlcache.Cache[string, discord.Application]
	// emojis caches the IDs of the bot's application emojis by name, which link previews show.
	emojis *ttlcache.Cache[string, icons]
	// commandIDs caches the IDs of the bot's slash commands by name, which link previews mention.
	commandIDs *ttlcache.Cache[string, commandIDs]
	// countedVotes keeps a retried vote webhook from counting twice.
	countedVotes countedVotes
}

func New(cfg Config, version string, commit string) (*Server, error) {
	if cfg.Backend.PublicURL == "" {
		return nil, errors.New("backend.public_url is required")
	}
	publicURL, err := url.Parse(cfg.Backend.PublicURL)
	if err != nil {
		return nil, fmt.Errorf("invalid backend.public_url: %w", err)
	}
	cfg.Backend.PublicURL = strings.TrimSuffix(cfg.Backend.PublicURL, "/")
	if cfg.Backend.CacheURL == "" {
		return nil, errors.New("backend.cache_url is required")
	}
	if cfg.Discord.Token == "" {
		return nil, errors.New("discord.token is required")
	}
	if cfg.Discord.Secret == "" {
		slog.Warn("discord.secret is not set, logging in with Discord won't work")
	}

	var restOpts []rest.ClientConfigOpt
	if cfg.Discord.RestURL != "" {
		restOpts = append(restOpts,
			rest.WithURL(cfg.Discord.RestURL),
			rest.WithRateLimiter(rest.NewNoopRateLimiter()),
		)
	}
	restOpts = append(restOpts, rest.WithHTTPClient(&http.Client{
		Timeout:   20 * time.Second,
		Transport: otel.Transport(nil),
	}))
	restClient := rest.New(rest.NewClient(cfg.Discord.Token, restOpts...))

	application, err := restClient.GetBotApplicationInfo()
	if err != nil {
		return nil, fmt.Errorf("failed to get application: %w", err)
	}

	nc, err := nats.Connect(cfg.Backend.NATSURL, nats.Name("kittybot-backend"))
	if err != nil {
		return nil, fmt.Errorf("failed to connect to nats: %w", err)
	}

	database, err := db.New(cfg.Database)
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("failed to create database: %w", err)
	}

	logger, err := logwebhook.New(cfg.LogWebhook)
	if err != nil {
		nc.Close()
		_ = database.Close()
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		Config:        cfg,
		Version:       version,
		Commit:        commit,
		ApplicationID: application.ID,
		Rest:          restClient,
		Cache:         cacheclient.New(cfg.Backend.CacheURL),
		NATS:          nc,
		Database:      database,
		Log:           logger,
		Moderation: &moderation.Moderation{
			Rest:       restClient,
			DB:         database,
			WebsiteURL: cfg.Backend.PublicURL,
		},
		secureCookies: publicURL.Scheme == "https",
		ctx:           ctx,
		cancel:        cancel,
		users:         ttlcache.NewStale[snowflake.ID, discord.User](10*time.Minute, 24*time.Hour),
		shardCount:    ttlcache.New[string, int](shardCountAge),
		logins:        ttlcache.NewStale[string, login](time.Minute, staleLoginAge),
		stats:         ttlcache.New[string, stats](time.Minute),
		status:        ttlcache.New[string, serviceStatus](5 * time.Second),
		started:       time.Now(),
		emojis:        ttlcache.New[string, icons](10 * time.Minute),
		commandIDs:    ttlcache.New[string, commandIDs](10 * time.Minute),
		application:   ttlcache.New[string, discord.Application](10 * time.Minute),
	}
	s.Moderation.Emoji = func(ctx context.Context, name string) (discord.ComponentEmoji, bool) {
		emoji := s.loadIcons(ctx).emoji(name)
		if emoji == nil {
			return discord.ComponentEmoji{}, false
		}
		return *emoji, true
	}
	return s, nil
}

func (s *Server) Start() error {
	handler, err := s.routes()
	if err != nil {
		return err
	}
	s.server = &http.Server{
		Addr:              s.Config.Backend.Address(),
		Handler:           otel.Handler(handler, "backend"),
		ReadHeaderTimeout: 10 * time.Second,
		// No write timeout: the player streams its events for as long as the page is open.
		IdleTimeout: 2 * time.Minute,
	}
	if _, err = s.NATS.Subscribe(botwire.SubjectMemberChanged, s.onMemberChanged); err != nil {
		return fmt.Errorf("failed to listen for member changes: %w", err)
	}
	go s.cleanupSessions()
	go func() {
		slog.Info("backend listening", slog.String("addr", s.server.Addr), slog.String("public_url", s.Config.Backend.PublicURL))
		if err := s.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("backend stopped", tint.Err(err))
		}
	}()
	return nil
}

// cleanupSessions deletes the logins that ran out, every hour.
func (s *Server) cleanupSessions() {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := s.Database.DeleteExpiredSessions(s.ctx); err != nil && s.ctx.Err() == nil {
			slog.Error("failed to delete expired sessions", tint.Err(err))
		}
		select {
		case <-ticker.C:
		case <-s.ctx.Done():
			return
		}
	}
}

func (s *Server) Close() {
	s.cancel()
	if s.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.server.Shutdown(ctx)
	}
	_ = s.NATS.Drain()
	_ = s.Database.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.Log.Close(ctx)
}

// isDev reports whether the user is one of the bot's developers, who may see and manage every guild.
func (s *Server) isDev(userID snowflake.ID) bool {
	for _, id := range s.Config.Backend.DevIDs {
		if id == userID {
			return true
		}
	}
	return false
}

// user returns a Discord user, cached for a while.
func (s *Server) user(ctx context.Context, userID snowflake.ID) (discord.User, error) {
	// Names and avatars rarely change, so an old one is better than waiting for Discord.
	return s.users.GetStale(userID, func() (discord.User, error) {
		// Others wait for this too, so it doesn't end with the request.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), discordTimeout)
		defer cancel()
		user, err := s.Rest.GetUser(userID, rest.WithCtx(ctx))
		if err != nil {
			return discord.User{}, err
		}
		return *user, nil
	})
}
