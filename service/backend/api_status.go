package backend

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/gatewaywire"
	"github.com/kittybot-org/kittybot/internal/shards"
)

// statusTimeout is how long the status page waits for a service before it counts as down.
const statusTimeout = 3 * time.Second

// serviceStatus says how KittyBot's parts are doing, for the public status page.
type serviceStatus struct {
	Website partStatus `json:"website"`
	Bot     partStatus `json:"bot"`
	// Bots is how many bots share the shards.
	Bots int `json:"bots"`
	// Gateway is the connection to Discord, which Shards split up. It is online when it answers, whatever its shards do.
	Gateway partStatus `json:"gateway"`
	// Gateways is how many gateways share the shards.
	Gateways int     `json:"gateways"`
	Shards   []shard `json:"shards"`
	// Nodes are the Lavalink nodes, which play the music. It is empty while the bot is down.
	Nodes     []nodeStatus `json:"nodes"`
	CheckedAt time.Time    `json:"checked_at"`
}

// nodeStatus is what everyone may know about a Lavalink node. The dev page shows the rest.
type nodeStatus struct {
	Name   string     `json:"name"`
	Online bool       `json:"online"`
	Since  *time.Time `json:"since,omitempty"`
	// Ping is 0 when the node didn't answer.
	Ping int64 `json:"ping"`
	// Players are KittyBot's players on the node, of all bots together.
	Players int `json:"players"`
}

type partStatus struct {
	Online bool `json:"online"`
	// Since is when it started, if that is known.
	Since *time.Time `json:"since,omitempty"`
	// Version and Commit say which build runs, for KittyBot's own parts.
	Version string `json:"version,omitempty"`
	Commit  string `json:"commit,omitempty"`
}

// handleStatus needs no login, so it says nothing about what is played or where.
func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	// A part that doesn't answer is a result here, so this never fails.
	status, _ := s.status.Get("", func() (serviceStatus, error) { return s.loadStatus(), nil })
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) loadStatus() serviceStatus {
	// Everyone waiting shares the answer, so it doesn't depend on the request that asked first.
	ctx, cancel := context.WithTimeout(s.ctx, statusTimeout)
	defer cancel()

	answer := make(chan gatewaywire.Gateways, 1)
	go func() {
		gateways, err := gatewaywire.RequestInfo(ctx, s.NATS)
		if err != nil {
			slog.WarnContext(ctx, "gateway didn't answer the status check", tint.Err(err))
		}
		answer <- gateways
	}()
	stats, err := botwire.RequestStats(ctx, s.NATS, botwire.StatsRequest{Ping: true})
	if err != nil {
		slog.WarnContext(ctx, "bot didn't answer the status check", tint.Err(err))
	}
	status := newServiceStatus(s.started, stats, err == nil, <-answer, s.shardGuilds, time.Now())
	status.Website.Version, status.Website.Commit = s.Version, s.Commit
	status.Bot.Version, status.Bot.Commit = stats.Version, stats.Commit
	return status
}

// newServiceStatus puts the answers together. gateways is empty when none answered.
func newServiceStatus(started time.Time, stats botwire.Stats, botOnline bool, gateways gatewaywire.Gateways, guilds func(shards int) map[int]int, now time.Time) serviceStatus {
	status := serviceStatus{
		Website:   partStatus{Online: true, Since: &started},
		Bot:       partStatus{Online: botOnline},
		Gateway:   partStatus{Online: gateways.Count > 0},
		Gateways:  gateways.Count,
		Bots:      stats.Bots,
		Shards:    newShards(gateways, guilds, stats.Handles),
		Nodes:     []nodeStatus{},
		CheckedAt: now,
	}
	if gateways.Count > 0 {
		status.Gateway.Since = &gateways.Started
		status.Gateway.Version, status.Gateway.Commit = gateways.Version, gateways.Commit
	}
	if !botOnline {
		return status
	}
	status.Bot.Since = &stats.Started
	for _, node := range stats.Nodes {
		entry := nodeStatus{Name: node.Name, Online: node.Online, Ping: node.Ping, Players: node.Players}
		if node.Online && node.Uptime > 0 {
			since := now.Add(-time.Duration(node.Uptime) * time.Millisecond)
			entry.Since = &since
		}
		status.Nodes = append(status.Nodes, entry)
	}
	return status
}

type shard struct {
	ID     int    `json:"id"`
	Guilds int    `json:"guilds"`
	Status string `json:"status"`
	Ping   int64  `json:"ping"`
	// NoBot is set when the shard is connected, but no bot handles it.
	NoBot bool `json:"no_bot,omitempty"`
}

// newShards lists the shards by id with how many guilds each has. handled says which have a bot, if that is known.
func newShards(gateways gatewaywire.Gateways, guilds func(shards int) map[int]int, handled func(shard int) bool) []shard {
	shards := make([]shard, 0, len(gateways.Shards))
	if gateways.ShardCount == 0 {
		return shards
	}
	counts := guilds(gateways.ShardCount)
	for _, status := range gateways.Shards {
		shards = append(shards, shard{ID: status.ID, Guilds: counts[status.ID], Status: status.Status, Ping: status.LatencyMS, NoBot: handled != nil && !handled(status.ID)})
	}
	return shards
}

// shardGuilds counts the guilds of each shard.
func (s *Server) shardGuilds(count int) map[int]int {
	guilds := make(map[int]int, count)
	for guild := range s.Cache.Guilds() {
		guilds[shards.Of(guild.ID, count)]++
	}
	return guilds
}
