package bot

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"

	"github.com/kittybot-org/kittybot/internal/cacheclient"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

func TestSongStatus(t *testing.T) {
	playing, paused, waiting := ui.Icon(ui.IconMusic), ui.Icon(ui.IconPause), ui.Icon(ui.IconHourglass)
	song := &lavalink.Track{Info: lavalink.TrackInfo{Title: "One More Time", Author: "Daft Punk"}}
	video := &lavalink.Track{Info: lavalink.TrackInfo{Title: "Daft Punk - One More Time", Author: "Daft Punk"}}
	tests := []struct {
		name            string
		track           *lavalink.Track
		paused, waiting bool
		want            string
	}{
		{"playing", song, false, false, playing + " One More Time · Daft Punk"},
		{"paused", song, true, false, paused + " One More Time · Daft Punk"},
		{"waiting", song, true, true, waiting + " One More Time · Daft Punk"},
		{"artist in the title", video, false, false, playing + " Daft Punk - One More Time"},
		{"nothing", nil, false, false, ""},
	}
	for _, test := range tests {
		got := songStatus(test.track, test.paused, test.waiting)
		if got != test.want {
			t.Errorf("%s: status = %q, want %q", test.name, got, test.want)
		}
		if got != "" && !isOwnStatus(got) {
			t.Errorf("%s: the bot doesn't know its own status", test.name)
		}
	}
	// Discord may replace an emoji with its name.
	if !isOwnStatus(":play: Song") {
		t.Error("the bot doesn't know its status without the emoji")
	}
	// Older versions set these.
	for _, old := range []string{"⏳ Song", "<:kb_i_music:1> Song", ":kb_i_music: Song"} {
		if !isOwnStatus(old) {
			t.Errorf("the bot doesn't know the status %q older versions set", old)
		}
	}
	if isOwnStatus("movie night") || isOwnStatus("<:party:1> movie night") || isOwnStatus("<:music:1> movie night") {
		t.Error("a person's status counts as the bot's")
	}
}

func TestVoiceStatus(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	status := http.StatusNoContent
	discordAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Status string `json:"status"`
		}
		_ = json.UnmarshalRead(r.Body, &body)
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, r.Method+" "+r.URL.Path+" "+body.Status)
		w.WriteHeader(status)
		if status == http.StatusForbidden {
			_, _ = io.WriteString(w, `{"code":50013,"message":"Missing Permissions"}`)
		}
	}))
	defer discordAPI.Close()
	cache := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"guild_id":"10","channel_id":"20","user_id":"9"}`)
	}))
	defer cache.Close()
	enabled := true
	b := &Bot{
		ctx:         t.Context(),
		showsStatus: func() bool { return enabled },
		Discord:     &bot.Client{ApplicationID: 9, Caches: cacheclient.New(cache.URL), Rest: rest.New(rest.NewClient("token", rest.WithURL(discordAPI.URL)))},
		Lavalink:    disgolink.New(9),
	}
	show := func() {
		b.voiceStatuses.mu.Lock()
		defer b.voiceStatuses.mu.Unlock()
		shown := b.voiceStatuses.get(10)
		shown.channel, shown.text = 20, ui.Icon(ui.IconMusic)+" Song"
	}

	show()
	b.clearVoiceStatus(10)
	if want := []string{"PUT /channels/20/voice-status "}; !slices.Equal(sent, want) {
		t.Errorf("sent %q, want %q", sent, want)
	}
	// Without a status of the bot there is nothing to clear.
	b.clearVoiceStatus(10)
	// Someone wrote their own over it.
	show()
	b.onVoiceStatus(10, 20, "movie night")
	b.clearVoiceStatus(10)
	if len(sent) != 1 {
		t.Errorf("sent %q for a status that isn't the bot's", sent[1:])
	}
	b.onVoiceStatus(10, 20, "")
	if b.voiceStatuses.blocked(20) {
		t.Error("the channel stays blocked after the status was cleared")
	}

	// What the player does shows once, and goes when the setting is turned off.
	sent = nil
	player := b.Lavalink.Player(10)
	player.Track = &lavalink.Track{Info: lavalink.TrackInfo{Title: "Song"}}
	shown := &voiceStatus{}
	b.syncVoiceStatus(10, shown, false)
	b.syncVoiceStatus(10, shown, false)
	player.Paused = true
	b.syncVoiceStatus(10, shown, false)
	enabled = false
	b.syncVoiceStatus(10, shown, true)
	const put = "PUT /channels/20/voice-status "
	if want := []string{put + ui.Icon(ui.IconMusic) + " Song", put + ui.Icon(ui.IconPause) + " Song", put}; !slices.Equal(sent, want) {
		t.Errorf("sent %q, want %q", sent, want)
	}

	status = http.StatusForbidden
	if err := b.sendVoiceStatus(t.Context(), 20, "x"); !isForbidden(err) {
		t.Errorf("a missing permission isn't recognized: %v", err)
	}
	b.voiceStatuses.refuse(20)
	if !b.voiceStatuses.blocked(20) {
		t.Error("the bot tries again right away without the permission")
	}
}
