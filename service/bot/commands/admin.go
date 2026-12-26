package commands

import (
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/rest"

	"github.com/kittybot-org/kittybot/service/bot/ui"
)

func (c *commands) OnAdminBanAdd(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if !hasPerm(e, discord.PermissionBanMembers) {
		return e.CreateMessage(ui.CreateError("You need the Ban Members permission"))
	}
	user := data.User("user")
	if err := c.Discord.Rest.AddBan(*e.GuildID(), user.ID, time.Hour*24, reasonOpt(data)...); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to ban that user", err))
	}
	return e.CreateMessage(ui.Createf("Banned %s", user.Mention()))
}

func (c *commands) OnAdminBanRemove(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if !hasPerm(e, discord.PermissionBanMembers) {
		return e.CreateMessage(ui.CreateError("You need the Ban Members permission"))
	}
	user := data.User("user")
	if err := c.Discord.Rest.DeleteBan(*e.GuildID(), user.ID); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to unban that user", err))
	}
	return e.CreateMessage(ui.Createf("Unbanned %s", user.Mention()))
}

func (c *commands) OnAdminKick(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if !hasPerm(e, discord.PermissionKickMembers) {
		return e.CreateMessage(ui.CreateError("You need the Kick Members permission"))
	}
	user := data.User("user")
	if err := c.Discord.Rest.RemoveMember(*e.GuildID(), user.ID, reasonOpt(data)...); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to kick that user", err))
	}
	return e.CreateMessage(ui.Createf("Kicked %s", user.Mention()))
}

func hasPerm(e *handler.CommandEvent, perm discord.Permissions) bool {
	member := e.Member()
	return member != nil && member.Permissions.Has(perm)
}

func reasonOpt(data discord.SlashCommandInteractionData) []rest.RequestOpt {
	reason, ok := data.OptString("reason")
	if !ok || reason == "" {
		return nil
	}
	return []rest.RequestOpt{rest.WithReason(reason)}
}
