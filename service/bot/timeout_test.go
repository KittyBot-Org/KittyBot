package bot

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/cacheclient"
)

func TestTimeoutOff(t *testing.T) {
	// The bot sits in channel 20 of guild 10 by itself.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/voice-members") {
			_, _ = io.WriteString(w, `[{"member":{"user":{"id":"9","bot":true}}}]`)
			return
		}
		_, _ = io.WriteString(w, `{"guild_id":"10","channel_id":"20","user_id":"9"}`)
	}))
	defer server.Close()
	b := &Bot{
		Discord:         &bot.Client{ApplicationID: 9, Caches: cacheclient.New(server.URL)},
		Lavalink:        disgolink.New(9),
		aloneLeaveAfter: time.Hour,
	}
	watched := func() bool {
		b.checkAlone(10)
		b.alone.mu.Lock()
		defer b.alone.mu.Unlock()
		return b.alone.guilds[10] != nil
	}

	if !watched() {
		t.Error("the timeout doesn't start when everyone left")
	}
	b.timeoutOff.Store(snowflake.ID(10), true)
	if !b.TimeoutOff(10) || watched() {
		t.Error("the timeout goes on although it is off")
	}
	// The guild has no player, so the next one starts with the timeout.
	b.dropOldTimeouts()
	if b.TimeoutOff(10) || !watched() {
		t.Error("the timeout stays off after the player ended")
	}
	b.alone.guilds[10].leave.Stop()
}
