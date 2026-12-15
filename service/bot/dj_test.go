package bot

import (
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/cacheclient"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

const djRole = snowflake.ID(42)

func listener(id snowflake.ID, bot bool, permissions discord.Permissions, roles ...snowflake.ID) cacheclient.VoiceMember {
	return cacheclient.VoiceMember{
		Member:      discord.Member{User: discord.User{ID: id, Bot: bot}, RoleIDs: roles},
		Permissions: permissions,
	}
}

func TestIsDJMember(t *testing.T) {
	tests := []struct {
		name        string
		djRoleID    int64
		roles       []snowflake.ID
		permissions discord.Permissions
		want        bool
	}{
		{"no dj role", -1, []snowflake.ID{djRole}, discord.PermissionAdministrator, false},
		{"has the role", int64(djRole), []snowflake.ID{1, djRole}, 0, true},
		{"administrator", int64(djRole), nil, discord.PermissionAdministrator, true},
		{"manage server isn't enough", int64(djRole), nil, discord.PermissionManageGuild, false},
		{"other roles", int64(djRole), []snowflake.ID{1, 2}, 0, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := IsDJMember(test.djRoleID, test.roles, test.permissions); got != test.want {
				t.Fatalf("IsDJMember = %t, want %t", got, test.want)
			}
		})
	}
}

func TestDJModeApplies(t *testing.T) {
	on := dbsqlc.Guild{DjRoleID: int64(djRole), DjModeEnabled: true}
	off := dbsqlc.Guild{DjRoleID: int64(djRole), DjModeEnabled: false}
	noRole := dbsqlc.Guild{DjRoleID: -1, DjModeEnabled: true}
	dj := listener(1, false, 0, djRole)
	admin := listener(2, false, discord.PermissionAdministrator)
	member := listener(3, false, 0)
	// Bots don't count as DJs, like the bot itself with administrator.
	botWithRole := listener(4, true, discord.PermissionAdministrator, djRole)

	tests := []struct {
		name      string
		settings  dbsqlc.Guild
		listeners []cacheclient.VoiceMember
		want      bool
	}{
		{"dj listens", on, []cacheclient.VoiceMember{member, dj}, true},
		{"admin listens", on, []cacheclient.VoiceMember{admin}, true},
		{"no dj listens", on, []cacheclient.VoiceMember{member}, false},
		{"nobody listens", on, nil, false},
		{"only a bot with the role", on, []cacheclient.VoiceMember{botWithRole, member}, false},
		{"dj mode off", off, []cacheclient.VoiceMember{dj}, false},
		{"no dj role", noRole, []cacheclient.VoiceMember{dj, admin}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := djModeApplies(test.settings, test.listeners); got != test.want {
				t.Fatalf("djModeApplies = %t, want %t", got, test.want)
			}
		})
	}
}

func TestRelocate(t *testing.T) {
	queue := []string{"a", "b", "c", "b"}
	if got := relocate(queue, 3, "b"); got != 3 {
		t.Fatalf("still there: got %d", got)
	}
	if got := relocate(queue, 0, "c"); got != 2 {
		t.Fatalf("moved: got %d", got)
	}
	if got := relocate(queue, 9, "a"); got != 0 {
		t.Fatalf("out of range: got %d", got)
	}
	if got := relocate(queue, 1, "x"); got != -1 {
		t.Fatalf("gone: got %d", got)
	}
}

func testProposal(guildID snowflake.ID, userID snowflake.ID, key string) proposal {
	return proposal{
		Proposal: botwire.Proposal{UserID: userID, Action: botwire.ActionNext, Description: "skip " + key},
		GuildID:  guildID,
		key:      key,
	}
}

func TestProposalStoreDedup(t *testing.T) {
	var store proposalStore
	now := time.Now()

	first, created, err := store.add(testProposal(1, 10, "skip"), now)
	if err != nil || !created || first.ID == "" {
		t.Fatalf("first add = %#v, %t, %v", first, created, err)
	}
	if !first.ExpiresAt.Equal(now.Add(proposalTTL)) {
		t.Fatalf("expires at %s", first.ExpiresAt)
	}
	// Someone else proposing the same gets the waiting one.
	same, created, err := store.add(testProposal(1, 11, "skip"), now.Add(time.Second))
	if err != nil || created || same.ID != first.ID {
		t.Fatalf("duplicate add = %#v, %t, %v", same, created, err)
	}
	// The same in another guild is its own.
	if _, created, _ = store.add(testProposal(2, 10, "skip"), now); !created {
		t.Fatal("expected a proposal in another guild")
	}
	if _, created, _ = store.add(testProposal(1, 10, "pause"), now); !created {
		t.Fatal("expected a different proposal")
	}
	if list := store.list(1, now); len(list) != 2 {
		t.Fatalf("list = %d proposals", len(list))
	}
	// Once the first expired, the same can be proposed again.
	again, created, _ := store.add(testProposal(1, 10, "skip"), now.Add(proposalTTL))
	if !created || again.ID == first.ID {
		t.Fatalf("expected a new proposal after expiry, got %#v, %t", again, created)
	}
}

func TestProposalStoreLimit(t *testing.T) {
	var store proposalStore
	now := time.Now()
	for i := range maxProposals {
		if _, _, err := store.add(testProposal(1, 10, string(rune('a'+i))), now); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := store.add(testProposal(1, 10, "one too many"), now); err != errTooManyProposals {
		t.Fatalf("err = %v, want too many", err)
	}
	// Expired ones don't count.
	if _, created, err := store.add(testProposal(1, 10, "later"), now.Add(proposalTTL)); err != nil || !created {
		t.Fatalf("after expiry = %t, %v", created, err)
	}
}

func TestProposalStoreTake(t *testing.T) {
	var store proposalStore
	now := time.Now()
	p, _, _ := store.add(testProposal(1, 10, "skip"), now)

	if _, ok := store.take(2, p.ID, now); ok {
		t.Fatal("took a proposal of another guild")
	}
	if _, ok := store.take(1, p.ID, now.Add(proposalTTL)); ok {
		t.Fatal("took an expired proposal")
	}
	taken, ok := store.take(1, p.ID, now)
	if !ok || taken.ID != p.ID {
		t.Fatalf("take = %#v, %t", taken, ok)
	}
	if _, ok = store.take(1, p.ID, now); ok {
		t.Fatal("took a proposal twice")
	}
	if list := store.list(1, now); len(list) != 0 {
		t.Fatalf("list after take = %#v", list)
	}
}

func TestProposalStoreSweep(t *testing.T) {
	var store proposalStore
	now := time.Now()
	old, _, _ := store.add(testProposal(1, 10, "old"), now)
	fresh, _, _ := store.add(testProposal(1, 10, "fresh"), now.Add(time.Minute))
	gone, _, _ := store.add(testProposal(2, 10, "gone"), now.Add(time.Minute))
	store.setMessage(1, old.ID, 100, 200)

	expired, orphaned := store.sweep(now.Add(proposalTTL), func(guildID snowflake.ID) bool { return guildID == 1 })
	if len(expired) != 1 || expired[0].ID != old.ID || expired[0].MessageID != 200 {
		t.Fatalf("expired = %#v", expired)
	}
	if len(orphaned) != 1 || orphaned[0].ID != gone.ID {
		t.Fatalf("orphaned = %#v", orphaned)
	}
	if list := store.list(1, now.Add(proposalTTL)); len(list) != 1 || list[0].ID != fresh.ID {
		t.Fatalf("left = %#v", list)
	}

	dropped := store.drop(1)
	if len(dropped) != 1 || dropped[0].ID != fresh.ID {
		t.Fatalf("dropped = %#v", dropped)
	}
	if list := store.list(1, now); len(list) != 0 {
		t.Fatalf("list after drop = %#v", list)
	}
}
