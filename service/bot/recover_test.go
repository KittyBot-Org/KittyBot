package bot

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/cacheclient"
)

// fakeVoice is Discord: joining a channel answers with a new voice session.
type fakeVoice struct {
	gateway.Gateway
	b     *Bot
	joins []snowflake.ID
	in    atomic.Bool
}

func (f *fakeVoice) Send(ctx context.Context, _ gateway.Opcode, data gateway.MessageData) error {
	update := data.(gateway.MessageDataVoiceStateUpdate)
	f.joins = append(f.joins, *update.ChannelID)
	f.in.Store(true)
	f.b.Lavalink.OnVoiceStateUpdate(ctx, update.GuildID, update.ChannelID, "new")
	f.b.Lavalink.OnVoiceServerUpdate(ctx, update.GuildID, "new", "new")
	return nil
}

func TestRecoverVoice(t *testing.T) {
	const guildID, channelID = snowflake.ID(1), snowflake.ID(20)
	song := &lavalink.Track{Encoded: "a"}
	tests := []struct {
		name    string
		inVoice bool
		known   bool
		track   *lavalink.Track
		rejoins bool
	}{
		{"removed by a gateway restart", false, true, song, true},
		{"still in the channel", true, true, song, false},
		{"the gateway is still starting", false, false, song, false},
		{"nothing plays", false, true, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			queue, node := newFakeQueue(t)
			discordVoice := &fakeVoice{}
			discordVoice.in.Store(tt.inVoice)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/api/guilds/1" && tt.known:
					_, _ = w.Write([]byte(`{"id":"1","name":"guild"}`))
				case r.URL.Path == "/api/guilds/1/voice-states/9" && discordVoice.in.Load():
					_, _ = w.Write([]byte(`{"guild_id":"1","user_id":"9","channel_id":"20","session_id":"s"}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			b := &Bot{
				ctx:      t.Context(),
				Lavalink: node.Client,
				Discord:  &bot.Client{ApplicationID: 9, Caches: cacheclient.New(server.URL), Gateway: discordVoice},
			}
			discordVoice.b = b
			player := b.Lavalink.PlayerOnNode(node, guildID)
			player.Track = tt.track
			player.Voice = lavalink.VoiceState{Token: "old", Endpoint: "old", SessionID: "old", ChannelID: channelID}

			b.recoverVoice(guildID)
			if rejoined := slices.Equal(discordVoice.joins, []snowflake.ID{channelID}); rejoined != tt.rejoins {
				t.Fatalf("joins = %v, want rejoin %t", discordVoice.joins, tt.rejoins)
			}
			queue.mu.Lock()
			defer queue.mu.Unlock()
			want := []lavalink.VoiceState(nil)
			if tt.rejoins {
				// Only the complete new connection, never the new session with the old token.
				want = []lavalink.VoiceState{{Token: "new", Endpoint: "new", SessionID: "new", ChannelID: channelID}}
			}
			if !slices.Equal(queue.voices, want) {
				t.Errorf("lavalink got %v, want %v", queue.voices, want)
			}
		})
	}
}

// TestRestoreLavalinkPlayers reconnects to a session where guild 1's player went on and guild 2's ended meanwhile.
func TestRestoreLavalinkPlayers(t *testing.T) {
	_, node := newFakeQueue(t)
	cache := httptest.NewServer(http.NotFoundHandler())
	defer cache.Close()
	b := &Bot{
		ctx:      t.Context(),
		Lavalink: node.Client,
		Discord:  &bot.Client{ApplicationID: 9, Caches: cacheclient.New(cache.URL)},
	}
	b.Lavalink.PlayerOnNode(node, 1).Track = &lavalink.Track{Encoded: "old"}
	b.Lavalink.PlayerOnNode(node, 2).Track = &lavalink.Track{Encoded: "ended"}
	b.Lavalink.PlayerOnNode(node, 3)

	b.restoreLavalinkPlayers(t.Context(), node, slog.Default())

	player := b.Lavalink.ExistingPlayer(1)
	if player == nil || player.Track == nil || player.Track.Encoded != "new" || player.Volume != 50 || !player.Paused || player.Voice.ChannelID != 20 {
		t.Errorf("player 1 = %+v", player)
	}
	if b.Lavalink.ExistingPlayer(2) != nil {
		t.Error("kept a player that ended")
	}
	if b.Lavalink.ExistingPlayer(3) == nil {
		t.Error("forgot a player that is about to start")
	}
}
