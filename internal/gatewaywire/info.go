package gatewaywire

import (
	"context"
	"slices"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/kittybot-org/kittybot/internal/gather"
)

const (
	// infoTimeout is how long to wait for the first gateway, and infoWait for the others after it.
	infoTimeout = 3 * time.Second
	infoWait    = 500 * time.Millisecond
)

// StatusNoGateway is the status of a shard that no gateway has.
const StatusNoGateway = "No gateway"

// Gateways is what all gateways together say. Version, Commit and Started are the ones of the gateway that runs the
// longest, and Handles is empty when one has all shards.
type Gateways struct {
	Info
	// Count is how many gateways answered.
	Count int
}

// RequestInfo asks every gateway about itself and puts the answers together. It returns as soon as every shard has a
// gateway, and what there is when some don't. The error is nats.ErrNoResponders when there is no gateway at all.
func RequestInfo(ctx context.Context, nc *nats.Conn) (Gateways, error) {
	ctx, cancel := context.WithTimeout(ctx, infoTimeout)
	defer cancel()
	infos, err := gather.Replies(ctx, nc, SubjectInfo, nil, infoWait, func(infos []Info) bool {
		return MergeInfo(infos).complete()
	})
	if err != nil {
		return Gateways{}, err
	}
	return MergeInfo(infos), nil
}

// MergeInfo puts the answers of the gateways together. Shards without a gateway get StatusNoGateway.
func MergeInfo(infos []Info) Gateways {
	merged := Gateways{Count: len(infos)}
	all := false
	for _, info := range infos {
		if merged.Started.IsZero() || info.Started.Before(merged.Started) {
			merged.Started, merged.Version, merged.Commit = info.Started, info.Version, info.Commit
		}
		merged.ShardCount = max(merged.ShardCount, info.ShardCount)
		merged.Shards = append(merged.Shards, info.Shards...)
		merged.Handles = append(merged.Handles, info.Handles...)
		all = all || len(info.Handles) == 0
	}
	if all {
		merged.Handles = nil
	}
	if merged.Count > 0 && !all {
		for id := range merged.ShardCount {
			if !slices.Contains(merged.Handles, id) {
				merged.Shards = append(merged.Shards, ShardStatus{ID: id, Status: StatusNoGateway})
			}
		}
	}
	slices.SortFunc(merged.Shards, func(a, b ShardStatus) int { return a.ID - b.ID })
	return merged
}

// complete is whether every shard's gateway answered.
func (g Gateways) complete() bool {
	if g.Count == 0 || len(g.Handles) == 0 {
		return g.Count > 0
	}
	for id := range g.ShardCount {
		if !slices.Contains(g.Handles, id) {
			return false
		}
	}
	return g.ShardCount > 0
}
