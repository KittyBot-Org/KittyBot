package gateway

import (
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/logwebhook"
)

type sink chan logwebhook.Event

func (s sink) Log(event logwebhook.Event) { s <- event }

func (s sink) next(t *testing.T) logwebhook.Event {
	t.Helper()
	select {
	case event := <-s:
		return event
	case <-time.After(time.Second):
		t.Fatal("nothing was logged")
		return logwebhook.Event{}
	}
}

func (s sink) none(t *testing.T) {
	t.Helper()
	select {
	case event := <-s:
		t.Fatalf("logged %q, want nothing", event.Title)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestLogEvent(t *testing.T) {
	events := make(sink, 10)
	g := &Gateway{cache: NewCache(), eventLog: &eventLog{log: events, loading: map[int]map[snowflake.ID]struct{}{}}}
	// handle forwards an event the way forwardRaw does: the log looks before the cache remembers.
	handle := func(event gateway.EventData) {
		g.logEvent(0, event)
		g.cache.Handle(event)
	}
	guildCreate := func(id snowflake.ID, name string) gateway.EventGuildCreate {
		var e gateway.EventGuildCreate
		e.ID = id
		e.Name = name
		e.MemberCount = 5
		return e
	}

	handle(gateway.EventReady{Guilds: []discord.UnavailableGuild{{ID: 1}, {ID: 2}}})
	if got := events.next(t); got.Title != "Shard ready" {
		t.Fatalf("got %q, want Shard ready", got.Title)
	}

	// The guilds READY listed load, which isn't joining them.
	handle(guildCreate(1, "one"))
	handle(guildCreate(2, "two"))
	events.none(t)

	handle(guildCreate(3, "three_new"))
	join := events.next(t)
	if join.Title != "Guild join" || join.Description != `Joined **three\_new** (`+"`3`)" {
		t.Fatalf("got %q %q", join.Title, join.Description)
	}
	if count := join.Fields[len(join.Fields)-1].Value; count != "3" {
		t.Errorf("guild count %s, want 3", count)
	}

	// An outage and the guild coming back are no leave and join.
	handle(gateway.EventGuildDelete{UnavailableGuild: discord.UnavailableGuild{ID: 2, Unavailable: true}})
	handle(guildCreate(2, "two"))
	events.none(t)

	handle(gateway.EventGuildDelete{UnavailableGuild: discord.UnavailableGuild{ID: 1}})
	leave := events.next(t)
	if leave.Title != "Guild leave" || leave.Description != "Left **one** (`1`)" || leave.Fields[0].Value != "2" {
		t.Fatalf("got %q %q %v", leave.Title, leave.Description, leave.Fields)
	}
}
