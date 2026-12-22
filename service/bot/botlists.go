package bot

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/gatewaywire"
	"github.com/kittybot-org/kittybot/internal/otel"
)

// statsInterval is how often the server count goes to the bot lists. It changes slowly, and the lists show it rounded.
const statsInterval = 30 * time.Minute

// botStats are the numbers the bot lists show on the bot's page.
type botStats struct {
	Guilds int
	// Users adds up the guilds' members, so someone in two guilds counts twice, like on the website.
	Users int
	// VoiceConnections counts the voice channels the bots are in.
	VoiceConnections int
	Shards           int
}

// botListAPI is a bot list's API, which shows the bot's commands and server count on its page.
type botListAPI struct {
	name string
	// token is the bot list's API token from the config. Without one the bot list is skipped.
	token func(c BotListsConfig) string
	// auth is the Authorization header for the token.
	auth     func(token string) string
	commands func(applicationID snowflake.ID) (method string, url string)
	stats    func(applicationID snowflake.ID, stats botStats) (method string, url string, body any)
}

var botListAPIs = []botListAPI{
	{
		// https://docs.top.gg/api/v1/projects: a project token only works with @me.
		name:  "top_gg",
		token: func(c BotListsConfig) string { return c.TopGG },
		auth:  func(token string) string { return "Bearer " + token },
		commands: func(snowflake.ID) (string, string) {
			return http.MethodPut, "https://top.gg/api/v1/projects/@me/commands"
		},
		stats: func(_ snowflake.ID, stats botStats) (string, string, any) {
			body := map[string]int{"server_count": stats.Guilds}
			if stats.Shards > 0 {
				body["shard_count"] = stats.Shards
			}
			return http.MethodPatch, "https://top.gg/api/v1/projects/@me/metrics", body
		},
	},
	{
		// https://docs.discordbotlist.com/commands-list and /bot-statistics. Their library sends the token as is, though
		// the commands page says "Bot <token>".
		name:  "discord_bot_list_com",
		token: func(c BotListsConfig) string { return c.DiscordBotListCom },
		auth:  func(token string) string { return token },
		commands: func(applicationID snowflake.ID) (string, string) {
			return http.MethodPost, "https://discordbotlist.com/api/v1/bots/" + applicationID.String() + "/commands"
		},
		stats: func(applicationID snowflake.ID, stats botStats) (string, string, any) {
			body := map[string]int{"guilds": stats.Guilds}
			if stats.Users > 0 {
				body["users"] = stats.Users
			}
			if stats.VoiceConnections > 0 {
				body["voice_connections"] = stats.VoiceConnections
			}
			return http.MethodPost, "https://discordbotlist.com/api/v1/bots/" + applicationID.String() + "/stats", body
		},
	},
}

// uploadCommands sends the commands to the bot lists that have an API token in the config, so their pages list them.
// A bot list that refuses them only gets logged.
func uploadCommands(ctx context.Context, client *http.Client, cfg BotListsConfig, applicationID snowflake.ID, commands []discord.ApplicationCommandCreate) {
	for _, api := range botListAPIs {
		token := api.token(cfg)
		if token == "" {
			continue
		}
		method, url := api.commands(applicationID)
		if err := api.send(ctx, client, method, url, token, commands); err != nil {
			slog.ErrorContext(ctx, "failed to upload commands to a bot list", slog.String("botlist", api.name), tint.Err(err))
			continue
		}
		slog.InfoContext(ctx, "uploaded commands to a bot list", slog.String("botlist", api.name), slog.Int("commands", len(commands)))
	}
}

// postStats sends the server count to the bot lists that have an API token in the config.
func postStats(ctx context.Context, client *http.Client, cfg BotListsConfig, applicationID snowflake.ID, stats botStats) {
	for _, api := range botListAPIs {
		token := api.token(cfg)
		if token == "" {
			continue
		}
		method, url, body := api.stats(applicationID, stats)
		if err := api.send(ctx, client, method, url, token, body); err != nil {
			slog.ErrorContext(ctx, "failed to post the server count to a bot list", slog.String("botlist", api.name), tint.Err(err))
			continue
		}
		slog.DebugContext(ctx, "posted the server count to a bot list", slog.String("botlist", api.name), slog.Int("guilds", stats.Guilds))
	}
}

func (a botListAPI) send(ctx context.Context, client *http.Client, method string, url string, token string, body any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", a.auth(token))
	r.Header.Set("Content-Type", "application/json")
	rs, err := client.Do(r)
	if err != nil {
		return err
	}
	defer rs.Body.Close()
	if rs.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(rs.Body, 1024))
		return fmt.Errorf("%s: %s", rs.Status, bytes.TrimSpace(message))
	}
	return nil
}

func (b *Bot) botListsConfigured() bool {
	for _, api := range botListAPIs {
		if api.token(b.Config.BotLists) != "" {
			return true
		}
	}
	return false
}

// uploadCommandsToBotLists sends the commands to the bot lists in the background, see uploadCommands.
func (b *Bot) uploadCommandsToBotLists(commands []discord.ApplicationCommandCreate) {
	if !b.botListsConfigured() {
		return
	}
	client := &http.Client{Transport: otel.Transport(nil)}
	go uploadCommands(b.ctx, client, b.Config.BotLists, b.Discord.ApplicationID, commands)
}

// postStatsToBotLists sends the server count to the bot lists now and then, until the bot stops.
func (b *Bot) postStatsToBotLists() {
	if !b.botListsConfigured() {
		return
	}
	client := &http.Client{Transport: otel.Transport(nil)}
	// The first time after a minute, so the shards are ready.
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-timer.C:
		}
		if stats, ok := b.botStats(); ok {
			postStats(b.ctx, client, b.Config.BotLists, b.Discord.ApplicationID, stats)
		}
		timer.Reset(statsInterval)
	}
}

// botStats counts the guilds of all shards. It isn't ok while a shard isn't ready, since its guilds would be missing.
func (b *Bot) botStats() (botStats, bool) {
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	info, err := gatewaywire.RequestInfo(ctx, b.remote.conn())
	if err != nil {
		slog.Warn("couldn't ask the gateways for the server count", tint.Err(err))
		return botStats{}, false
	}
	if !allShardsReady(info) {
		slog.Info("not posting the server count, not every shard is ready")
		return botStats{}, false
	}
	guilds := b.Discord.Caches.GuildsLen()
	if guilds == 0 {
		return botStats{}, false
	}
	stats := botStats{Guilds: guilds, Shards: info.ShardCount}
	for guild := range b.Discord.Caches.Guilds() {
		stats.Users += guild.MemberCount
	}
	// Every bot has its own voice connections. Without an answer the bot lists keep the last number.
	if bots, err := botwire.RequestStats(ctx, b.remote.conn(), botwire.StatsRequest{}); err == nil {
		stats.VoiceConnections = bots.VoiceConnections
	} else {
		slog.Warn("couldn't ask the bots for their voice connections", tint.Err(err))
	}
	return stats, true
}

// allShardsReady is whether every shard has a gateway and is connected.
func allShardsReady(info gatewaywire.Gateways) bool {
	if info.ShardCount == 0 || len(info.Shards) < info.ShardCount {
		return false
	}
	for _, shard := range info.Shards {
		if shard.Status != gateway.StatusReady.String() {
			return false
		}
	}
	return true
}
