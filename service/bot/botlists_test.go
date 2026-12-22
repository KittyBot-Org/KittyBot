package bot

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/gatewaywire"
)

type botListRequest struct {
	method, path, auth, contentType string
	body                            jsontext.Value
}

// fakeBotLists sends the bot lists' requests to a test server instead, and returns what it got.
func fakeBotLists(t *testing.T) (*http.Client, func() []botListRequest) {
	t.Helper()
	var (
		mu       sync.Mutex
		requests []botListRequest
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests = append(requests, botListRequest{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), body})
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)

	original := botListAPIs
	t.Cleanup(func() { botListAPIs = original })
	toServer := func(u string) string {
		for _, host := range []string{"https://top.gg", "https://discordbotlist.com"} {
			if path, ok := strings.CutPrefix(u, host); ok {
				return server.URL + path
			}
		}
		return u
	}
	botListAPIs = nil
	for _, api := range original {
		commands, stats := api.commands, api.stats
		api.commands = func(id snowflake.ID) (string, string) {
			method, u := commands(id)
			return method, toServer(u)
		}
		api.stats = func(id snowflake.ID, s botStats) (string, string, any) {
			method, u, body := stats(id, s)
			return method, toServer(u), body
		}
		botListAPIs = append(botListAPIs, api)
	}
	return server.Client(), func() []botListRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]botListRequest(nil), requests...)
	}
}

func checkRequests(t *testing.T, got []botListRequest, want []botListRequest) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d requests, want %d", len(got), len(want))
	}
	for i := range got {
		if got[i].method != want[i].method || got[i].path != want[i].path || got[i].auth != want[i].auth || got[i].contentType != "application/json" {
			t.Errorf("request %d = %s %s auth %q type %q, want %s %s auth %q", i, got[i].method, got[i].path, got[i].auth, got[i].contentType, want[i].method, want[i].path, want[i].auth)
		}
		if want[i].body == nil {
			continue
		}
		// Maps come out in a random order, so sort the keys of both.
		if err := errors.Join(got[i].body.Canonicalize(), want[i].body.Canonicalize()); err != nil {
			t.Errorf("request %d body %s: %v", i, got[i].body, err)
		}
		if string(got[i].body) != string(want[i].body) {
			t.Errorf("request %d body = %s, want %s", i, got[i].body, want[i].body)
		}
	}
}

func TestUploadCommands(t *testing.T) {
	client, requests := fakeBotLists(t)
	commands := []discord.ApplicationCommandCreate{
		discord.SlashCommandCreate{Name: "play", Description: "Plays music"},
		discord.MessageCommandCreate{Name: "Report message"},
	}

	// Without tokens nothing is sent.
	uploadCommands(context.Background(), client, BotListsConfig{}, 42, commands)
	if len(requests()) != 0 {
		t.Fatalf("sent %d requests without tokens", len(requests()))
	}

	uploadCommands(context.Background(), client, BotListsConfig{TopGG: "tg", DiscordBotListCom: "dbl"}, 42, commands)
	got := requests()
	checkRequests(t, got, []botListRequest{
		{method: http.MethodPut, path: "/api/v1/projects/@me/commands", auth: "Bearer tg"},
		{method: http.MethodPost, path: "/api/v1/bots/42/commands", auth: "dbl"},
	})
	for i, request := range got {
		var sent []map[string]any
		if err := json.Unmarshal(request.body, &sent); err != nil || len(sent) != 2 || sent[0]["name"] != "play" || sent[1]["type"] != float64(3) {
			t.Errorf("request %d sent commands %s", i, request.body)
		}
	}
}

func TestPostStats(t *testing.T) {
	client, requests := fakeBotLists(t)
	postStats(context.Background(), client, BotListsConfig{TopGG: "tg", DiscordBotListCom: "dbl"}, 42, botStats{Guilds: 1234, Users: 56789, VoiceConnections: 12, Shards: 2})
	checkRequests(t, requests(), []botListRequest{
		{method: http.MethodPatch, path: "/api/v1/projects/@me/metrics", auth: "Bearer tg", body: jsontext.Value(`{"server_count":1234,"shard_count":2}`)},
		{method: http.MethodPost, path: "/api/v1/bots/42/stats", auth: "dbl", body: jsontext.Value(`{"guilds":1234,"users":56789,"voice_connections":12}`)},
	})
}

func TestAllShardsReady(t *testing.T) {
	ready := gatewaywire.ShardStatus{Status: "Ready"}
	for name, tt := range map[string]struct {
		info gatewaywire.Gateways
		want bool
	}{
		"all ready":    {gatewaywire.Gateways{Info: gatewaywire.Info{ShardCount: 2, Shards: []gatewaywire.ShardStatus{ready, ready}}}, true},
		"one starting": {gatewaywire.Gateways{Info: gatewaywire.Info{ShardCount: 2, Shards: []gatewaywire.ShardStatus{ready, {Status: "Identifying"}}}}, false},
		"one missing":  {gatewaywire.Gateways{Info: gatewaywire.Info{ShardCount: 2, Shards: []gatewaywire.ShardStatus{ready}}}, false},
		"no gateway":   {gatewaywire.Gateways{}, false},
	} {
		if got := allShardsReady(tt.info); got != tt.want {
			t.Errorf("%s: allShardsReady = %t, want %t", name, got, tt.want)
		}
	}
}
