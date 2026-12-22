package gateway

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/disgoorg/disgo/gateway"
	"github.com/nats-io/nats.go"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/gatewaywire"
)

const (
	// identifyInterval is how long Discord wants between two logins of the same bucket.
	identifyInterval = 5 * time.Second
	// identifyTimeout is how long a login may take before the next one goes ahead, in case its gateway is gone.
	identifyTimeout = 30 * time.Second
	// identifyPoll is the longest a waiting shard sleeps before it asks again.
	identifyPoll = time.Second
	// leaderGrace is how long to wait for the gateway with the first shard before logging in without asking it. They
	// usually restart together.
	leaderGrace = 15 * time.Second
)

// identifySlots says when shards may log in. Discord puts them into maxConcurrency buckets and lets one log in per
// bucket at a time.
type identifySlots struct {
	maxConcurrency int
	interval       time.Duration
	timeout        time.Duration

	mu sync.Mutex
	// busy is until when each bucket is taken.
	busy map[int]time.Time
}

func newIdentifySlots(maxConcurrency int) *identifySlots {
	return &identifySlots{maxConcurrency: maxConcurrency, interval: identifyInterval, timeout: identifyTimeout, busy: map[int]time.Time{}}
}

// take takes the shard's bucket and returns 0, or how long until it is worth asking again.
func (s *identifySlots) take(shardID int) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	bucket := gateway.MaxConcurrencyKey(shardID, s.maxConcurrency)
	now := time.Now()
	if wait := s.busy[bucket].Sub(now); wait > 0 {
		return min(wait, identifyPoll)
	}
	s.busy[bucket] = now.Add(s.timeout)
	return 0
}

// done starts the pause after a login.
func (s *identifySlots) done(shardID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy[gateway.MaxConcurrencyKey(shardID, s.maxConcurrency)] = time.Now().Add(s.interval)
}

// identifyLimiter makes the shards of all gateways log in one after another. The gateway with the first shard hands out
// the turns, and the others ask it.
type identifyLimiter struct {
	slots *identifySlots
	// nats is nil for the gateway that hands out the turns.
	nats  *nats.Conn
	grace time.Duration
}

var _ gateway.IdentifyRateLimiter = (*identifyLimiter)(nil)

func (l *identifyLimiter) Wait(ctx context.Context, shardID int) error {
	var missingSince time.Time
	for {
		wait, err := l.ask(ctx, shardID)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if missingSince.IsZero() {
				missingSince = time.Now()
				slog.Warn("waiting for the gateway with shard 0, which says when shards may log in", slog.Int("shard_id", shardID), tint.Err(err))
			}
			wait = identifyPoll
			if time.Since(missingSince) >= l.grace {
				// Logging in at the same time as another gateway only makes Discord refuse it, and the shard tries again.
				wait = l.slots.take(shardID)
			}
		} else {
			missingSince = time.Time{}
		}
		if wait == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (l *identifyLimiter) ask(ctx context.Context, shardID int) (time.Duration, error) {
	if l.nats == nil {
		return l.slots.take(shardID), nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	body, err := json.Marshal(gatewaywire.IdentifyRequest{ShardID: shardID})
	if err != nil {
		return 0, err
	}
	reply, err := l.nats.RequestWithContext(ctx, gatewaywire.SubjectIdentify, body)
	if err != nil {
		return 0, err
	}
	var response gatewaywire.IdentifyResponse
	if err = json.Unmarshal(reply.Data, &response); err != nil {
		return 0, err
	}
	if response.Wait < 0 {
		return 0, errors.New("negative wait")
	}
	return time.Duration(response.Wait) * time.Millisecond, nil
}

func (l *identifyLimiter) Unlock(shardID int) {
	l.slots.done(shardID)
	if l.nats == nil {
		return
	}
	body, err := json.Marshal(gatewaywire.IdentifyRequest{ShardID: shardID, Done: true})
	if err == nil {
		err = l.nats.Publish(gatewaywire.SubjectIdentify, body)
	}
	if err != nil {
		slog.Error("failed to say that a shard logged in", slog.Int("shard_id", shardID), tint.Err(err))
	}
}

func (l *identifyLimiter) Close(context.Context) {}

// onIdentify hands out the turns to the other gateways.
func (l *identifyLimiter) onIdentify(msg *nats.Msg) {
	var request gatewaywire.IdentifyRequest
	if err := json.Unmarshal(msg.Data, &request); err != nil || request.ShardID < 0 {
		slog.Error("failed to read identify request", tint.Err(err))
		return
	}
	if request.Done {
		l.slots.done(request.ShardID)
		return
	}
	var response gatewaywire.IdentifyResponse
	if wait := l.slots.take(request.ShardID); wait > 0 {
		// Never round down to 0, which would let it log in.
		response.Wait = max(wait.Milliseconds(), 1)
	}
	body, err := json.Marshal(response)
	if err == nil {
		err = msg.Respond(body)
	}
	if err != nil {
		slog.Error("failed to answer identify request", tint.Err(err))
	}
}
