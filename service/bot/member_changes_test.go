package bot

import (
	"encoding/json/v2"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/ttlcache"
)

func TestMemberChanges(t *testing.T) {
	const guild, user, other = snowflake.ID(10), snowflake.ID(1), snowflake.ID(2)
	b := &Bot{remoteMembers: ttlcache.New[remoteMemberKey, remoteMember](time.Hour)}
	remember := func() {
		for _, id := range []snowflake.ID{user, other} {
			_, _ = b.remoteMembers.Get(remoteMemberKey{guild, id}, func() (remoteMember, error) {
				return remoteMember{roleIDs: []snowflake.ID{5, 6}}, nil
			})
		}
	}
	// forgotten is whether the bot asks Discord about the member again.
	forgotten := func(id snowflake.ID) bool {
		asked := false
		_, _ = b.remoteMembers.Get(remoteMemberKey{guild, id}, func() (remoteMember, error) {
			asked = true
			return remoteMember{roleIDs: []snowflake.ID{5, 6}}, nil
		})
		return asked
	}
	voice := func(roles ...snowflake.ID) *events.GuildVoiceStateUpdate {
		return &events.GuildVoiceStateUpdate{GenericGuildVoiceState: &events.GenericGuildVoiceState{
			VoiceState: discord.VoiceState{GuildID: guild, UserID: user},
			Member:     discord.Member{RoleIDs: roles},
		}}
	}
	role := &events.GenericRole{GuildID: guild, RoleID: 5}
	otherGuild := &events.GenericRole{GuildID: guild + 1, RoleID: 5}

	button := func(roles string) *events.InteractionCreate {
		var interaction discord.Interaction
		err := json.Unmarshal([]byte(`{"id":"7","application_id":"9","type":3,"token":"t","version":1,"guild_id":"10",
			"channel":{"id":"20","type":0},"member":{"user":{"id":"1","username":"a"},"roles":[`+roles+`],"permissions":"8"},
			"message":{"id":"8","channel_id":"20","author":{"id":"9","username":"b"}},"data":{"custom_id":"x","component_type":2}}`), &interaction, discord.UnmarshalOptions)
		if err != nil {
			t.Fatal(err)
		}
		return &events.InteractionCreate{Interaction: interaction}
	}

	tests := []struct {
		name  string
		event any
		user  bool
		other bool
	}{
		{"member updated", &events.GuildMemberUpdate{GenericGuildMember: &events.GenericGuildMember{GuildID: guild, Member: discord.Member{User: discord.User{ID: user}}}}, true, false},
		{"muted with the same roles", voice(6, 5), false, false},
		{"joined voice with other roles", voice(5), true, false},
		{"role edited", &events.RoleUpdate{GenericRole: role}, true, true},
		{"role of another guild deleted", &events.RoleDelete{GenericRole: otherGuild}, false, false},
	}
	for _, test := range tests {
		remember()
		switch e := test.event.(type) {
		case *events.GuildMemberUpdate:
			b.onMemberChange(e)
		case *events.GuildVoiceStateUpdate:
			b.onMemberChange(e)
		case *events.InteractionCreate:
			b.onMemberChange(e)
		case *events.RoleUpdate:
			b.onMemberChange(e)
		case *events.RoleDelete:
			b.onMemberChange(e)
		}
		if got := forgotten(user); got != test.user {
			t.Errorf("%s: forgot the member = %t, want %t", test.name, got, test.user)
		}
		if got := forgotten(other); got != test.other {
			t.Errorf("%s: forgot someone else = %t, want %t", test.name, got, test.other)
		}
	}

	// A button press brings the current roles and permissions along, so there is nothing to ask.
	remember()
	b.onMemberChange(button(`"6"`))
	if forgotten(user) {
		t.Error("asked about a member who just pressed a button")
	}
	now, _ := b.remoteMembers.Get(remoteMemberKey{guild, user}, nil)
	if !sameRoles(now.roleIDs, []snowflake.ID{6}) || !now.permissions.Has(discord.PermissionAdministrator) {
		t.Errorf("after a button press the member is %+v", now)
	}
}
