package gatewaywire

import (
	"testing"
	"time"
)

func TestMergeInfo(t *testing.T) {
	now := time.Now()
	first := Info{Commit: "new", Started: now, Handles: []int{0, 2}, ShardCount: 3, Shards: []ShardStatus{{ID: 2, Status: "Ready"}, {ID: 0, Status: "Ready"}}}
	second := Info{Commit: "old", Started: now.Add(-time.Hour), Handles: []int{1}, ShardCount: 3, Shards: []ShardStatus{{ID: 1, Status: "Connecting"}}}

	both := MergeInfo([]Info{first, second})
	if !both.complete() || both.Count != 2 || both.Commit != "old" || both.ShardCount != 3 || len(both.Shards) != 3 || both.Shards[1].Status != "Connecting" {
		t.Errorf("both = %+v", both)
	}
	one := MergeInfo([]Info{first})
	if one.complete() || len(one.Shards) != 3 || one.Shards[1] != (ShardStatus{ID: 1, Status: StatusNoGateway}) {
		t.Errorf("one = %+v", one)
	}
	if all := MergeInfo([]Info{{Started: now}}); !all.complete() || len(all.Shards) != 0 {
		t.Errorf("starting gateway with all shards = %+v", all)
	}
	if none := MergeInfo(nil); none.complete() || none.Count != 0 {
		t.Errorf("none = %+v", none)
	}
}
