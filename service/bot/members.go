package bot

import (
	"context"
	"log/slog"
	"math/rand"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybotgo/service/bot/db/dbsqlc"
)

var joinMessages = []string{
	"${user} just joined the server - glhf!",
	"${user} just joined. Everyone, look busy!",
	"${user} just joined. Can I get a heal?",
	"${user} joined your party.",
	"${user} joined. You must construct additional pylons.",
	"Welcome, ${user}. Stay awhile and listen.",
	"Welcome, ${user}. We hope you brought pizza.",
	"A wild ${user} appeared.",
	"${user} just joined. Hide your bananas.",
	"Never gonna give ${user} up. Never gonna let ${user} down.",
	"${user} has joined the server! It's super effective!",
	"${user} is here, as the prophecy foretold.",
}

var leaveMessages = []string{
	"${user}(${user_tag}) sprinted away!",
}

func (b *Bot) onMemberJoin(e *events.GuildMemberJoin) {
	settings, err := b.guild(context.Background(), e.GuildID)
	if err != nil {
		return
	}
	if settings.RoleSaverEnabled {
		b.restoreRoles(e.GuildID, e.Member.User.ID)
	}
	if settings.JoinMessagesEnabled {
		b.sendAnnouncement(e.GuildID, storedID(settings.AnnouncementChannelID), replacePlaceholders(settings.JoinMessage, map[string]string{
			"random_join_message": joinMessages[rand.Intn(len(joinMessages))],
			"user":                e.Member.User.Mention(),
			"user_tag":            e.Member.User.Tag(),
			"user_name":           e.Member.User.Username,
			// Invites are no longer tracked; existing messages may still use these placeholders.
			"invite_code": "unknown",
			"invite_link": "unknown",
		}))
	}
}

func (b *Bot) onMemberLeave(e *events.GuildMemberLeave) {
	settings, err := b.guild(context.Background(), e.GuildID)
	if err != nil || !settings.LeaveMessagesEnabled {
		return
	}
	b.sendAnnouncement(e.GuildID, storedID(settings.AnnouncementChannelID), replacePlaceholders(settings.LeaveMessage, map[string]string{
		"random_leave_message": leaveMessages[rand.Intn(len(leaveMessages))],
		"user":                 e.User.Mention(),
		"user_tag":             e.User.Tag(),
		"user_name":            e.User.Username,
	}))
}

func (b *Bot) onMemberUpdate(e *events.GuildMemberUpdate) {
	var roles []snowflake.ID
	for _, roleID := range e.Member.RoleIDs {
		if roleID != e.GuildID {
			roles = append(roles, roleID)
		}
	}
	roleIDs := make([]int64, len(roles))
	for i, roleID := range roles {
		roleIDs[i] = int64(roleID)
	}
	if err := b.Database.ReplaceMemberRoles(context.Background(), int64(e.GuildID), int64(e.Member.User.ID), roleIDs); err != nil {
		slog.Debug("failed to store member roles", tint.Err(err))
	}
}

func (b *Bot) restoreRoles(guildID snowflake.ID, userID snowflake.ID) {
	perms, err := b.Discord.Rest.GetGuildMemberPermissions(guildID, b.Discord.ApplicationID)
	if err != nil || !perms.Has(discord.PermissionManageRoles) {
		return
	}
	rows, err := b.Database.GetMemberRoles(context.Background(), dbsqlc.GetMemberRolesParams{
		GuildID: int64(guildID),
		UserID:  int64(userID),
	})
	if err != nil {
		return
	}
	for _, roleID := range rows {
		if err := b.Discord.Rest.AddMemberRole(guildID, userID, snowflake.ID(roleID)); err != nil {
			slog.Debug("failed to restore role", slog.String("role", snowflake.ID(roleID).String()), tint.Err(err))
		}
	}
}

func (b *Bot) guild(ctx context.Context, guildID snowflake.ID) (dbsqlc.Guild, error) {
	if err := b.Database.EnsureGuild(ctx, int64(guildID)); err != nil {
		return dbsqlc.Guild{}, err
	}
	return b.Database.GetGuild(ctx, int64(guildID))
}

func storedID(id int64) snowflake.ID {
	if id <= 0 {
		return 0
	}
	return snowflake.ID(id)
}

func (b *Bot) sendAnnouncement(guildID snowflake.ID, channelID snowflake.ID, message string) {
	if channelID == 0 || message == "" {
		return
	}
	if _, err := b.Discord.Rest.CreateMessage(channelID, discord.MessageCreate{Content: message}); err != nil {
		slog.Debug("failed to send announcement", slog.String("guild", guildID.String()), tint.Err(err))
	}
}

func replacePlaceholders(message string, values map[string]string) string {
	for key, value := range values {
		message = strings.ReplaceAll(message, "${"+key+"}", value)
	}
	return message
}
