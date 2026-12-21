package commands

import (
	"fmt"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/omit"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"

	"github.com/kittybot-org/kittybot/service/bot/ui"
)

var settingsCommand = discord.SlashCommandCreate{
	Name:                     "settings",
	Description:              "Opens the settings panel of this server",
	DefaultMemberPermissions: omit.NewPtr(discord.PermissionManageGuild),
	Contexts:                 guildOnly,
}

// messagePreview is how much of a join or leave message the panel shows.
const messagePreview = 300

func (c *commands) OnSettings(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	settings, err := c.Database.GuildSettings(e.Ctx, int64(*e.GuildID()))
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to load settings", err))
	}
	return e.CreateMessage(ui.CreateComponents(settingsPanel(settings, "", "")...))
}

// settingsPanel shows every setting with the control that changes it. Each control carries the column it changes in
// its custom id, so the panel works without any state on the bot's side. The settings are grouped in collapsibles, and
// the group with the changed column is open, since redrawing the panel closes the others.
func settingsPanel(settings dbsqlc.Guild, notice string, changed string) []discord.LayoutComponent {
	heading := "## Settings"
	if notice != "" {
		heading += "\n-# " + notice
	}

	toggle := func(column string, enabled bool) discord.ButtonComponent {
		if enabled {
			return discord.NewSecondaryButton("Turn off", "/settings/toggle/"+column)
		}
		return discord.NewSuccessButton("Turn on", "/settings/toggle/"+column)
	}
	message := func(title string, enabled bool, template string, enabledColumn string) discord.SectionComponent {
		return discord.NewSection(discord.NewTextDisplay(fmt.Sprintf("**%s** · %s\n%s", title, onOff(enabled), quote(ui.Trim(template, messagePreview))))).
			WithAccessory(toggle(enabledColumn, enabled))
	}

	announcement := discord.NewChannelSelectMenu("/settings/channel/announcement_channel_id", "No announcement channel").
		WithChannelTypes(discord.ChannelTypeGuildText, discord.ChannelTypeGuildNews).
		WithMinValues(0)
	if id := storedID(settings.AnnouncementChannelID); id != 0 {
		announcement = announcement.SetDefaultValues(id)
	}
	modLog := discord.NewChannelSelectMenu("/settings/channel/moderation_log_channel_id", "Reports are off").
		WithChannelTypes(discord.ChannelTypeGuildText).
		WithMinValues(0)
	reports := "off"
	if id := storedID(settings.ModerationLogChannelID); id != 0 {
		modLog = modLog.SetDefaultValues(id)
		reports = "on"
	}
	djRole := discord.NewRoleSelectMenu("/settings/role/dj_role_id", "No DJ role, everyone can control the music").
		WithMinValues(0)
	if id := storedID(settings.DjRoleID); id != 0 {
		djRole = djRole.SetDefaultValues(id)
	}

	group := func(group settingsGroup, description string, components ...discord.CollapsibleSubComponent) discord.CollapsibleItem {
		return discord.NewCollapsibleItem(string(group), components...).
			WithDescription(description).
			WithExpanded(settingGroups[changed] == group)
	}

	return []discord.LayoutComponent{ui.Container(ui.PrimaryColor,
		discord.NewTextDisplay(heading),
		discord.NewCollapsible(
			group(settingsMembers,
				fmt.Sprintf("Join messages %s · Leave messages %s · Role saver %s", onOff(settings.JoinMessagesEnabled), onOff(settings.LeaveMessagesEnabled), onOff(settings.RoleSaverEnabled)),
				message("Join messages", settings.JoinMessagesEnabled, settings.JoinMessage, "join_messages_enabled"),
				message("Leave messages", settings.LeaveMessagesEnabled, settings.LeaveMessage, "leave_messages_enabled"),
				discord.NewActionRow(
					discord.NewSecondaryButton("Edit join message", "/settings/edit/join_message"),
					discord.NewSecondaryButton("Edit leave message", "/settings/edit/leave_message"),
				),
				discord.NewTextDisplay("**Announcement channel**\n-# Where join and leave messages are posted"),
				discord.NewActionRow(announcement),
				discord.NewSmallSeparator(),
				discord.NewSection(discord.NewTextDisplay("**Role saver** · "+onOff(settings.RoleSaverEnabled)+"\n-# Gives members their roles back when they rejoin")).
					WithAccessory(toggle("role_saver_enabled", settings.RoleSaverEnabled)),
			),
			group(settingsMusic,
				fmt.Sprintf("DJ mode %s · Votes %s · Autoplay %s · Voice channel status %s", onOff(settings.DjModeEnabled), onOff(settings.VotesEnabled), onOff(settings.AutoplayEnabled), onOff(settings.VoiceStatusEnabled)),
				discord.NewTextDisplay("**DJ role**\n-# Who approves what others do to the music while DJ mode is on"),
				discord.NewActionRow(djRole),
				discord.NewSection(discord.NewTextDisplay("**DJ mode** · "+onOff(settings.DjModeEnabled)+"\n-# While a DJ is in the voice channel, others propose what to do to the music and a DJ approves it")).
					WithAccessory(toggle("dj_mode_enabled", settings.DjModeEnabled)),
				discord.NewSection(discord.NewTextDisplay("**Votes** · "+onOff(settings.VotesEnabled)+"\n-# Without DJ mode, skipping, stopping and clearing songs others queued needs most of the listeners to agree")).
					WithAccessory(toggle("votes_enabled", settings.VotesEnabled)),
				discord.NewSection(discord.NewTextDisplay("**Autoplay** · "+onOff(settings.AutoplayEnabled)+"\n-# Whether the player starts with autoplay on, which queues similar songs when the queue runs out")).
					WithAccessory(toggle("autoplay_enabled", settings.AutoplayEnabled)),
				discord.NewSection(discord.NewTextDisplay("**Voice channel status** · "+onOff(settings.VoiceStatusEnabled)+"\n-# Shows the playing song as the voice channel's status. Needs the Set Voice Channel Status permission")).
					WithAccessory(toggle("voice_status_enabled", settings.VoiceStatusEnabled)),
			),
			group(settingsModeration,
				"Reports "+reports,
				discord.NewTextDisplay("**Moderation log**\n-# Where reports and AutoMod hits are posted. Without one, reports are off"),
				discord.NewActionRow(modLog),
			),
		),
	)}
}

// settingsGroup is a collapsible of the settings panel, named by its label.
type settingsGroup string

const (
	settingsMembers    settingsGroup = "Members"
	settingsMusic      settingsGroup = "Music"
	settingsModeration settingsGroup = "Moderation"
)

// settingGroups is the group each column is in, which opens when the column changes.
var settingGroups = map[string]settingsGroup{
	"join_messages_enabled":     settingsMembers,
	"leave_messages_enabled":    settingsMembers,
	"join_message":              settingsMembers,
	"leave_message":             settingsMembers,
	"announcement_channel_id":   settingsMembers,
	"role_saver_enabled":        settingsMembers,
	"dj_role_id":                settingsMusic,
	"dj_mode_enabled":           settingsMusic,
	"voice_status_enabled":      settingsMusic,
	"autoplay_enabled":          settingsMusic,
	"votes_enabled":             settingsMusic,
	"moderation_log_channel_id": settingsModeration,
}

// updateSettingsPanel stores one setting and redraws the panel with what changed.
func (c *commands) updateSettingsPanel(e *handler.ComponentEvent, column string, value any, notice string) error {
	if member := e.Member(); member == nil || !member.Permissions.Has(discord.PermissionManageGuild) {
		return e.CreateMessage(ui.CreateError("You need the Manage Server permission to change settings"))
	}
	if err := c.Database.SetGuildColumn(e.Ctx, int64(*e.GuildID()), column, value); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to update settings", err))
	}
	settings, err := c.Database.GuildSettings(e.Ctx, int64(*e.GuildID()))
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to load settings", err))
	}
	return e.UpdateMessage(ui.UpdateComponents(settingsPanel(settings, notice, column)...))
}

var settingLabels = map[string]string{
	"join_messages_enabled":     "Join messages",
	"leave_messages_enabled":    "Leave messages",
	"role_saver_enabled":        "Role saver",
	"announcement_channel_id":   "Announcement channel",
	"moderation_log_channel_id": "Moderation log",
	"dj_role_id":                "DJ role",
	"dj_mode_enabled":           "DJ mode",
	"voice_status_enabled":      "Voice channel status",
	"autoplay_enabled":          "Autoplay",
	"votes_enabled":             "Votes",
	"join_message":              "Join",
	"leave_message":             "Leave",
}

func (c *commands) OnSettingsToggle(e *handler.ComponentEvent) error {
	column := e.Vars["column"]
	if !strings.HasSuffix(column, "_enabled") || settingLabels[column] == "" {
		return e.CreateMessage(ui.CreateError("Unknown setting"))
	}
	settings, err := c.Database.GuildSettings(e.Ctx, int64(*e.GuildID()))
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to load settings", err))
	}
	enabled := !map[string]bool{
		"join_messages_enabled":  settings.JoinMessagesEnabled,
		"leave_messages_enabled": settings.LeaveMessagesEnabled,
		"role_saver_enabled":     settings.RoleSaverEnabled,
		"dj_mode_enabled":        settings.DjModeEnabled,
		"voice_status_enabled":   settings.VoiceStatusEnabled,
		"autoplay_enabled":       settings.AutoplayEnabled,
		"votes_enabled":          settings.VotesEnabled,
	}[column]
	label := settingLabels[column]
	if column != "dj_mode_enabled" {
		label = strings.ToLower(label)
	}
	if err = c.updateSettingsPanel(e, column, enabled, fmt.Sprintf("Turned %s %s", label, onOff(enabled))); err != nil {
		return err
	}
	// The panel refuses members without Manage Server, so only their change counts.
	if member := e.Member(); column == "dj_mode_enabled" && member != nil && member.Permissions.Has(discord.PermissionManageGuild) {
		c.DJModeChanged(*e.GuildID(), enabled)
	}
	if column == "voice_status_enabled" {
		c.VoiceStatusChanged(*e.GuildID())
	}
	if column == "autoplay_enabled" {
		c.PlayerChanged(*e.GuildID())
	}
	if column == "votes_enabled" {
		c.VotesChanged(*e.GuildID(), enabled)
	}
	return nil
}

func (c *commands) OnSettingsChannel(e *handler.ComponentEvent) error {
	column := e.Vars["column"]
	if column != "announcement_channel_id" && column != "moderation_log_channel_id" {
		return e.CreateMessage(ui.CreateError("Unknown setting"))
	}
	channelID := int64(-1)
	notice := "Cleared the " + strings.ToLower(settingLabels[column])
	if column == "moderation_log_channel_id" {
		notice = "Turned reports off. Members can't report anything until a moderation log channel is set again"
	}
	if data, ok := e.Data.(discord.ChannelSelectMenuInteractionData); ok && len(data.Values) > 0 {
		channelID = int64(data.Values[0])
		notice = fmt.Sprintf("%s set to %s", settingLabels[column], discord.ChannelMention(data.Values[0]))
	}
	return c.updateSettingsPanel(e, column, channelID, notice)
}

func (c *commands) OnSettingsRole(e *handler.ComponentEvent) error {
	roleID := int64(-1)
	notice := "Cleared the DJ role"
	if data, ok := e.Data.(discord.RoleSelectMenuInteractionData); ok && len(data.Values) > 0 {
		roleID = int64(data.Values[0])
		notice = "DJ role set to " + discord.RoleMention(data.Values[0])
	}
	return c.updateSettingsPanel(e, "dj_role_id", roleID, notice)
}

// OnSettingsEdit asks for the join or leave message in a modal, since a template can span lines.
func (c *commands) OnSettingsEdit(e *handler.ComponentEvent) error {
	column := e.Vars["column"]
	if column != "join_message" && column != "leave_message" {
		return e.CreateMessage(ui.CreateError("Unknown setting"))
	}
	settings, err := c.Database.GuildSettings(e.Ctx, int64(*e.GuildID()))
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to load settings", err))
	}
	current := settings.JoinMessage
	if column == "leave_message" {
		current = settings.LeaveMessage
	}
	return e.Modal(discord.NewModalCreate("/settings/message/"+column, settingLabels[column]+" message",
		discord.NewLabel("Message", discord.NewParagraphTextInput("message").
			WithMaxLength(2000).
			WithValue(current)).
			WithDescription("Placeholders: ${user}, ${user_tag}, ${user_name}, ${random_join_message}"),
	))
}

func (c *commands) OnSettingsMessageModal(e *handler.ModalEvent) error {
	if member := e.Member(); member == nil || !member.Permissions.Has(discord.PermissionManageGuild) {
		return e.CreateMessage(ui.CreateError("You need the Manage Server permission to change settings"))
	}
	column := e.Vars["column"]
	if column != "join_message" && column != "leave_message" {
		return e.CreateMessage(ui.CreateError("Unknown setting"))
	}
	message := strings.TrimSpace(e.Data.Text("message"))
	if err := c.Database.SetGuildColumn(e.Ctx, int64(*e.GuildID()), column, message); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to update settings", err))
	}
	settings, err := c.Database.GuildSettings(e.Ctx, int64(*e.GuildID()))
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to load settings", err))
	}
	// The modal comes from the panel, so it updates the panel in place.
	return e.UpdateMessage(ui.UpdateComponents(settingsPanel(settings, settingLabels[column]+" message saved", column)...))
}

func onOff(enabled bool) string {
	if enabled {
		return "on"
	}
	return "off"
}

// quote formats text as a markdown block quote, or a placeholder when it's empty.
func quote(text string) string {
	if strings.TrimSpace(text) == "" {
		return "-# No message set"
	}
	return "> " + strings.ReplaceAll(text, "\n", "\n> ")
}

func enabledText(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}

func mentionChannel(id snowflake.ID) string {
	if id == 0 {
		return "unset"
	}
	return discord.ChannelMention(id)
}

func mentionRole(id snowflake.ID) string {
	if id == 0 {
		return "unset"
	}
	return discord.RoleMention(id)
}

func storedID(id int64) snowflake.ID {
	if id <= 0 {
		return 0
	}
	return snowflake.ID(id)
}
