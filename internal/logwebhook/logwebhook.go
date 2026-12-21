// Package logwebhook posts what happens to KittyBot, like guild joins and votes, to a Discord webhook for its team.
package logwebhook

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/disgo/webhook"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/otel"
)

// Color is KittyBot's accent color, which the log messages use.
const Color = 0x5c5fea

// queueSize is how many messages wait at most. Discord lets a webhook post a few messages a second, so a burst like
// many shards starting at once waits, and what doesn't fit is dropped.
const queueSize = 256

type Config struct {
	// URL is the Discord webhook the log goes to. Without one nothing is posted.
	URL string `toml:"url"`
}

func (c Config) String() string {
	// The URL holds the webhook's token.
	return fmt.Sprintf("\n  URL: %s\n", strings.Repeat("*", len(c.URL)))
}

// Event is one log message.
type Event struct {
	// Title says what happened, like "Guild join".
	Title       string
	Description string
	Fields      []discord.EmbedField
	Thumbnail   string
	// Color is the embed's color, Color when 0.
	Color int
}

// Logger posts events to the webhook one after another in the background. A nil Logger does nothing, so a service
// without a webhook can still call it.
type Logger struct {
	client *webhook.Client
	queue  chan discord.WebhookMessageCreate
	done   chan struct{}
	// mu keeps Log from sending to the queue once Close closed it.
	mu     sync.RWMutex
	closed bool
}

// New returns a Logger for the webhook in the config, or nil when there is none.
func New(cfg Config) (*Logger, error) {
	if cfg.URL == "" {
		return nil, nil
	}
	client, err := webhook.NewWithURL(cfg.URL,
		webhook.WithRestClientConfigOpts(rest.WithHTTPClient(&http.Client{Transport: otel.Transport(nil)})),
		webhook.WithDefaultAllowedMentions(discord.AllowedMentions{}),
	)
	if err != nil {
		return nil, fmt.Errorf("invalid log webhook url: %w", err)
	}
	l := &Logger{
		client: client,
		queue:  make(chan discord.WebhookMessageCreate, queueSize),
		done:   make(chan struct{}),
	}
	go l.run()
	return l, nil
}

// Log queues the event. It never blocks: when the queue is full the event is dropped.
func (l *Logger) Log(event Event) {
	if l == nil {
		return
	}
	color := event.Color
	if color == 0 {
		color = Color
	}
	now := time.Now()
	embed := discord.Embed{
		Title:       event.Title,
		Description: event.Description,
		Fields:      event.Fields,
		Color:       color,
		Timestamp:   &now,
	}
	if event.Thumbnail != "" {
		embed.Thumbnail = &discord.EmbedResource{URL: event.Thumbnail}
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.closed {
		return
	}
	select {
	case l.queue <- discord.WebhookMessageCreate{Embeds: []discord.Embed{embed}}:
	default:
		slog.Warn("log webhook queue is full, dropping a message", slog.String("title", event.Title))
	}
}

func (l *Logger) run() {
	defer close(l.done)
	for message := range l.queue {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if _, err := l.client.CreateMessage(message, rest.CreateWebhookMessageParams{}, rest.WithCtx(ctx)); err != nil {
			slog.Error("failed to post to the log webhook", tint.Err(err))
		}
		cancel()
	}
}

// Close posts what is still queued, waiting at most until ctx ends.
func (l *Logger) Close(ctx context.Context) {
	if l == nil {
		return
	}
	l.mu.Lock()
	if !l.closed {
		l.closed = true
		close(l.queue)
	}
	l.mu.Unlock()
	select {
	case <-l.done:
	case <-ctx.Done():
	}
	l.client.Close(ctx)
}

// Escape keeps names like guild and user names from turning into markdown.
func Escape(text string) string {
	return markdownEscaper.Replace(text)
}

var markdownEscaper = strings.NewReplacer("\\", "\\\\", "*", "\\*", "_", "\\_", "`", "\\`", "~", "\\~", "|", "\\|", ">", "\\>", "[", "\\[", "]", "\\]")
