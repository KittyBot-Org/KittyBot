package cacheclient

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/disgoorg/snowflake/v2"
)

// gatewayWith is a gateway with one shard of two, that has one guild.
func gatewayWith(t *testing.T, shard int, guildID snowflake.ID, guildRequests *atomic.Int64) string {
	t.Helper()
	mux := http.NewServeMux()
	guild := fmt.Sprintf(`{"id":"%s","name":"guild"}`, guildID)
	mux.HandleFunc("GET /api/shards", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintf(w, `{"ids":[%d],"count":2}`, shard) })
	mux.HandleFunc("GET /api/guilds", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintf(w, `[%s]`, guild) })
	mux.HandleFunc("GET /api/guilds/count", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `{"count":1}`) })
	mux.HandleFunc("GET /api/guilds/{id}", func(w http.ResponseWriter, r *http.Request) {
		guildRequests.Add(1)
		if r.PathValue("id") != guildID.String() {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, guild)
	})
	mux.HandleFunc("GET /api/users/{id}/voice-states", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintf(w, `[{"guild_id":"%s"}]`, guildID) })
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server.URL
}

func TestSeveralGateways(t *testing.T) {
	even, odd := snowflake.ID(2<<22), snowflake.ID(3<<22)
	var evenRequests, oddRequests atomic.Int64
	c := New(gatewayWith(t, 0, even, &evenRequests) + "/, " + gatewayWith(t, 1, odd, &oddRequests))

	for _, id := range []snowflake.ID{even, odd} {
		if guild, ok := c.Guild(id); !ok || guild.ID != id {
			t.Errorf("guild %s = %v, %t", id, guild.ID, ok)
		}
	}
	if evenRequests.Load() != 1 || oddRequests.Load() != 1 {
		t.Errorf("asked the gateways %d and %d times, want only the one with the guild", evenRequests.Load(), oddRequests.Load())
	}
	if count := c.GuildsLen(); count != 2 {
		t.Errorf("guild count = %d", count)
	}
	var seen []string
	for guild := range c.Guilds() {
		seen = append(seen, guild.ID.String())
	}
	if got := strings.Join(seen, " "); got != even.String()+" "+odd.String() {
		t.Errorf("guilds = %s", got)
	}
	for range c.Guilds() {
		break
	}
	if states := c.UserVoiceStates(1); len(states) != 2 {
		t.Errorf("voice states = %+v", states)
	}
}

func TestGatewayGone(t *testing.T) {
	guild := snowflake.ID(3 << 22)
	var requests atomic.Int64
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	c := New(gone.URL + "," + gatewayWith(t, 1, guild, &requests))
	if _, ok := c.Guild(guild); !ok {
		t.Error("a gateway that is gone hides the guilds of the other")
	}
}
