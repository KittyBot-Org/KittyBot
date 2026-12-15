package bot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/gorilla/websocket"
)

// fakeQueue is a Lavalink node with the LavaQueue routes the plugin really has, so a wrong address fails.
type fakeQueue struct {
	mu     sync.Mutex
	tracks []lavalink.Track
	// voices are the voice connections the players got.
	voices []lavalink.VoiceState
	// seeks are the positions the players were moved to.
	seeks []lavalink.Duration
	// ended counts how often the playing track was ended.
	ended int
}

func (f *fakeQueue) encoded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	encoded := make([]string, len(f.tracks))
	for i, track := range f.tracks {
		encoded[i] = track.Encoded
	}
	return encoded
}

func newFakeQueue(t *testing.T, encoded ...string) (*fakeQueue, *disgolink.Node) {
	t.Helper()
	f := &fakeQueue{}
	for _, track := range encoded {
		f.tracks = append(f.tracks, lavalink.Track{Encoded: track, UserData: lavalink.RawData(`{"requester":"7"}`)})
	}
	const queue = "/v4/sessions/session/players/1/queue"
	// filters are the player's, which it keeps until they are changed.
	filters := "{}"
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+queue, func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "normal", "tracks": f.tracks})
	})
	mux.HandleFunc("PATCH "+queue, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tracks []lavalink.Track `json:"tracks"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode queue update: %v", err)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.tracks = body.Tracks
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST "+queue+"/next", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.tracks) == 0 {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":404,"message":"No next track found"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(f.tracks[0])
		f.tracks = f.tracks[1:]
	})
	mux.HandleFunc("DELETE "+queue+"/{index}", func(_ http.ResponseWriter, r *http.Request) {
		index, _ := strconv.Atoi(r.PathValue("index"))
		f.mu.Lock()
		defer f.mu.Unlock()
		f.tracks = slices.Delete(f.tracks, index, index+1)
	})
	mux.HandleFunc("GET /v4/sessions/session/players", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"guildId":"1","track":{"encoded":"new"},"volume":50,"paused":true,"voice":{"token":"t","endpoint":"e","sessionId":"s","channelId":"20"}}]`))
	})
	mux.HandleFunc("PATCH /v4/sessions/session/players/1", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Voice    lavalink.VoiceState        `json:"voice"`
			Track    map[string]json.RawMessage `json:"track"`
			Paused   *bool                      `json:"paused"`
			Filters  json.RawMessage            `json:"filters"`
			Position *lavalink.Duration         `json:"position"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		if string(body.Track["encoded"]) == "null" && body.Paused != nil && !*body.Paused {
			f.ended++
		}
		f.voices = append(f.voices, body.Voice)
		if body.Position != nil {
			f.seeks = append(f.seeks, *body.Position)
		}
		if body.Filters != nil {
			filters = string(body.Filters)
		}
		_, _ = w.Write([]byte(`{"guildId":"1","filters":` + filters + `}`))
	})
	mux.HandleFunc("/v4/websocket", func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"op":"ready","resumed":false,"sessionId":"session"}`))
		_, _, _ = conn.ReadMessage()
	})
	server := httptest.NewServer(mux)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	node, err := disgolink.New(1).AddNode(ctx, disgolink.NodeConfig{Name: "test", Address: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		node.Close()
		server.CloseClientConnections()
		server.Close()
	})
	for node.SessionID() == "" {
		select {
		case <-ctx.Done():
			t.Fatal("the node never got ready")
		case <-time.After(time.Millisecond):
		}
	}
	return f, node
}

func TestRemoveQueueTrack(t *testing.T) {
	f, node := newFakeQueue(t, "a", "b", "c")
	if err := RemoveQueueTrack(context.Background(), node, 1, 1); err != nil {
		t.Fatal(err)
	}
	if got := f.encoded(); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("queue = %v", got)
	}
	for _, index := range []int{-1, 2} {
		if err := RemoveQueueTrack(context.Background(), node, 1, index); !IsNotFound(err) {
			t.Errorf("removing index %d = %v, want not found", index, err)
		}
	}
}

func TestRemoveQueueTracks(t *testing.T) {
	f, node := newFakeQueue(t, "a", "b", "c", "d")
	message, err := (&Bot{}).removeQueueTracks(context.Background(), node, 1, []int{0, 2, 2, 9})
	if err != nil {
		t.Fatal(err)
	}
	if message != "Removed 2 songs from the queue" {
		t.Errorf("message = %q", message)
	}
	if got := f.encoded(); !slices.Equal(got, []string{"b", "d"}) {
		t.Errorf("queue = %v", got)
	}
	if _, err = (&Bot{}).removeQueueTracks(context.Background(), node, 1, []int{9}); err == nil {
		t.Error("removing only songs that left the queue should fail")
	}
}

func TestShuffleQueue(t *testing.T) {
	tracks := strings.Split("abcdefghijklmnopqrstuvwxyz", "")
	f, node := newFakeQueue(t, tracks...)
	if err := ShuffleQueue(context.Background(), node, 1); err != nil {
		t.Fatal(err)
	}
	got := f.encoded()
	if slices.Equal(got, tracks) {
		t.Error("the queue kept its order")
	}
	if slices.Sort(got); !slices.Equal(got, tracks) {
		t.Errorf("shuffling changed the songs: %v", got)
	}
	if Requester(f.tracks[0]) != 7 {
		t.Error("shuffling lost who requested the songs")
	}
}

func TestSkipTrack(t *testing.T) {
	queue, node := newFakeQueue(t, "next")
	player := node.Client.PlayerOnNode(node, 1)
	player.Track = &lavalink.Track{Encoded: "playing"}

	track, err := SkipTrack(t.Context(), player)
	if err != nil || track == nil || track.Encoded != "next" || queue.ended != 0 {
		t.Fatalf("with a queue: track = %v, err = %v, ended = %d", track, err, queue.ended)
	}
	track, err = SkipTrack(t.Context(), player)
	if err != nil || track != nil || queue.ended != 1 || player.Track != nil {
		t.Fatalf("last song: track = %v, err = %v, ended = %d, playing = %v", track, err, queue.ended, player.Track)
	}
	if _, err = SkipTrack(t.Context(), player); !IsNotFound(err) || queue.ended != 1 {
		t.Fatalf("nothing playing: err = %v, ended = %d", err, queue.ended)
	}
}
