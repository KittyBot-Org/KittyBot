package bot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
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
	"github.com/disgoorg/sponsorblock-plugin"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/cacheclient"
	"github.com/kittybot-org/kittybot/internal/db"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/internal/gatewaywire"
	"github.com/kittybot-org/kittybot/internal/moderation"
	"github.com/kittybot-org/kittybot/internal/otel"
	"github.com/kittybot-org/kittybot/internal/shards"
	"github.com/kittybot-org/kittybot/internal/ttlcache"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

func New(cfg Config, version string, commit string) (*Bot, error) {
	ctx, cancel := context.WithCancel(context.Background())
	b := &Bot{
		Config:          cfg,
		Version:         version,
		recoveryDelay:   voiceRecoveryDelay,
		Commit:          commit,
		ctx:             ctx,
		cancel:          cancel,
		watched:         map[snowflake.ID]time.Time{},
		pending:         map[snowflake.ID]bool{},
		aloneLeaveAfter: aloneLeaveAfter,
		remoteMembers:   ttlcache.NewStale[remoteMemberKey, remoteMember](remoteMemberAge, remoteMemberStale),
		lyrics:          ttlcache.New[string, *botwire.Lyrics](lyricsAge),
		failover:        failover{grace: nodeGrace, hold: playerHoldTime},
	}

	if err := cfg.Bot.Shards.Validate(cfg.Bot.ShardCount); err != nil {
		cancel()
		return nil, err
	}
	if cfg.Bot.CacheURL == "" {
		cancel()
		return nil, fmt.Errorf("cache url is required")
	}
	remote, err := newRemoteGateway(cfg.Bot.NATSURL, cfg.Bot.Shards, cfg.Bot.ShardCount)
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
		disgolink.WithPlugins(lavaqueue.New(), sponsorblock.New(), nodeWatcher{b}),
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
		Emoji: func(_ context.Context, name string) (discord.ComponentEmoji, bool) {
			emoji := ui.Emoji(name)
			return emoji, emoji.ID != 0
		},
	}
	return b, nil
}

// WebPlayerURL is the link to the guild's player on the website, empty when there is no website.
func (b *Bot) WebPlayerURL(guildID snowflake.ID) string {
	website := strings.TrimRight(b.Config.Links.WebsiteURL, "/")
	if website == "" {
		return ""
	}
	return website + "/player/" + guildID.String()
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
	// channels are the voice channels the players play in, by guild.
	channels sync.Map
	// leaving are the guilds where the bot leaves its voice channel only to join it again.
	leaving sync.Map
	// saveSession replaces the database for the Lavalink sessions in tests.
	saveSession func(node string, sessionID string) error
	// queues are copies of the queues, and failover moves players between the Lavalink nodes.
	queues   queueCopies
	failover failover
	// alone pauses the music while the bot is alone in a voice channel and leaves after a while.
	alone           aloneWatcher
	aloneLeaveAfter time.Duration
	// voiceStatuses are what the bot shows as the status of its voice channels.
	voiceStatuses voiceStatuses
	// remoteMembers are the website's users the bot asked Discord about.
	remoteMembers *ttlcache.Cache[remoteMemberKey, remoteMember]
	// showsStatus replaces the database for the voice status setting in tests.
	showsStatus func() bool
	// timeoutOff are the guilds whose player goes on when everyone leaves, see TimeoutOff.
	timeoutOff sync.Map
	// lyrics are the songs' lyrics by encoded track, which the player and website ask for again and again.
	lyrics *ttlcache.Cache[string, *botwire.Lyrics]
	// liveLyrics are the lyrics replies following the song, by guild and user, see FollowLyrics.
	liveLyrics sync.Map
	// autoplay are the guilds whose player has autoplay on or off unlike the guild's default, see Autoplay.
	autoplay sync.Map
	// autoplayRan is when autoplay last queued songs in each guild.
	autoplayRan sync.Map
	// chapters are the chapters of each guild's playing song, see Chapters.
	chapters sync.Map
	// segments are the parts SponsorBlock skips of each guild's playing song, see Segments.
	segments sync.Map

	// commands are the application commands the bot registers, which the website counts.
	commands []discord.ApplicationCommandCreate
}

func (b *Bot) Start(commands []discord.ApplicationCommandCreate) error {
	b.commands = commands
	if err := b.checkShardCount(); err != nil {
		return err
	}
	// The bots share the commands, so the one with the first shard registers them.
	if b.Config.Bot.SyncCommands && b.Config.Bot.Shards.Has(0) {
		if err := handler.SyncCommands(b.Discord, commands, b.Config.Bot.GuildIDs); err != nil {
			slog.Error("failed to sync commands", tint.Err(err))
		}
		// Commands registered only in some guilds are a test, which the bot lists shouldn't show.
		if len(b.Config.Bot.GuildIDs) == 0 {
			b.uploadCommandsToBotLists(commands)
		}
	}
	b.loadCommandIDs()

	// The messages and buttons use the application emojis, so the bot can't run without them. Every bot looks them up,
	// and the first one creates those that are missing.
	if err := b.Database.WhileLocked(b.ctx, func() error { return ui.SyncEmojis(b.Discord.Rest, b.Discord.ApplicationID) }); err != nil {
		return fmt.Errorf("failed to sync application emojis: %w", err)
	}

	b.Started = time.Now()
	b.loadTimeouts(b.ctx)
	b.loadAutoplay(b.ctx)
	b.ConnectLavalinkNodes()
	if err := b.startPlayerRemote(); err != nil {
		return fmt.Errorf("failed to listen for player requests: %w", err)
	}

	if err := b.Discord.OpenGateway(context.Background()); err != nil {
		return err
	}
	go b.checkAloneEverywhere()
	// The bot with the first shard counts the guilds of all for the bot lists.
	if b.Config.Bot.Shards.Has(0) {
		go b.postStatsToBotLists()
	}
	return nil
}

// loadCommandIDs looks up the IDs Discord gave the commands, so messages can mention them. Without them, the mentions
// are plain text.
func (b *Bot) loadCommandIDs() {
	var commands []discord.ApplicationCommand
	if len(b.Config.Bot.GuildIDs) == 0 {
		global, err := b.Discord.Rest.GetGlobalCommands(b.Discord.ApplicationID, false)
		if err != nil {
			slog.Error("failed to get the commands for mentions", tint.Err(err))
			return
		}
		commands = global
	}
	for _, guildID := range b.Config.Bot.GuildIDs {
		guild, err := b.Discord.Rest.GetGuildCommands(b.Discord.ApplicationID, guildID, false)
		if err != nil {
			slog.Error("failed to get the guild's commands for mentions", tint.Err(err), slog.String("guild_id", guildID.String()))
			continue
		}
		commands = append(commands, guild...)
	}
	ui.SetCommandIDs(commands)
}

// name tells this bot from others that handle other shards.
func (b *Bot) name() string {
	if b.Config.Bot.Shards.All() {
		return "all"
	}
	return fmt.Sprintf("%s of %d", b.Config.Bot.Shards, b.Config.Bot.ShardCount)
}

// handles is whether the guild is on one of this bot's shards.
func (b *Bot) handles(guildID snowflake.ID) bool {
	set := b.Config.Bot.Shards
	return set.All() || set.Has(shards.Of(guildID, b.Config.Bot.ShardCount))
}

// checkShardCount compares the shard count with the gateway's. With different ones, some guilds would have no bot and
// others several. A gateway that isn't there yet is checked with its events.
func (b *Bot) checkShardCount() error {
	configured := b.Config.Bot.ShardCount
	slog.Info("handling shards", slog.String("shards", b.Config.Bot.Shards.String()), slog.Int("shard_count", configured))
	if configured == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(b.ctx, 3*time.Second)
	defer cancel()
	info, err := gatewaywire.RequestInfo(ctx, b.remote.conn())
	if err != nil || info.ShardCount == 0 {
		return nil
	}
	if info.ShardCount != configured {
		return fmt.Errorf("the gateway runs %d shards, but the bot's shard_count is %d", info.ShardCount, configured)
	}
	return nil
}

func (b *Bot) ConnectLavalinkNodes() {
	if len(b.Config.LavalinkNodes) == 0 {
		slog.Warn("no lavalink_nodes in the config, so there is no music")
		return
	}
	nodes, err := b.Database.ListLavalinkNodes(context.Background(), b.name())
	if err != nil {
		slog.Error("failed to get lavalink node session ids", tint.Err(err))
	}

	var wg sync.WaitGroup
	for i := range b.Config.LavalinkNodes {
		wg.Add(1)
		cfg := b.Config.LavalinkNodes[i]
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
			if err := b.saveLavalinkSession(context.Background(), node.Config.Name, node.SessionID()); err != nil {
				slog.Error("failed to set lavalink node session ids", tint.Err(err))
			}
		}
		b.Lavalink.Close()
	}

	b.Discord.Close(context.Background())
	_ = b.Database.Close()
}
