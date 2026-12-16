package backend

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/gatewaywire"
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
	Shards  []shard    `json:"shards"`
	// Music are the Lavalink nodes, empty while the bot is down.
	Music     []partStatus `json:"music"`
	CheckedAt time.Time    `json:"checked_at"`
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
	status, _ := s.status.get("", func() (serviceStatus, error) { return s.loadStatus(), nil })
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) loadStatus() serviceStatus {
	// Everyone waiting shares the answer, so it doesn't depend on the request that asked first.
	ctx, cancel := context.WithTimeout(s.ctx, statusTimeout)
	defer cancel()

	shards := make(chan []gatewaywire.ShardStatus, 1)
	go func() {
		response, err := botwire.Request[[]gatewaywire.ShardStatus](ctx, s.NATS, gatewaywire.SubjectShards, nil)
		if err != nil {
			slog.WarnContext(ctx, "gateway didn't answer the status check", tint.Err(err))
			shards <- nil
			return
		}
		shards <- append([]gatewaywire.ShardStatus{}, response...)
	}()
	info := make(chan gatewaywire.Info, 1)
	go func() {
		// Its shards tell whether it is up, so without an answer only its version is missing.
		response, _ := botwire.Request[gatewaywire.Info](ctx, s.NATS, gatewaywire.SubjectInfo, nil)
		info <- response
	}()
	stats, err := botwire.RequestStats(ctx, s.NATS, botwire.StatsRequest{})
	if err != nil {
		slog.WarnContext(ctx, "bot didn't answer the status check", tint.Err(err))
	}
	status := newServiceStatus(s.started, stats, err == nil, <-shards, s.shardGuilds, time.Now())
	status.Website.Version, status.Website.Commit = s.Version, s.Commit
	status.Bot.Version, status.Bot.Commit = stats.Version, stats.Commit
	if gateway := <-info; !gateway.Started.IsZero() {
		status.Gateway.Since = &gateway.Started
		status.Gateway.Version, status.Gateway.Commit = gateway.Version, gateway.Commit
	}
	return status
}

// newServiceStatus puts the answers together. shards are nil when the gateway didn't answer.
func newServiceStatus(started time.Time, stats botwire.Stats, botOnline bool, shards []gatewaywire.ShardStatus, guilds func(shards int) map[int]int, now time.Time) serviceStatus {
	status := serviceStatus{
		Website:   partStatus{Online: true, Since: &started},
		Bot:       partStatus{Online: botOnline},
		Gateway:   partStatus{Online: shards != nil},
		Bots:      stats.Bots,
		Shards:    newShards(shards, guilds, stats.Handles),
		Music:     []partStatus{},
		CheckedAt: now,
	}
	if botOnline {
		status.Bot.Since = &stats.Started
		for _, node := range stats.Nodes {
			music := partStatus{Online: node.Online}
			if node.Online && node.Uptime > 0 {
				since := now.Add(-time.Duration(node.Uptime) * time.Millisecond)
				music.Since = &since
			}
			status.Music = append(status.Music, music)
		}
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
func newShards(statuses []gatewaywire.ShardStatus, guilds func(shards int) map[int]int, handled func(shard int) bool) []shard {
	shards := make([]shard, 0, len(statuses))
	if len(statuses) == 0 {
		return shards
	}
	counts := guilds(len(statuses))
	for _, status := range statuses {
		shards = append(shards, shard{ID: status.ID, Guilds: counts[status.ID], Status: status.Status, Ping: status.LatencyMS, NoBot: handled != nil && !handled(status.ID)})
	}
	slices.SortFunc(shards, func(a, b shard) int { return a.ID - b.ID })
	return shards
}

// shardGuilds counts the guilds of each shard.
func (s *Server) shardGuilds(shards int) map[int]int {
	guilds := make(map[int]int, shards)
	for guild := range s.Cache.Guilds() {
		guilds[int(uint64(guild.ID)>>22%uint64(shards))]++
	}
	return guilds
}
