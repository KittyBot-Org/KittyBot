package backend

import (
	"testing"
	"time"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/gatewaywire"
)

func TestNewServiceStatus(t *testing.T) {
	now := time.Date(2026, 12, 15, 22, 0, 0, 0, time.UTC)
	started := now.Add(-time.Hour)
	guilds := func(int) map[int]int { return map[int]int{0: 3, 1: 4} }

	status := newServiceStatus(started, botwire.MergeStats([]botwire.StatsResponse{{
		Started: started,
		Nodes:   []botwire.NodeStatus{{Name: "a", Online: true, Uptime: (2 * time.Hour).Milliseconds(), Ping: 7, Players: 3}, {Name: "b", Uptime: 5}},
	}}), true, gatewaywire.MergeInfo([]gatewaywire.Info{{Started: started, ShardCount: 2, Shards: []gatewaywire.ShardStatus{{ID: 1, Status: "Ready", LatencyMS: 20}, {ID: 0, Status: "Ready"}}}}), guilds, now)
	if !status.Website.Online || !status.Bot.Online || !status.Bot.Since.Equal(started) || !status.Gateway.Online {
		t.Errorf("status = %#v", status)
	}
	if len(status.Shards) != 2 || status.Shards[1] != (shard{ID: 1, Guilds: 4, Status: "Ready", Ping: 20}) {
		t.Errorf("shards = %#v", status.Shards)
	}
	if len(status.Nodes) != 2 || !status.Nodes[0].Since.Equal(now.Add(-2*time.Hour)) || status.Nodes[1].Online || status.Nodes[1].Since != nil || status.Nodes[0].Ping != 7 || status.Nodes[0].Players != 3 {
		t.Errorf("nodes = %#v", status.Nodes)
	}

	down := newServiceStatus(started, botwire.Stats{}, false, gatewaywire.Gateways{}, guilds, now)
	if down.Bot.Online || down.Bot.Since != nil || down.Gateway.Online || down.Shards == nil || down.Nodes == nil {
		t.Errorf("down = %#v", down)
	}
	// A gateway without shards yet is up, it just starts.
	if starting := newServiceStatus(started, botwire.Stats{}, true, gatewaywire.MergeInfo([]gatewaywire.Info{{Started: started}}), guilds, now); !starting.Gateway.Online {
		t.Error("an answering gateway counts as down")
	}
}
