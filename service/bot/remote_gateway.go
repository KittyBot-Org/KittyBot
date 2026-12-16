package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/snowflake/v2"
	"github.com/nats-io/nats.go"
	"github.com/topi314/tint"
	"go.opentelemetry.io/otel/trace"

	"github.com/kittybot-org/kittybot/internal/gatewaywire"
	"github.com/kittybot-org/kittybot/internal/otel"
	"github.com/kittybot-org/kittybot/internal/shards"
)

func newRemoteGateway(natsURL string, handled shards.Set, shardCount int) (*remoteGateway, error) {
	if natsURL == "" {
		return nil, fmt.Errorf("nats url is required")
	}
	nc, err := nats.Connect(natsURL, nats.Name("kittybot"))
	if err != nil {
		return nil, fmt.Errorf("connect nats: %w", err)
	}
	return &remoteGateway{nc: nc, shards: handled, shardCount: shardCount, status: gateway.StatusUnconnected}, nil
}

// remoteGateway is a gateway.Gateway that does not open a Discord websocket.
// Several bots and gateways can share the shards, and each bot can hear from each gateway.
type remoteGateway struct {
	nc     *nats.Conn
	client *bot.Client
	subs   []*nats.Subscription
	// shards are the shards whose events this gets, and shardCount how many there are, 0 when it isn't configured.
	shards     shards.Set
	shardCount int
	// lastShardCount is how many shards the gateway said there are, 0 until it did.
	lastShardCount atomic.Int64
	// complained is when it last logged that the gateway has another shard count.
	complained atomic.Int64

	mu     sync.Mutex
	status gateway.Status
}

func (g *remoteGateway) bind(client *bot.Client) {
	g.client = client
}

// conn returns the NATS connection, which the bot also answers the backend on. It is nil once closed.
func (g *remoteGateway) conn() *nats.Conn {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.nc
}

func (g *remoteGateway) ShardID() int { return 0 }

func (g *remoteGateway) ShardCount() int { return 0 }

func (g *remoteGateway) SessionID() *string { return nil }

func (g *remoteGateway) LastSequenceReceived() *int { return nil }

func (g *remoteGateway) ResumeURL() *string { return nil }

func (g *remoteGateway) Intents() gateway.Intents {
	return gateway.IntentGuilds | gateway.IntentGuildVoiceStates | gateway.IntentGuildMembers | gateway.IntentAutoModerationExecution
}

func (g *remoteGateway) Open(context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.subs != nil {
		g.status = gateway.StatusReady
		return nil
	}
	subjects := []string{gatewaywire.SubjectAllEvents}
	if !g.shards.All() {
		subjects = nil
		for _, id := range g.shards.IDs() {
			subjects = append(subjects, gatewaywire.EventsSubject(id))
		}
	}
	for _, subject := range subjects {
		sub, err := g.nc.Subscribe(subject, g.onEvent)
		if err != nil {
			g.status = gateway.StatusDisconnected
			return fmt.Errorf("subscribe gateway events: %w", err)
		}
		g.subs = append(g.subs, sub)
	}
	g.status = gateway.StatusReady
	return nil
}

func (g *remoteGateway) Close(context.Context) {
	g.CloseWithCode(context.Background(), 0, "")
}

func (g *remoteGateway) CloseWithCode(context.Context, int, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, sub := range g.subs {
		_ = sub.Unsubscribe()
	}
	g.subs = nil
	g.status = gateway.StatusDisconnected
	if g.nc != nil {
		_ = g.nc.Drain()
		g.nc = nil
	}
}

func (g *remoteGateway) Status() gateway.Status {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.status
}

func (g *remoteGateway) Send(ctx context.Context, op gateway.Opcode, data gateway.MessageData) (err error) {
	ctx, span := otel.Tracer().Start(ctx, "gateway.send", trace.WithSpanKind(trace.SpanKindClient))
	defer func() { otel.End(span, err) }()

	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var guild struct {
		GuildID snowflake.ID `json:"guild_id"`
	}
	_ = json.Unmarshal(payload, &guild)
	body, err := json.Marshal(gatewaywire.SendRequest{
		Opcode:  op,
		GuildID: guild.GuildID,
		Data:    payload,
	})
	if err != nil {
		return err
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	g.mu.Lock()
	nc := g.nc
	g.mu.Unlock()
	if nc == nil {
		return fmt.Errorf("gateway is closed")
	}
	count, err := g.currentShardCount(ctx, nc)
	if err != nil {
		return fmt.Errorf("get shard count: %w", err)
	}
	msg := &nats.Msg{Subject: gatewaywire.SendSubject(shards.Of(guild.GuildID, count)), Data: body, Header: nats.Header{}}
	otel.Inject(ctx, msg.Header)
	reply, err := nc.RequestMsgWithContext(ctx, msg)
	if err != nil {
		return err
	}
	var response gatewaywire.SendResponse
	if err = json.Unmarshal(reply.Data, &response); err != nil {
		return err
	}
	if response.Error != "" {
		return fmt.Errorf("%s", response.Error)
	}
	return nil
}

func (g *remoteGateway) Latency() time.Duration { return 0 }

func (g *remoteGateway) Presence() *gateway.MessageDataPresenceUpdate { return nil }

// currentShardCount is how many shards there are, which says which gateway to send to.
func (g *remoteGateway) currentShardCount(ctx context.Context, nc *nats.Conn) (int, error) {
	if g.shardCount != 0 {
		return g.shardCount, nil
	}
	if count := g.lastShardCount.Load(); count != 0 {
		return int(count), nil
	}
	info, err := gatewaywire.RequestInfo(ctx, nc)
	if err != nil {
		return 0, err
	}
	if info.ShardCount == 0 {
		return 0, errors.New("the gateway is still starting")
	}
	g.lastShardCount.CompareAndSwap(0, int64(info.ShardCount))
	return info.ShardCount, nil
}

func (g *remoteGateway) onEvent(msg *nats.Msg) {
	var event gatewaywire.Event
	if err := json.Unmarshal(msg.Data, &event); err != nil {
		slog.Error("failed to decode gateway event", tint.Err(err))
		return
	}
	if g.shardCount != 0 && event.ShardCount != g.shardCount {
		// With another count the guilds are on other shards, so another bot may handle this event as well.
		if now := time.Now().Unix(); now-g.complained.Load() >= 60 {
			g.complained.Store(now)
			slog.Error("ignoring events, the gateway has another shard count", slog.Int("gateway", event.ShardCount), slog.Int("shard_count", g.shardCount))
		}
		return
	}
	if event.ShardCount != 0 {
		g.lastShardCount.Store(int64(event.ShardCount))
	}
	data, err := gateway.UnmarshalEventData(event.Data, event.Type)
	if err != nil {
		slog.Error("failed to unmarshal gateway event", slog.String("type", string(event.Type)), tint.Err(err))
		return
	}
	if g.client == nil {
		return
	}
	g.client.EventManager.HandleGatewayEvent(g, event.Type, event.Sequence, data)
}
