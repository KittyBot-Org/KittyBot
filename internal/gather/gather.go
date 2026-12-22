// Package gather asks everyone who listens on a NATS subject and collects what they answer.
package gather

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/trace"

	"github.com/kittybot-org/kittybot/internal/otel"
)

// Replies sends request on subject and returns the answers as soon as complete says that nobody is missing. Otherwise it
// returns what there is when wait has passed since the first answer, or when ctx is done if wait is 0. ctx needs a
// deadline. The error is nats.ErrNoResponders when nobody listens.
func Replies[Resp any](ctx context.Context, nc *nats.Conn, subject string, request any, wait time.Duration, complete func([]Resp) bool) (responses []Resp, err error) {
	ctx, span := otel.Tracer().Start(ctx, subject, trace.WithSpanKind(trace.SpanKindClient))
	defer func() { otel.End(span, err) }()

	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	inbox := nc.NewInbox()
	sub, err := nc.SubscribeSync(inbox)
	if err != nil {
		return nil, err
	}
	defer func() { _ = sub.Unsubscribe() }()
	msg := &nats.Msg{Subject: subject, Reply: inbox, Data: body, Header: nats.Header{}}
	otel.Inject(ctx, msg.Header)
	if err = nc.PublishMsg(msg); err != nil {
		return nil, err
	}

	for {
		reply, err := sub.NextMsgWithContext(ctx)
		if err != nil {
			if len(responses) > 0 {
				return responses, nil
			}
			return nil, fmt.Errorf("request %s: %w", subject, err)
		}
		// This is how NATS says that nobody listens.
		if len(reply.Data) == 0 && reply.Header.Get("Status") == "503" {
			return nil, fmt.Errorf("request %s: %w", subject, nats.ErrNoResponders)
		}
		var response Resp
		if err = json.Unmarshal(reply.Data, &response); err != nil {
			return nil, fmt.Errorf("decode %s reply: %w", subject, err)
		}
		if responses = append(responses, response); len(responses) == 1 && wait > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, wait)
			defer cancel()
		}
		if complete(responses) {
			return responses, nil
		}
	}
}
