package bot

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/disgoorg/disgo/bot"

	"github.com/kittybot-org/kittybot/internal/cacheclient"
)

// TestIsAlone reads the voice channel through the gateway's cache API, like the running bot does.
func TestIsAlone(t *testing.T) {
	const (
		self     = `{"member":{"user":{"id":"1","bot":true}}}`
		otherBot = `{"member":{"user":{"id":"2","bot":true}}}`
		person   = `{"member":{"user":{"id":"3"}}}`
	)
	tests := []struct {
		name   string
		status int
		body   string
		alone  bool
	}{
		{"only the bot", http.StatusOK, "[" + self + "]", true},
		{"only bots", http.StatusOK, "[" + self + "," + otherBot + "]", true},
		{"a person listens", http.StatusOK, "[" + self + "," + person + "]", false},
		{"a person and another bot", http.StatusOK, "[" + self + "," + otherBot + "," + person + "]", false},
		{"the gateway doesn't know the channel", http.StatusNotFound, "", false},
		{"the gateway fails", http.StatusInternalServerError, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/guilds/10/channels/20/voice-members" {
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()

			b := &Bot{Discord: &bot.Client{Caches: cacheclient.New(server.URL)}}
			if alone := b.isAlone(10, 20); alone != tt.alone {
				t.Errorf("isAlone = %t, want %t", alone, tt.alone)
			}
		})
	}
}
