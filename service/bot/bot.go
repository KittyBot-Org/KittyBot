package bot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/disgoorg/disgo"
	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/cacheclient"
	"github.com/kittybot-org/kittybot/internal/db"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/internal/moderation"
	"github.com/kittybot-org/kittybot/internal/otel"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

func New(cfg Config, version string, commit string) (*Bot, error) {
	ctx, cancel := context.WithCancel(context.Background())
	b := &Bot{
		Config:        cfg,
		Version:       version,
		recoveryDelay: voiceRecoveryDelay,
		Commit:        commit,
		ctx:           ctx,
		cancel:        cancel,
		watched:       map[snowflake.ID]time.Time{},
		pending:       map[snowflake.ID]bool{},
	}

	if cfg.Bot.CacheURL == "" {
		cancel()
		return nil, fmt.Errorf("cache url is required")
	}
	remote, err := newRemoteGateway(cfg.Bot.NATSURL)
	if err != nil {
		cancel()
		return nil, err
	}

	var restClientConfigOpts []rest.ClientConfigOpt
	if cfg.Bot.RestURL != "" {
		restClientConfigOpts = append(restClientConfigOpts,
			rest.WithURL(cfg.Bot.RestURL),
			rest.WithRateLimiter(rest.NewNoopRateLimiter()),
		)
	}
	restClientConfigOpts = append(restClientConfigOpts, rest.WithHTTPClient(&http.Client{
		Transport: otel.Transport(nil),
	}))

	d, err := disgo.New(cfg.Bot.Token,
		bot.WithGateway(remote),
		bot.WithCaches(cacheclient.New(cfg.Bot.CacheURL)),
		bot.WithRestClientConfigOpts(restClientConfigOpts...),
		bot.WithEventListenerFunc(b.OnDiscordEvent),
	)
	if err != nil {
		cancel()
		remote.Close(context.Background())
		return nil, fmt.Errorf("failed to create discord client: %w", err)
	}
	remote.bind(d)

	lavalink := disgolink.New(d.ApplicationID,
		disgolink.WithPlugins(lavaqueue.New()),
		disgolink.WithListenerFunc(b.OnLavalinkEvent),
	)

	database, err := db.New(cfg.Database)
	if err != nil {
		cancel()
		remote.Close(context.Background())
		return nil, fmt.Errorf("failed to create database: %w", err)
	}

	b.Discord = d
	b.remote = remote
	b.Database = database
	b.Lavalink = lavalink
	b.Moderation = &moderation.Moderation{
		Rest:       d.Rest,
		DB:         database,
		WebsiteURL: cfg.Links.WebsiteURL,
	}
	return b, nil
}

type Bot struct {
	Config   Config
	Version  string
	Commit   string
	Started  time.Time
	Discord  *bot.Client
	remote   *remoteGateway
	Lavalink *disgolink.Client
	Database *db.DB
	// Moderation files and handles reports.
	Moderation *moderation.Moderation
	ctx        context.Context
	cancel     context.CancelFunc

	// watchMu guards watched and pending, which track the players someone watches on the website.
	watchMu sync.Mutex
	// watched is when the backend last said someone watches a guild's player.
	watched map[snowflake.ID]time.Time
	// pending marks the guilds whose player event is about to be published.
	pending map[snowflake.ID]bool

	// proposals are what non-DJs want to do to the music while DJ mode applies, waiting for a DJ.
	proposals proposalStore
	// proposalSweep starts the sweep of expired proposals with the first proposal.
	proposalSweep sync.Once

	// recovering are the guilds where the bot rejoins voice right now, see recoverVoice.
	recovering    sync.Map
	recoveryDelay time.Duration
	playheads     playheads
	// alone pauses the music while the bot is alone in a voice channel and leaves after a while.
	alone aloneWatcher

	// commands are the application commands the bot registers, which the website counts.
	commands []discord.ApplicationCommandCreate
}

func (b *Bot) Start(commands []discord.ApplicationCommandCreate) error {
	b.commands = commands
	if b.Config.Bot.SyncCommands {
		if err := handler.SyncCommands(b.Discord, commands, b.Config.Bot.GuildIDs); err != nil {
			slog.Error("failed to sync commands", tint.Err(err))
		}
	}

	// The messages and buttons use the application emojis, so the bot can't run without them.
	if err := ui.SyncEmojis(b.Discord.Rest, b.Discord.ApplicationID); err != nil {
		return fmt.Errorf("failed to sync application emojis: %w", err)
	}

	b.Started = time.Now()
	b.ConnectLavalinkNodes()
	if err := b.startPlayerRemote(); err != nil {
		return fmt.Errorf("failed to listen for player requests: %w", err)
	}

	return b.Discord.OpenGateway(context.Background())
}

func (b *Bot) ConnectLavalinkNodes() {
	nodes, err := b.Database.ListLavalinkNodes(context.Background())
	if err != nil {
		slog.Error("failed to get lavalink node session ids", tint.Err(err))
	}

	var wg sync.WaitGroup
	for i := range b.Config.Nodes {
		wg.Add(1)
		cfg := b.Config.Nodes[i]
		go func() {
			defer wg.Done()

			nodeIndex := slices.IndexFunc(nodes, func(node dbsqlc.ListLavalinkNodesRow) bool {
				return node.Name == cfg.Name
			})

			var sessionID string
			if nodeIndex > -1 {
				sessionID = nodes[nodeIndex].SessionID
			}

			ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
			defer cancel()
			if _, err := b.Lavalink.AddNode(ctx, cfg.ToLavalink(sessionID)); err != nil {
				slog.Error("failed to add lavalink node, retrying in the background", slog.String("name", cfg.Name), tint.Err(err))
				// Don't hold up the start; disgolink keeps retrying with backoff until the bot closes.
				go b.addLavalinkNode(cfg.ToLavalink(sessionID))
				return
			}
			slog.Info("connected to lavalink node", slog.String("name", cfg.Name))
		}()
	}
	wg.Wait()
}

// addLavalinkNode adds a node that couldn't connect on start, retrying until it connects or the bot closes.
func (b *Bot) addLavalinkNode(config disgolink.NodeConfig) {
	if _, err := b.Lavalink.AddNode(b.ctx, config); err != nil {
		if b.ctx.Err() == nil {
			slog.Error("failed to add lavalink node", slog.String("name", config.Name), tint.Err(err))
		}
		return
	}
	slog.Info("connected to lavalink node", slog.String("name", config.Name))
}

func (b *Bot) Close() {
	if b.cancel != nil {
		b.cancel()
	}
	if b.Lavalink != nil {
		for node := range b.Lavalink.Nodes() {
			if err := b.Database.UpsertLavalinkNode(context.Background(), dbsqlc.UpsertLavalinkNodeParams{
				Name:      node.Config.Name,
				SessionID: pgtype.Text{String: node.SessionID(), Valid: true},
			}); err != nil {
				slog.Error("failed to set lavalink node session ids", tint.Err(err))
			}
		}
		b.Lavalink.Close()
	}

	b.Discord.Close(context.Background())
	_ = b.Database.Close()
}
