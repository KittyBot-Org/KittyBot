package botwire

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/topi314/tint"
	"go.opentelemetry.io/otel/trace"

	"github.com/kittybot-org/kittybot/internal/gather"
	"github.com/kittybot-org/kittybot/internal/otel"
)

// requestTimeout is how long a request waits for the bot when the context has no deadline.
// Playing a song can take a while: the bot may have to join the voice channel and load the tracks first.
const requestTimeout = 20 * time.Second

// Request sends request on subject and decodes the reply into a Resp, carrying the trace along.
func Request[Resp any](ctx context.Context, nc *nats.Conn, subject string, request any) (response Resp, err error) {
	ctx, span := otel.Tracer().Start(ctx, subject, trace.WithSpanKind(trace.SpanKindClient))
	defer func() { otel.End(span, err) }()

	body, err := json.Marshal(request)
	if err != nil {
		return response, err
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, requestTimeout)
		defer cancel()
	}
	msg := &nats.Msg{Subject: subject, Data: body, Header: nats.Header{}}
	otel.Inject(ctx, msg.Header)
	reply, err := nc.RequestMsgWithContext(ctx, msg)
	if err != nil {
		return response, fmt.Errorf("request %s: %w", subject, err)
	}
	if err = json.Unmarshal(reply.Data, &response); err != nil {
		return response, fmt.Errorf("decode %s reply: %w", subject, err)
	}
	return response, nil
}

// statsWait is how long to wait for the other bots after the first one answered, when some shards have no bot.
const statsWait = 500 * time.Millisecond

// NodePingTimeout is how long a bot waits for a Lavalink node to answer when asked for its ping.
const NodePingTimeout = time.Second

// RequestStats asks every bot for its numbers and adds them up. It returns as soon as every shard's bot answered, and
// what there is when some don't. The error is nats.ErrNoResponders when there is no bot at all.
func RequestStats(ctx context.Context, nc *nats.Conn, request StatsRequest) (Stats, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	wait := statsWait
	if request.Ping {
		wait += NodePingTimeout
	}
	if request.Details {
		// Counting queues for the dev page takes a while, so wait for that like for the first answer.
		wait = 0
	}
	responses, err := gather.Replies(ctx, nc, SubjectStats, request, wait, func(responses []StatsResponse) bool {
		return MergeStats(responses).complete()
	})
	if err != nil {
		return Stats{}, err
	}
	return MergeStats(responses), nil
}

// RequestNodeMove has every bot move its players off a Lavalink node and adds up what they did. The error is
// nats.ErrNoResponders when there is no bot at all.
func RequestNodeMove(ctx context.Context, nc *nats.Conn, request NodeMoveRequest) (NodeMoveResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	// Some bots have more to move than others, so the first answer says nothing about the rest.
	responses, err := gather.Replies(ctx, nc, SubjectNodeMove, request, 0, func(responses []NodeMoveResponse) bool {
		stats := make([]StatsResponse, len(responses))
		for i, response := range responses {
			stats[i] = StatsResponse{Shards: response.Shards, ShardCount: response.ShardCount}
		}
		return MergeStats(stats).complete()
	})
	if err != nil {
		return NodeMoveResponse{}, err
	}
	return mergeNodeMoves(responses), nil
}

// HandleAny is Handle for what any bot can answer: with several of them, each request goes to one.
func HandleAny[Req any, Resp any](nc *nats.Conn, subject string, handle func(ctx context.Context, request Req) Resp) (*nats.Subscription, error) {
	return nc.QueueSubscribe(subject, "bots", answer(subject, handle))
}

// Handle subscribes to the request/reply subject, answering each request with what handle returns.
// handle runs in its own goroutine, so a slow request doesn't hold up the others.
func Handle[Req any, Resp any](nc *nats.Conn, subject string, handle func(ctx context.Context, request Req) Resp) (*nats.Subscription, error) {
	return nc.Subscribe(subject, answer(subject, handle))
}

func answer[Req any, Resp any](subject string, handle func(ctx context.Context, request Req) Resp) nats.MsgHandler {
	return func(msg *nats.Msg) {
		go func() {
			ctx := otel.Extract(context.Background(), msg.Header)
			ctx, span := otel.Tracer().Start(ctx, subject, trace.WithSpanKind(trace.SpanKindServer))
			defer span.End()

			var request Req
			if err := json.Unmarshal(msg.Data, &request); err != nil {
				slog.Error("failed to decode bot request", slog.String("subject", subject), tint.Err(err))
				return
			}
			body, err := json.Marshal(handle(ctx, request))
			if err != nil {
				slog.Error("failed to encode bot reply", slog.String("subject", subject), tint.Err(err))
				return
			}
			if err = msg.Respond(body); err != nil {
				slog.Error("failed to reply to bot request", slog.String("subject", subject), tint.Err(err))
			}
		}()
	}
}

// Publish publishes message on subject. Nobody answers, so errors are only logged.
func Publish(nc *nats.Conn, subject string, message any) {
	body, err := json.Marshal(message)
	if err != nil {
		slog.Error("failed to encode bot event", slog.String("subject", subject), tint.Err(err))
		return
	}
	if err = nc.Publish(subject, body); err != nil {
		slog.Error("failed to publish bot event", slog.String("subject", subject), tint.Err(err))
	}
}
