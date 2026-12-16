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
		Nodes:   []botwire.NodeStatus{{Name: "a", Online: true, Uptime: (2 * time.Hour).Milliseconds()}, {Name: "b", Uptime: 5}},
	}}), true, []gatewaywire.ShardStatus{{ID: 1, Status: "Ready", LatencyMS: 20}, {ID: 0, Status: "Ready"}}, guilds, now)
	if !status.Website.Online || !status.Bot.Online || !status.Bot.Since.Equal(started) || !status.Gateway.Online {
		t.Errorf("status = %#v", status)
	}
	if len(status.Shards) != 2 || status.Shards[1] != (shard{ID: 1, Guilds: 4, Status: "Ready", Ping: 20}) {
		t.Errorf("shards = %#v", status.Shards)
	}
	if len(status.Music) != 2 || !status.Music[0].Since.Equal(now.Add(-2*time.Hour)) || status.Music[1].Online || status.Music[1].Since != nil {
		t.Errorf("music = %#v", status.Music)
	}

	down := newServiceStatus(started, botwire.Stats{}, false, nil, guilds, now)
	if down.Bot.Online || down.Bot.Since != nil || down.Gateway.Online || down.Shards == nil || down.Music == nil {
		t.Errorf("down = %#v", down)
	}
	// A gateway without shards yet is up, it just starts.
	if starting := newServiceStatus(started, botwire.Stats{}, true, []gatewaywire.ShardStatus{}, guilds, now); !starting.Gateway.Online {
		t.Error("an answering gateway counts as down")
	}
}
