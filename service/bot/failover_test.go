package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
	"github.com/gorilla/websocket"

	"github.com/kittybot-org/kittybot/internal/cacheclient"
)

// fakeNode is a Lavalink node that can go offline and come back.
type fakeNode struct {
	t       *testing.T
	name    string
	server  *httptest.Server
	mu      sync.Mutex
	offline bool
	session int
	// conns are the connections by session.
	conns   map[string]*websocket.Conn
	players map[string]map[string]any
	queues  map[string][]lavaqueue.QueueTrack
	// skipped is set when a queue came while nothing played, which starts its first song.
	skipped bool
	plugin  string
	// refuses is a voice session Discord doesn't take anymore.
	refuses string
	// broken fails every change of a player.
	broken bool
	// onVoice runs when a player gets a voice connection.
	onVoice func()
}

func newFakeNode(t *testing.T, name string) *fakeNode {
	n := &fakeNode{t: t, name: name, plugin: lavaQueuePlugin}
	n.reset()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v4/info", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"plugins":[{"name":%q,"version":"1"}]}`, n.plugin)
	})
	mux.HandleFunc("PATCH /v4/sessions/{session}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"resuming":true,"timeout":60}`))
	})
	mux.HandleFunc("PATCH /v4/sessions/{session}/players/{guild}", func(w http.ResponseWriter, r *http.Request) {
		var update map[string]any
		_ = json.NewDecoder(r.Body).Decode(&update)
		guild := r.PathValue("guild")
		if voice, ok := update["voice"].(map[string]any); ok && n.refuses != "" && voice["sessionId"] == n.refuses {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"status":500,"message":"Failed to connect to voice server"}`))
			return
		}
		if n.broken {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"status":500,"message":"broken"}`))
			return
		}
		if update["voice"] != nil && n.onVoice != nil {
			n.onVoice()
		}
		player := n.players[guild]
		if player == nil {
			player = map[string]any{"guildId": guild}
			n.players[guild] = player
		}
		for key, value := range update {
			player[key] = value
		}
		_ = json.NewEncoder(w).Encode(player)
	})
	mux.HandleFunc("DELETE /v4/sessions/{session}/players/{guild}", func(w http.ResponseWriter, r *http.Request) {
		guild := r.PathValue("guild")
		if n.players[guild] != nil {
			// Lavalink tells the session the player is from.
			if conn := n.conns[r.PathValue("session")]; conn != nil {
				_ = conn.WriteMessage(websocket.TextMessage, fmt.Appendf(nil, `{"op":"event","type":"TrackEndEvent","guildId":%q,"track":{"encoded":"song","info":{}},"reason":"cleanup"}`, guild))
				_ = conn.WriteMessage(websocket.TextMessage, fmt.Appendf(nil, `{"op":"event","type":"WebSocketClosedEvent","guildId":%q,"code":1000,"reason":"","byRemote":false}`, guild))
			}
		}
		delete(n.players, guild)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /v4/sessions/{session}/players/{guild}/queue", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"mode": "repeat_queue", "tracks": n.queues[r.PathValue("guild")]})
	})
	mux.HandleFunc("PATCH /v4/sessions/{session}/players/{guild}/queue", func(w http.ResponseWriter, r *http.Request) {
		var update struct {
			Tracks []lavaqueue.QueueTrack `json:"tracks"`
		}
		_ = json.NewDecoder(r.Body).Decode(&update)
		guild := r.PathValue("guild")
		if player := n.players[guild]; player["track"] == nil || player["paused"] == true {
			n.skipped = true
		}
		n.queues[guild] = update.Tracks
		w.WriteHeader(http.StatusNoContent)
	})
	n.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v4/websocket" {
			n.connect(w, r)
			return
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.offline {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { n.down(); n.server.Close() })
	return n
}

func (n *fakeNode) reset() {
	n.players = map[string]map[string]any{}
	n.queues = map[string][]lavaqueue.QueueTrack{}
}

func (n *fakeNode) connect(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.offline {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
	if err != nil {
		return
	}
	n.session++
	session := fmt.Sprintf("%s-%d", n.name, n.session)
	if n.conns == nil {
		n.conns = map[string]*websocket.Conn{}
	}
	n.conns[session] = conn
	_ = conn.WriteMessage(websocket.TextMessage, fmt.Appendf(nil, `{"op":"ready","resumed":false,"sessionId":%q}`, session))
}

// down loses everything, like a restart does.
func (n *fakeNode) down() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.offline = true
	for _, conn := range n.conns {
		_ = conn.Close()
	}
	n.conns = nil
	n.reset()
}

func (n *fakeNode) up() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.offline = false
}

func (n *fakeNode) config() disgolink.NodeConfig {
	return disgolink.NodeConfig{Name: n.name, Address: strings.TrimPrefix(n.server.URL, "http://")}
}

// state is what the node knows about guild 1.
func (n *fakeNode) state() (player map[string]any, queue []string, skipped bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, track := range n.queues["1"] {
		queue = append(queue, track.Encoded)
	}
	if n.players["1"] == nil {
		return nil, queue, n.skipped
	}
	data, _ := json.Marshal(n.players["1"])
	_ = json.Unmarshal(data, &player)
	return player, queue, n.skipped
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// failoverBot plays a song with a queue on the first of the nodes.
func failoverBot(t *testing.T, hold time.Duration, nodes ...*fakeNode) (*Bot, *voiceCalls) {
	cache := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/guilds/1/voice-states/9" {
			_, _ = w.Write([]byte(`{"guild_id":"1","user_id":"9","channel_id":"20","session_id":"s"}`))
			return
		}
		if r.URL.Path == "/api/guilds/1" {
			_, _ = w.Write([]byte(`{"id":"1","name":"guild"}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(cache.Close)
	voice := &voiceCalls{}
	b := &Bot{
		ctx:         t.Context(),
		failover:    failover{grace: 50 * time.Millisecond, hold: hold},
		Discord:     &bot.Client{ApplicationID: 9, Caches: cacheclient.New(cache.URL), Gateway: voice},
		saveSession: func(string, string) error { return nil },
	}
	voice.b = b
	b.Lavalink = disgolink.New(9, disgolink.WithPlugins(nodeWatcher{b}), disgolink.WithListenerFunc(b.OnLavalinkEvent))
	for _, node := range nodes {
		if _, err := b.Lavalink.AddNode(t.Context(), node.config()); err != nil {
			t.Fatal(err)
		}
	}
	for _, node := range nodes {
		eventually(t, node.name+" is ready", func() bool { return b.failover.usable(b.Lavalink.Node(node.name)) })
	}
	player := b.Lavalink.PlayerOnNode(b.Lavalink.Node(nodes[0].name), 1)
	player.Track = &lavalink.Track{Encoded: "song", Info: lavalink.TrackInfo{Length: 300 * lavalink.Second}}
	player.Volume = 70
	player.Paused = true
	player.Voice = lavalink.VoiceState{Token: "t", Endpoint: "e", SessionID: "s", ChannelID: 20}
	b.moved(player, 100*lavalink.Second)
	b.queues.set(1, lavaqueue.Queue{Mode: lavaqueue.QueueTypeRepeatQueue, Tracks: []lavalink.Track{{Encoded: "a"}, {Encoded: "b"}}})
	return b, voice
}

// voiceCalls is Discord. It counts how often the bot left its voice channel, and gives out a new session when it joins.
type voiceCalls struct {
	gateway.Gateway
	b    *Bot
	mu   sync.Mutex
	left int
}

func (v *voiceCalls) Send(ctx context.Context, _ gateway.Opcode, data gateway.MessageData) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	update := data.(gateway.MessageDataVoiceStateUpdate)
	if update.ChannelID == nil {
		v.left++
	}
	if v.b != nil {
		v.b.onOwnVoiceState(ctx, update.GuildID, update.ChannelID, "new")
		if update.ChannelID != nil {
			v.b.Lavalink.OnVoiceServerUpdate(ctx, update.GuildID, "new", "new")
		}
	}
	return nil
}

func expectMoved(t *testing.T, node *fakeNode) {
	t.Helper()
	eventually(t, "the player is on "+node.name, func() bool {
		player, _, _ := node.state()
		return player != nil && player["voice"] != nil && player["paused"] == true
	})
	player, queue, skipped := node.state()
	if track, _ := player["track"].(map[string]any); track["encoded"] != "song" || player["volume"] != 70.0 {
		t.Errorf("player = %v", player)
	}
	if position, _ := player["position"].(float64); position < 100_000 || position > 101_000 {
		t.Errorf("position = %v", player["position"])
	}
	if !slices.Equal(queue, []string{"a", "b"}) || skipped {
		t.Errorf("queue = %v, skipped = %t", queue, skipped)
	}
}

func TestMoveToAnotherNode(t *testing.T) {
	first, second := newFakeNode(t, "first"), newFakeNode(t, "second")
	b, _ := failoverBot(t, time.Minute, first, second)
	old := b.Lavalink.Node("first")

	first.down()
	expectMoved(t, second)
	eventually(t, "the player isn't waiting", func() bool { return !b.Waiting(1) })

	// The first node comes back with a new connection and takes nothing.
	first.up()
	eventually(t, "the first node is back", func() bool {
		node := b.Lavalink.Node("first")
		return node != nil && node != old && b.failover.usable(node)
	})
	if player, _, _ := first.state(); player != nil {
		t.Errorf("the first node has %v", player)
	}
	// And is there when the second one goes.
	second.down()
	expectMoved(t, first)
}

// playOn tells the node about the player the bot has there, with a longer queue than the bot last copied.
func playOn(n *fakeNode) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.players["1"] = map[string]any{"guildId": "1", "track": map[string]any{"encoded": "song"}}
	n.queues["1"] = []lavaqueue.QueueTrack{{Encoded: "a"}, {Encoded: "b"}}
}

// TestMovePlayersOff moves the players of a node that still works.
func TestMovePlayersOff(t *testing.T) {
	first, second := newFakeNode(t, "first"), newFakeNode(t, "second")
	b, voice := failoverBot(t, time.Minute, first, second)
	playOn(first)
	b.queues.set(1, lavaqueue.Queue{Tracks: []lavalink.Track{{Encoded: "old"}}})
	second.onVoice = func() {
		if player, _, _ := first.state(); player != nil {
			t.Error("both nodes have the voice connection")
		}
	}
	old := b.Lavalink.Node("first")

	moved, total, err := b.MoveNodePlayers(old, nil)
	if err != nil || moved != 1 || total != 1 {
		t.Fatalf("moved %d of %d, err = %v", moved, total, err)
	}
	expectMoved(t, second)
	// What the first node says about the player that ended there doesn't count for the moved one.
	time.Sleep(50 * time.Millisecond)
	player := b.Lavalink.ExistingPlayer(1)
	if player.Node != b.Lavalink.Node("second") || player.Track == nil || player.Voice.SessionID != "s" || b.Waiting(1) {
		t.Errorf("player = %+v", player)
	}
	eventually(t, "the first node is back", func() bool {
		node := b.Lavalink.Node("first")
		return node != nil && node != old && b.failover.usable(node)
	})
	if player, _, _ := first.state(); player != nil {
		t.Errorf("the first node has %v", player)
	}
	voice.mu.Lock()
	defer voice.mu.Unlock()
	if voice.left != 0 {
		t.Error("left the voice channel")
	}
}

// TestMovePlayersOffFails has the old node take the player back.
func TestMovePlayersOffFails(t *testing.T) {
	first, second := newFakeNode(t, "first"), newFakeNode(t, "second")
	b, _ := failoverBot(t, time.Minute, first, second)
	playOn(first)
	second.broken = true
	moved, total, err := b.MoveNodePlayers(b.Lavalink.Node("first"), b.Lavalink.Node("second"))
	if err != nil || moved != 0 || total != 1 {
		t.Fatalf("moved %d of %d, err = %v", moved, total, err)
	}
	expectMoved(t, first)
	eventually(t, "the player isn't waiting", func() bool { return !b.Waiting(1) })
}

func TestMovePlayersOffWithoutATarget(t *testing.T) {
	first, second := newFakeNode(t, "first"), newFakeNode(t, "second")
	b, _ := failoverBot(t, time.Minute, first, second)
	playOn(first)
	from, to := b.Lavalink.Node("first"), b.Lavalink.Node("second")
	second.down()
	eventually(t, "the second node is gone", func() bool { return !b.failover.usable(to) })
	for _, target := range []*disgolink.Node{nil, from, to} {
		if _, _, err := b.MoveNodePlayers(from, target); err == nil {
			t.Error("moved without another node")
		}
	}
	if player := b.Lavalink.ExistingPlayer(1); player.Node != from || !b.failover.usable(from) || b.Waiting(1) {
		t.Errorf("player = %+v", player)
	}
}

func TestWaitForANode(t *testing.T) {
	first, second := newFakeNode(t, "first"), newFakeNode(t, "second")
	b, _ := failoverBot(t, time.Minute, first)
	first.down()
	eventually(t, "the player waits", func() bool { return b.Waiting(1) })
	if position := b.SongPosition(b.Lavalink.ExistingPlayer(1)); position < 100*lavalink.Second || position > 101*lavalink.Second {
		t.Errorf("the song went on to %s without a node", position)
	}
	if _, err := b.Lavalink.AddNode(t.Context(), second.config()); err != nil {
		t.Fatal(err)
	}
	expectMoved(t, second)
	eventually(t, "the player isn't waiting", func() bool { return !b.Waiting(1) })
}

// TestMoveWithAnOldVoiceConnection moves a player whose voice session ended, so the bot has to join again for it.
func TestMoveWithAnOldVoiceConnection(t *testing.T) {
	first, second := newFakeNode(t, "first"), newFakeNode(t, "second")
	second.refuses = "s"
	b, voice := failoverBot(t, time.Minute, first, second)
	before := b.Lavalink.ExistingPlayer(1)
	first.down()
	expectMoved(t, second)
	player, _, _ := second.state()
	if session := player["voice"].(map[string]any)["sessionId"]; session != "new" || b.Lavalink.ExistingPlayer(1) != before {
		t.Errorf("session = %v, same player = %t", session, b.Lavalink.ExistingPlayer(1) == before)
	}
	voice.mu.Lock()
	defer voice.mu.Unlock()
	if voice.left != 1 {
		t.Errorf("left %d times", voice.left)
	}
}

func TestNodeComesBack(t *testing.T) {
	first := newFakeNode(t, "first")
	b, voice := failoverBot(t, time.Minute, first)
	first.down()
	eventually(t, "the player waits", func() bool { return b.Waiting(1) })
	first.up()
	expectMoved(t, first)
	eventually(t, "the player isn't waiting", func() bool { return !b.Waiting(1) })
	voice.mu.Lock()
	defer voice.mu.Unlock()
	if voice.left != 0 {
		t.Error("left the voice channel")
	}
}

func TestGiveUpWithoutANode(t *testing.T) {
	first := newFakeNode(t, "first")
	b, voice := failoverBot(t, 100*time.Millisecond, first)
	first.down()
	eventually(t, "the player is gone", func() bool { return b.Lavalink.ExistingPlayer(1) == nil })
	eventually(t, "the bot left", func() bool {
		voice.mu.Lock()
		defer voice.mu.Unlock()
		return voice.left == 1
	})
	first.up()
	eventually(t, "the node is back", func() bool { return b.failover.usable(b.Lavalink.Node("first")) })
	if player, _, _ := first.state(); player != nil {
		t.Errorf("the node got %v", player)
	}
}

func TestNodeWithoutLavaQueue(t *testing.T) {
	first, second := newFakeNode(t, "first"), newFakeNode(t, "second")
	b, _ := failoverBot(t, time.Minute, first)
	second.plugin = "something-else"
	if _, err := b.Lavalink.AddNode(t.Context(), second.config()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the node is gone", func() bool { return b.Lavalink.Node("second") == nil })
}

// TestLeaveAloneAfterRestart starts a bot that already is alone in a voice channel.
func TestLeaveAloneAfterRestart(t *testing.T) {
	cache := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const state = `{"guild_id":"1","user_id":"9","channel_id":"20","session_id":"s"}`
		switch r.URL.Path {
		case "/api/users/9/voice-states":
			_, _ = w.Write([]byte("[" + state + "]"))
		case "/api/guilds/1/voice-states/9":
			_, _ = w.Write([]byte(state))
		case "/api/guilds/1/channels/20/voice-members":
			_, _ = w.Write([]byte(`[{"member":{"user":{"id":"9","bot":true}}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer cache.Close()
	voice := &voiceCalls{}
	b := &Bot{
		ctx:             t.Context(),
		aloneLeaveAfter: 20 * time.Millisecond,
		Lavalink:        disgolink.New(snowflake.ID(9)),
		Discord:         &bot.Client{ApplicationID: 9, Caches: cacheclient.New(cache.URL), Gateway: voice},
	}
	b.checkAloneEverywhere()
	eventually(t, "the bot left", func() bool {
		voice.mu.Lock()
		defer voice.mu.Unlock()
		return voice.left == 1
	})
}
