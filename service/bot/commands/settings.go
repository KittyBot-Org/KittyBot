package commands

import (
	"fmt"
	"slices"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/omit"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"

	"github.com/kittybot-org/kittybot/service/bot"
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
	// labeledToggle names the setting, for a row of toggles under one text.
	labeledToggle := func(label string, column string, enabled bool) discord.ButtonComponent {
		button := toggle(column, enabled)
		button.Label += " " + label
		return button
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

	musicText := discord.NewChannelSelectMenu("/settings/channels/music_text_channel_ids", "Music commands work in every channel").
		WithChannelTypes(discord.ChannelTypeGuildText, discord.ChannelTypeGuildNews, discord.ChannelTypeGuildVoice, discord.ChannelTypeGuildStageVoice).
		WithMinValues(0).
		WithMaxValues(25)
	if ids := storedIDs(settings.MusicTextChannelIds); len(ids) > 0 {
		musicText = musicText.SetDefaultValues(ids...)
	}
	musicVoice := discord.NewChannelSelectMenu("/settings/channels/music_voice_channel_ids", "I play in every voice channel").
		WithChannelTypes(discord.ChannelTypeGuildVoice, discord.ChannelTypeGuildStageVoice).
		WithMinValues(0).
		WithMaxValues(25)
	if ids := storedIDs(settings.MusicVoiceChannelIds); len(ids) > 0 {
		musicVoice = musicVoice.SetDefaultValues(ids...)
	}
	sponsorBlockOptions := make([]discord.StringSelectMenuOption, len(botwire.SponsorBlockCategories))
	for i, category := range botwire.SponsorBlockCategories {
		sponsorBlockOptions[i] = discord.NewStringSelectMenuOption(category.Label, category.Category).
			WithDescription(category.Description).
			WithDefault(slices.Contains(settings.SponsorblockCategories, category.Category))
	}
	sponsorBlock := discord.NewStringSelectMenu("/settings/sponsorblock", "SponsorBlock skips nothing", sponsorBlockOptions...).
		WithMinValues(0).
		WithMaxValues(len(sponsorBlockOptions))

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
				fmt.Sprintf("DJ mode %s · Votes %s · Autoplay %s · Voice status %s · SponsorBlock %s", onOff(settings.DjModeEnabled), onOff(settings.VotesEnabled), onOff(settings.AutoplayEnabled), onOff(settings.VoiceStatusEnabled), onOff(len(settings.SponsorblockCategories) > 0)),
				discord.NewTextDisplay("**DJ role**\n-# Who approves what others do to the music while DJ mode is on"),
				discord.NewActionRow(djRole),
				// One text and a row of toggles instead of a section each, since a message takes 40 components.
				discord.NewTextDisplay(strings.Join([]string{
					"**DJ mode** · " + onOff(settings.DjModeEnabled) + "\n-# While a DJ is in the voice channel, others propose what to do to the music and a DJ approves it",
					"**Votes** · " + onOff(settings.VotesEnabled) + "\n-# Without DJ mode, skipping, stopping and clearing songs others queued needs most of the listeners to agree",
					"**Autoplay** · " + onOff(settings.AutoplayEnabled) + "\n-# Whether the player starts with autoplay on, which queues similar songs when the queue runs out",
					"**Voice channel status** · " + onOff(settings.VoiceStatusEnabled) + "\n-# Shows the playing song as the voice channel's status. Needs the Set Voice Channel Status permission",
				}, "\n")),
				discord.NewActionRow(
					labeledToggle("DJ mode", "dj_mode_enabled", settings.DjModeEnabled),
					labeledToggle("votes", "votes_enabled", settings.VotesEnabled),
					labeledToggle("autoplay", "autoplay_enabled", settings.AutoplayEnabled),
					labeledToggle("voice status", "voice_status_enabled", settings.VoiceStatusEnabled),
				),
				discord.NewTextDisplay("**Music channels**\n-# Music commands only work in the first channels, and I only join the second ones. Without any, every channel works. Members with Manage Server can use music commands anywhere"),
				discord.NewActionRow(musicText),
				discord.NewActionRow(musicVoice),
				discord.NewTextDisplay("**SponsorBlock**\n-# Skips these parts of YouTube videos, as SponsorBlock users marked them"),
				discord.NewActionRow(sponsorBlock),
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
	"music_text_channel_ids":    settingsMusic,
	"music_voice_channel_ids":   settingsMusic,
	"sponsorblock_categories":   settingsMusic,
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
	"music_text_channel_ids":    "Music text channels",
	"music_voice_channel_ids":   "Music voice channels",
	"sponsorblock_categories":   "SponsorBlock",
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

// OnSettingsChannels sets the music channels, see bot.CheckMusicTextChannel and bot.CheckMusicVoice.
func (c *commands) OnSettingsChannels(e *handler.ComponentEvent) error {
	column := e.Vars["column"]
	if column != "music_text_channel_ids" && column != "music_voice_channel_ids" {
		return e.CreateMessage(ui.CreateError("Unknown setting"))
	}
	ids := []int64{}
	if data, ok := e.Data.(discord.ChannelSelectMenuInteractionData); ok {
		for _, id := range data.Values {
			ids = append(ids, int64(id))
		}
	}
	var notice string
	switch {
	case column == "music_text_channel_ids" && len(ids) == 0:
		notice = "Music commands work in every channel again"
	case column == "music_text_channel_ids":
		notice = "Music commands only work in " + bot.MentionChannels(ids)
	case len(ids) == 0:
		notice = "I play in every voice channel again"
	default:
		notice = "I only play in " + bot.MentionChannels(ids)
	}
	return c.updateSettingsPanel(e, column, ids, notice)
}

// OnSettingsSponsorBlock sets what SponsorBlock skips, from the next song on.
func (c *commands) OnSettingsSponsorBlock(e *handler.ComponentEvent) error {
	categories := []string{}
	if data, ok := e.Data.(discord.StringSelectMenuInteractionData); ok {
		for _, category := range data.Values {
			if botwire.IsSponsorBlockCategory(category) {
				categories = append(categories, category)
			}
		}
	}
	notice := "SponsorBlock skips nothing now"
	if len(categories) > 0 {
		notice = fmt.Sprintf("SponsorBlock skips %d kinds of parts from the next song on", len(categories))
	}
	if err := c.updateSettingsPanel(e, "sponsorblock_categories", categories, notice); err != nil {
		return err
	}
	c.SponsorBlockChanged(*e.GuildID())
	return nil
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

func storedIDs(ids []int64) []snowflake.ID {
	found := make([]snowflake.ID, 0, len(ids))
	for _, id := range ids {
		if id > 0 {
			found = append(found, snowflake.ID(id))
		}
	}
	return found
}

func storedID(id int64) snowflake.ID {
	if id <= 0 {
		return 0
	}
	return snowflake.ID(id)
}
