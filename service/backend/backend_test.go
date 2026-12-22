package backend

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
	"github.com/nats-io/nats.go"

	"github.com/kittybot-org/kittybot/internal/ttlcache"
)

func TestAccessFor(t *testing.T) {
	tests := []struct {
		name  string
		guild discord.OAuth2Guild
		dev   bool
		want  access
	}{
		{name: "member", guild: discord.OAuth2Guild{Permissions: discord.PermissionSendMessages}, want: accessMember},
		{name: "kick", guild: discord.OAuth2Guild{Permissions: discord.PermissionKickMembers}, want: accessModerator},
		{name: "timeout", guild: discord.OAuth2Guild{Permissions: discord.PermissionModerateMembers}, want: accessModerator},
		{name: "manage server", guild: discord.OAuth2Guild{Permissions: discord.PermissionManageGuild}, want: accessAdmin},
		{name: "administrator", guild: discord.OAuth2Guild{Permissions: discord.PermissionAdministrator}, want: accessAdmin},
		{name: "owner", guild: discord.OAuth2Guild{Owner: true}, want: accessAdmin},
		{name: "dev", guild: discord.OAuth2Guild{}, dev: true, want: accessAdmin},
	}
	for _, test := range tests {
		if got := accessFor(test.guild, test.dev); got != test.want {
			t.Errorf("%s: accessFor = %s, want %s", test.name, got, test.want)
		}
	}
	// Devs see everything on the website, but Discord doesn't let them add the bot everywhere.
	if canInvite(discord.OAuth2Guild{Permissions: discord.PermissionKickMembers}) || !canInvite(discord.OAuth2Guild{Permissions: discord.PermissionManageGuild}) {
		t.Error("canInvite doesn't go by Manage Server")
	}
}

func TestSafeRedirect(t *testing.T) {
	tests := map[string]string{
		"/guilds/1/player":     "/guilds/1/player",
		"/":                    "/",
		"":                     "/guilds",
		"https://evil.example": "/guilds",
		"//evil.example":       "/guilds",
		"/\\evil.example":      "/guilds",
		"javascript:alert(1)":  "/guilds",
	}
	for target, want := range tests {
		if got := safeRedirect(target); got != want {
			t.Errorf("safeRedirect(%q) = %q, want %q", target, got, want)
		}
	}
}

func TestSnowflakeJSON(t *testing.T) {
	var body struct {
		A Snowflake `json:"a"`
		B Snowflake `json:"b"`
		C Snowflake `json:"c"`
		D Snowflake `json:"d"`
	}
	if err := json.Unmarshal([]byte(`{"a":"608506410803658753","b":608506410803658753,"c":null,"d":"-1"}`), &body); err != nil {
		t.Fatal(err)
	}
	if body.A != 608506410803658753 || body.B != 608506410803658753 || body.C != 0 || body.D != 0 {
		t.Fatalf("decoded %+v", body)
	}
	out, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"a":"608506410803658753","b":"608506410803658753","c":null,"d":null}`; string(out) != want {
		t.Fatalf("encoded %s, want %s", out, want)
	}
	if dbID(0) != -1 || storedID(-1) != 0 || storedID(5) != 5 {
		t.Fatal("unset ids don't round trip through the database")
	}
}

func TestSameOrigin(t *testing.T) {
	s := &Server{Config: Config{Backend: BackendConfig{PublicURL: "https://kittybot.de"}}}
	handler := s.sameOrigin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	tests := []struct {
		method string
		path   string
		origin string
		want   int
	}{
		{method: http.MethodGet, path: "/api/me", origin: "https://evil.example", want: http.StatusNoContent},
		{method: http.MethodPost, path: "/api/guilds/1/player/pause", origin: "https://kittybot.de", want: http.StatusNoContent},
		{method: http.MethodPost, path: "/api/guilds/1/player/pause", origin: "", want: http.StatusNoContent},
		{method: http.MethodPost, path: "/api/guilds/1/player/pause", origin: "https://evil.example", want: http.StatusForbidden},
		{method: http.MethodDelete, path: "/api/guilds/1/tags/1", origin: "null", want: http.StatusForbidden},
		{method: http.MethodPost, path: "/webhooks/votes/top_gg", origin: "https://top.gg", want: http.StatusNoContent},
	}
	for _, test := range tests {
		r := httptest.NewRequest(test.method, "https://kittybot.de"+test.path, nil)
		if test.origin != "" {
			r.Header.Set("Origin", test.origin)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != test.want {
			t.Errorf("%s %s from %q = %d, want %d", test.method, test.path, test.origin, w.Code, test.want)
		}
	}
}

func TestFlattenCommand(t *testing.T) {
	base := command{Name: "music", Category: "Music", Kind: "slash"}
	entries := flattenCommand(base, []rawOption{
		{Name: "play", Description: "Plays a song", Type: discord.ApplicationCommandOptionTypeSubCommand, Options: []rawOption{
			{Name: "query", Description: "What to play", Type: discord.ApplicationCommandOptionTypeString, Required: true},
		}},
		{Name: "queue", Type: discord.ApplicationCommandOptionTypeSubCommandGroup, Options: []rawOption{
			{Name: "clear", Description: "Clears the queue", Type: discord.ApplicationCommandOptionTypeSubCommand},
		}},
	})
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2: %+v", len(entries), entries)
	}
	if entries[0].Name != "music play" || len(entries[0].Options) != 1 || !entries[0].Options[0].Required {
		t.Errorf("first entry = %+v", entries[0])
	}
	if entries[1].Name != "music queue clear" || entries[1].Category != "Music" {
		t.Errorf("second entry = %+v", entries[1])
	}

	plain := flattenCommand(command{Name: "ping"}, nil)
	if len(plain) != 1 || plain[0].Name != "ping" || plain[0].Options == nil {
		t.Errorf("plain command = %+v", plain)
	}
}

func TestVoteUserID(t *testing.T) {
	for raw, want := range map[string]uint64{`"123456789012345678"`: 123456789012345678, `123456789012345678`: 123456789012345678} {
		id, err := voteUserID(jsontext.Value(raw))
		if err != nil || uint64(id) != want {
			t.Errorf("voteUserID(%s) = %v, %v", raw, id, err)
		}
	}
	for _, raw := range []string{``, `null`, `"abc"`} {
		if _, err := voteUserID(jsontext.Value(raw)); err == nil {
			t.Errorf("voteUserID(%s) didn't fail", raw)
		}
	}
}

func TestMemberChangedForgetsLogins(t *testing.T) {
	s := &Server{logins: ttlcache.New[string, login](time.Hour)}
	asked := func() string {
		names := ""
		for name, userID := range map[string]snowflake.ID{"a": 1, "b": 2} {
			_, _ = s.logins.Get(name, func() (login, error) {
				names += name
				return login{User: discord.User{ID: userID}, Guilds: []discord.OAuth2Guild{{ID: 10}}}, nil
			})
		}
		return names
	}
	asked()
	s.onMemberChanged(&nats.Msg{Data: []byte(`{"guild_id":"10","user_id":"2"}`)})
	if got := asked(); got != "b" {
		t.Errorf("asked again about %q after b changed", got)
	}
	s.onMemberChanged(&nats.Msg{Data: []byte(`{"guild_id":"11","user_id":"0"}`)})
	if got := asked(); got != "" {
		t.Errorf("asked again about %q after another guild changed", got)
	}
	s.onMemberChanged(&nats.Msg{Data: []byte(`{"guild_id":"10","user_id":"0"}`)})
	if got := asked(); len(got) != 2 {
		t.Errorf("asked again about %q after the guild changed", got)
	}
}
