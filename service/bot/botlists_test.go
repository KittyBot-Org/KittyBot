package bot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
)

func TestUploadCommands(t *testing.T) {
	type request struct {
		method, path, auth, contentType string
		commands                        []map[string]any
	}
	var (
		mu       sync.Mutex
		requests []request
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var commands []map[string]any
		if err := json.Unmarshal(body, &commands); err != nil {
			t.Errorf("body isn't a command array: %v", err)
		}
		mu.Lock()
		requests = append(requests, request{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), commands})
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	original := commandUploads
	defer func() { commandUploads = original }()
	commandUploads = nil
	for _, upload := range original {
		real := upload.url
		upload.url = func(id snowflake.ID) string {
			u := real(id)
			// Keep the path, send it to the test server.
			for _, host := range []string{"https://top.gg", "https://discordbotlist.com"} {
				if path, ok := strings.CutPrefix(u, host); ok {
					return server.URL + path
				}
			}
			return u
		}
		commandUploads = append(commandUploads, upload)
	}

	commands := []discord.ApplicationCommandCreate{
		discord.SlashCommandCreate{Name: "play", Description: "Plays music"},
		discord.MessageCommandCreate{Name: "Report message"},
	}

	// Without tokens nothing is sent.
	uploadCommands(context.Background(), server.Client(), BotListsConfig{}, 42, commands)
	if len(requests) != 0 {
		t.Fatalf("sent %d requests without tokens", len(requests))
	}

	uploadCommands(context.Background(), server.Client(), BotListsConfig{TopGG: "tg", DiscordBotListCom: "dbl"}, 42, commands)
	want := []request{
		{method: http.MethodPut, path: "/api/v1/projects/@me/commands", auth: "Bearer tg"},
		{method: http.MethodPost, path: "/api/v1/bots/42/commands", auth: "Bot dbl"},
	}
	if len(requests) != len(want) {
		t.Fatalf("got %d requests, want %d", len(requests), len(want))
	}
	for i, got := range requests {
		if got.method != want[i].method || got.path != want[i].path || got.auth != want[i].auth || got.contentType != "application/json" {
			t.Errorf("request %d = %s %s auth %q type %q, want %s %s auth %q", i, got.method, got.path, got.auth, got.contentType, want[i].method, want[i].path, want[i].auth)
		}
		if len(got.commands) != 2 || got.commands[0]["name"] != "play" || got.commands[1]["type"] != float64(3) {
			t.Errorf("request %d sent commands %v", i, got.commands)
		}
	}
}
