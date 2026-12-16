package bot

import (
	"slices"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

// onMemberChange drops what the bot and the website remember about members whose roles or permissions may have changed.
// Discord only sends member updates with the Server Members intent, but many other events bring the member along. Otherwise
// what they remember runs out by itself, see remoteMemberStale.
func (b *Bot) onMemberChange(event bot.Event) {
	switch e := event.(type) {
	case *events.InteractionCreate:
		// Every command and button comes with the member as they are now. Its permissions are those in the channel, but
		// admins have them everywhere, and nothing else matters here.
		member, guildID := e.Member(), e.GuildID()
		if member == nil || guildID == nil {
			return
		}
		now := remoteMember{roleIDs: member.RoleIDs, permissions: member.Permissions}
		if before, known := b.remoteMembers.Refresh(remoteMemberKey{*guildID, member.User.ID}, now); known && !sameRoles(before.roleIDs, now.roleIDs) {
			b.publishMemberChanged(*guildID, member.User.ID)
		}
	case *events.GuildMemberUpdate:
		b.memberChanged(e.GuildID, e.Member.User.ID)
	case *events.GuildMemberLeave:
		b.memberChanged(e.GuildID, e.User.ID)
	case *events.GuildVoiceStateUpdate:
		// It comes with the member's roles, so compare them instead of asking again after every mute.
		changed := b.remoteMembers.ForgetFunc(func(key remoteMemberKey, member remoteMember) bool {
			return key.guildID == e.VoiceState.GuildID && key.userID == e.VoiceState.UserID && !sameRoles(member.roleIDs, e.Member.RoleIDs)
		})
		if changed {
			b.memberChanged(e.VoiceState.GuildID, e.VoiceState.UserID)
		}
	case *events.RoleUpdate:
		// The role may have become an admin's, or stopped being one.
		b.memberChanged(e.GuildID, 0)
	case *events.RoleDelete:
		b.memberChanged(e.GuildID, 0)
	}
}

// memberChanged forgets one member, or everyone in the guild when userID is 0, on the website too.
func (b *Bot) memberChanged(guildID snowflake.ID, userID snowflake.ID) {
	b.remoteMembers.ForgetFunc(func(key remoteMemberKey, _ remoteMember) bool {
		return key.guildID == guildID && (userID == 0 || key.userID == userID)
	})
	b.publishMemberChanged(guildID, userID)
}

// publishMemberChanged makes the website forget one member, or everyone in the guild when userID is 0.
func (b *Bot) publishMemberChanged(guildID snowflake.ID, userID snowflake.ID) {
	if b.remote == nil {
		return
	}
	if nc := b.remote.conn(); nc != nil {
		botwire.Publish(nc, botwire.SubjectMemberChanged, botwire.MemberChanged{GuildID: guildID, UserID: userID})
	}
}

// sameRoles is whether both lists have the same roles, in any order.
func sameRoles(a []snowflake.ID, b []snowflake.ID) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}
