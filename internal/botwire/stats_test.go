package botwire

import (
	"testing"
	"time"
)

func TestMergeStats(t *testing.T) {
	now := time.Now()
	first := StatsResponse{Players: 2, Commands: 5, Started: now, Commit: "new", Shards: []int{0, 1}, ShardCount: 3, Nodes: []NodeStatus{{Name: "a"}, {Name: "b", Online: true, Uptime: 5}}}
	second := StatsResponse{Players: 3, Commands: 5, Started: now.Add(-time.Hour), Commit: "old", Shards: []int{2}, ShardCount: 3, Nodes: []NodeStatus{{Name: "a", Online: true, Uptime: 9}}}

	one := MergeStats([]StatsResponse{first})
	if one.complete() || one.Handles(2) || !one.Handles(1) {
		t.Errorf("one bot = %+v", one)
	}
	both := MergeStats([]StatsResponse{first, second})
	if !both.complete() || !both.Handles(2) || both.Players != 5 || both.Commands != 5 || both.Commit != "old" || both.Bots != 2 {
		t.Errorf("both = %+v", both)
	}
	if len(both.Nodes) != 2 || both.Nodes[0] != (NodeStatus{Name: "a", Online: true, Uptime: 9}) || !both.Nodes[1].Online {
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
