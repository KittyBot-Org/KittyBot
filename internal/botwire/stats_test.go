package botwire

import (
	"slices"
	"testing"
	"time"
)

func TestMergeStats(t *testing.T) {
	now := time.Now()
	first := StatsResponse{Players: 2, VoiceConnections: 4, Commands: 5, Started: now, Commit: "new", Shards: []int{0, 1}, ShardCount: 3, Nodes: []NodeStatus{{Name: "a"}, {Name: "b", Online: true, Uptime: 5}}}
	second := StatsResponse{Players: 3, VoiceConnections: 3, Commands: 5, Started: now.Add(-time.Hour), Commit: "old", Shards: []int{2}, ShardCount: 3, Nodes: []NodeStatus{{Name: "a", Online: true, Uptime: 9}}}

	one := MergeStats([]StatsResponse{first})
	if one.complete() || one.Handles(2) || !one.Handles(1) {
		t.Errorf("one bot = %+v", one)
	}
	both := MergeStats([]StatsResponse{first, second})
	if !both.complete() || !both.Handles(2) || both.Players != 5 || both.VoiceConnections != 7 || both.Commands != 5 || both.Commit != "old" || both.Bots != 2 {
		t.Errorf("both = %+v", both)
	}
	if len(both.Nodes) != 2 || !both.Nodes[0].Online || both.Nodes[0].Uptime != 9 || !both.Nodes[1].Online {
		t.Errorf("nodes = %+v", both.Nodes)
	}
	// A bot without shards handles all of them.
	if all := MergeStats([]StatsResponse{{Players: 1}}); !all.complete() || !all.Handles(99) {
		t.Errorf("all = %+v", all)
	}
	if none := MergeStats(nil); none.complete() || none.Handles(0) {
		t.Errorf("none = %+v", none)
	}
}

// Several bots use the same node, maybe under different names, and each only counts its own players.
func TestMergeSharedNodes(t *testing.T) {
	responses := []StatsResponse{
		{Shards: []int{0}, ShardCount: 2, Nodes: []NodeStatus{{Name: "node1", Address: "one:2333", Players: 2}, {Name: "node2", Address: "two:2333", Online: true, Ping: 4}}},
		{Shards: []int{1}, ShardCount: 2, Nodes: []NodeStatus{{Name: "first", Address: "one:2333", Online: true, Players: 3, Ping: 8}, {Name: "node1", Address: "three:2333"}}},
	}
	// The names don't depend on who answers first.
	slices.Reverse(responses)
	merged := MergeStats(responses)
	if len(merged.Nodes) != 3 {
		t.Fatalf("nodes = %+v", merged.Nodes)
	}
	if node := merged.Nodes[0]; node.Name != "node1" || node.Players != 5 || !node.Online || node.Ping != 8 {
		t.Errorf("shared node = %+v", node)
	}
}
