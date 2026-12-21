package commands

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/internal/moderation"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// Reports, ported from the 2022 Go rewrite: members report messages or members, AutoMod reports what it catches,
// and moderators confirm and act on the reports from the moderation log channel.

var guildOnly = []discord.InteractionContextType{discord.InteractionContextTypeGuild}

var reportMessageCommand = discord.MessageCommandCreate{
	Name:     "Report message",
	Contexts: guildOnly,
}

// reportUserAppCommand reports a member from their Apps menu, like /report does.
var reportUserAppCommand = discord.UserCommandCreate{
	Name:     "Report user",
	Contexts: guildOnly,
}

var reportUserCommand = discord.SlashCommandCreate{
	Name:        "report",
	Description: "Reports a member to the moderators",
	Contexts:    guildOnly,
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionUser{Name: "user", Description: "The member to report", Required: true},
	},
}

// reportError answers a failed report command, explaining what's wrong when the user can do something about it.
func reportError(err error, message string, a ...any) discord.MessageCreate {
	switch {
	case errors.Is(err, moderation.ErrDisabled):
		return ui.CreateError("Reports aren't set up on this server yet. A server manager can pick a moderation log channel in `/settings` or on the website.")
	case errors.Is(err, moderation.ErrNotFound):
		return ui.CreateError("That report doesn't exist anymore.")
	case errors.Is(err, moderation.ErrNoMessage):
		return ui.CreateError("That report is about a member, there is no message to delete.")
	}
	return ui.CreateErr(message, err, a...)
}

func ephemeral(create discord.MessageCreate) discord.MessageCreate {
	create.Flags = create.Flags.Add(discord.MessageFlagEphemeral)
	return create
}

func (c *commands) OnReportMessage(data discord.MessageCommandInteractionData, e *handler.CommandEvent) error {
	message := data.TargetMessage()
	if message.Author.ID == e.User().ID {
		return e.CreateMessage(ui.CreateError("You can't report your own messages."))
	}
	if message.Author.Bot {
		return e.CreateMessage(ui.CreateError("You can't report messages of bots."))
	}

	description := message.Content
	for _, attachment := range message.Attachments {
		description += "\n" + attachment.URL
	}
	if _, err := c.Moderation.Create(e.Ctx, moderation.NewReport{
		GuildID:     *e.GuildID(),
		UserID:      message.Author.ID,
		ReporterID:  e.User().ID,
		Source:      moderation.SourceMessage,
		Description: strings.TrimSpace(description),
		ChannelID:   message.ChannelID,
		MessageID:   message.ID,
	}); err != nil {
		return e.CreateMessage(reportError(err, "Failed to report the message"))
	}
	return e.CreateMessage(ephemeral(ui.Create("Reported the message, thank you. The moderators will take a look.")))
}

func (c *commands) OnReportUser(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return reportUser(e, data.User("user"))
}

func (c *commands) OnReportUserApp(data discord.UserCommandInteractionData, e *handler.CommandEvent) error {
	return reportUser(e, data.TargetUser())
}

// reportUser asks for the reason of a report about a member, which OnReportUserModal then files.
func reportUser(e *handler.CommandEvent, user discord.User) error {
	if user.ID == e.User().ID {
		return e.CreateMessage(ui.CreateError("You can't report yourself."))
	}
	if user.Bot {
		return e.CreateMessage(ui.CreateError("You can't report bots."))
	}
	// The reason can span lines, which a command option can't, so ask for it in a modal.
	return e.Modal(discord.NewModalCreate("/report/"+user.ID.String(), "Report "+user.EffectiveName(),
		discord.NewLabel("What did they do?", discord.NewParagraphTextInput("reason").WithMaxLength(1000)),
	))
}

func (c *commands) OnReportUserModal(e *handler.ModalEvent) error {
	userID, err := snowflake.Parse(e.Vars["user"])
	if err != nil {
		return err
	}
	user := discord.User{ID: userID}
	if _, err = c.Moderation.Create(e.Ctx, moderation.NewReport{
		GuildID:     *e.GuildID(),
		UserID:      userID,
		ReporterID:  e.User().ID,
		Source:      moderation.SourceUser,
		Description: strings.TrimSpace(e.Data.Text("reason")),
		ChannelID:   e.Channel().ID(),
	}); err != nil {
		return e.CreateMessage(reportError(err, "Failed to report %s", user.Mention()))
	}
	return e.CreateMessage(ephemeral(ui.Createf("Reported %s, thank you. The moderators will take a look.", user.Mention())))
}

func (c *commands) OnModReports(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	reportID, ok := data.OptInt("report")
	if !ok {
		list, err := c.reportsList(e.Ctx, *e.GuildID(), data.User("user").ID, 0, "")
		if err != nil {
			return e.CreateMessage(ui.CreateErr("Failed to load the reports", err))
		}
		return e.CreateMessage(ephemeral(ui.CreateList(list)))
	}
	report, err := c.Moderation.Get(e.Ctx, *e.GuildID(), int64(reportID))
	if err != nil {
		return e.CreateMessage(reportError(err, "Failed to load the report"))
	}
	create := ui.CreateComponents(c.Moderation.Summary(e.Ctx, report)...)
	create.AllowedMentions = &discord.AllowedMentions{}
	return e.CreateMessage(ephemeral(create))
}

func (c *commands) OnModDeleteReports(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	option, ok := data.OptInt("report")
	if !ok {
		return c.deleteReportsOfUser(data, e)
	}
	reportID := int64(option)
	if err := c.Moderation.Delete(e.Ctx, *e.GuildID(), reportID); err != nil {
		return e.CreateMessage(reportError(err, "Failed to delete the report"))
	}
	return e.CreateMessage(ephemeral(ui.Createf("Deleted report `#%d`.", reportID)))
}

func (c *commands) deleteReportsOfUser(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	user := data.User("user")
	count, err := c.Moderation.DeleteUser(e.Ctx, *e.GuildID(), user.ID)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to delete the reports", err))
	}
	create := ui.Createf("Deleted %d %s about %s.", count, plural(count, "report", "reports"), user.Mention())
	create.AllowedMentions = &discord.AllowedMentions{}
	return e.CreateMessage(ephemeral(create))
}

func (c *commands) OnReportsAutocomplete(e *handler.AutocompleteEvent) error {
	userID, ok := e.Data.OptSnowflake("user")
	if !ok {
		return e.AutocompleteResult(nil)
	}
	reports, err := c.Database.ListReports(e.Ctx, dbsqlc.ListReportsParams{
		GuildID:    int64(*e.GuildID()),
		UserID:     pgtype.Int8{Int64: int64(userID), Valid: true},
		MaxResults: 25,
	})
	if err != nil {
		return e.AutocompleteResult(nil)
	}
	choices := make([]discord.AutocompleteChoice, 0, len(reports))
	for _, report := range reports {
		name := fmt.Sprintf("#%d · %s · %s", report.ID, report.CreatedAt.Time.Format(time.DateOnly), strings.ReplaceAll(report.Description, "\n", " "))
		choices = append(choices, discord.AutocompleteChoiceInt{Name: ui.Trim(name, 100), Value: int(report.ID)})
	}
	return e.AutocompleteResult(choices)
}

// isModerator reports whether the member may handle reports at all. Each action checks its own permission too.
func isModerator(member *discord.ResolvedMember) bool {
	return member != nil && (member.Permissions.Has(discord.PermissionAdministrator) || member.Permissions&moderation.ModeratorPermissions != 0)
}

func reportIDVar(vars map[string]string) (int64, error) {
	return strconv.ParseInt(vars["id"], 10, 64)
}

func (c *commands) OnReportConfirm(e *handler.ComponentEvent) error {
	if !isModerator(e.Member()) {
		return e.CreateMessage(ui.CreateError("Only moderators can confirm reports."))
	}
	reportID, err := reportIDVar(e.Vars)
	if err != nil {
		return err
	}
	if err = e.DeferUpdateMessage(); err != nil {
		return err
	}
	if _, err = c.Moderation.Confirm(e.Ctx, *e.GuildID(), reportID); err != nil {
		_, err = e.CreateFollowupMessage(reportError(err, "Failed to confirm the report"))
		return err
	}
	return nil
}

func (c *commands) OnReportDelete(e *handler.ComponentEvent) error {
	if !isModerator(e.Member()) {
		return e.CreateMessage(ui.CreateError("Only moderators can delete reports."))
	}
	reportID, err := reportIDVar(e.Vars)
	if err != nil {
		return err
	}
	if err = e.DeferUpdateMessage(); err != nil {
		return err
	}
	if err = c.Moderation.Delete(e.Ctx, *e.GuildID(), reportID); err != nil {
		_, err = e.CreateFollowupMessage(reportError(err, "Failed to delete the report"))
		return err
	}
	return nil
}

func (c *commands) OnReportAction(data discord.SelectMenuInteractionData, e *handler.ComponentEvent) error {
	if !isModerator(e.Member()) {
		return e.CreateMessage(ui.CreateError("Only moderators can handle reports."))
	}
	reportID, err := reportIDVar(e.Vars)
	if err != nil {
		return err
	}
	selectData, ok := data.(discord.StringSelectMenuInteractionData)
	if !ok || len(selectData.Values) == 0 {
		return nil
	}
	report, err := c.Moderation.Get(e.Ctx, *e.GuildID(), reportID)
	if err != nil {
		return e.CreateMessage(reportError(err, "Failed to load the report"))
	}

	switch value := selectData.Values[0]; value {
	case "show-reports":
		list, err := c.reportsList(e.Ctx, *e.GuildID(), snowflake.ID(report.UserID), 0, "")
		if err != nil {
			return e.CreateMessage(ui.CreateErr("Failed to load the reports", err))
		}
		return e.CreateMessage(ephemeral(ui.CreateList(list)))

	case "delete-report":
		if err = e.DeferUpdateMessage(); err != nil {
			return err
		}
		if err = c.Moderation.Delete(e.Ctx, *e.GuildID(), reportID); err != nil {
			_, err = e.CreateFollowupMessage(reportError(err, "Failed to delete the report"))
			return err
		}
		return nil

	default:
		action := moderation.Action(value)
		if !action.Valid() {
			return e.CreateMessage(ui.CreateError("Unknown action."))
		}
		if member := e.Member(); member == nil || !member.Permissions.Has(action.Permission()) {
			return e.CreateMessage(ui.CreateError("You need the %s permission for that.", action.Permission()))
		}
		if action == moderation.ActionDeleteMessage {
			// Nothing to ask; the message is gone either way.
			if err = e.DeferUpdateMessage(); err != nil {
				return err
			}
			if _, err = c.Moderation.Act(e.Ctx, *e.GuildID(), reportID, e.User(), moderation.ActionRequest{Action: action}); err != nil {
				_, err = e.CreateFollowupMessage(reportError(err, "Failed to delete the message"))
				return err
			}
			return nil
		}
		return e.Modal(actionModal(report, action))
	}
}

// durationChoice is one of the fixed durations a moderator picks from, instead of typing one.
type durationChoice struct {
	duration time.Duration
	label    string
}

// timeoutChoices are the timeouts a moderator picks from, the same Discord offers itself, up to its longest.
var timeoutChoices = []durationChoice{
	{time.Minute, "1 minute"},
	{5 * time.Minute, "5 minutes"},
	{10 * time.Minute, "10 minutes"},
	{time.Hour, "1 hour"},
	{24 * time.Hour, "1 day"},
	{7 * 24 * time.Hour, "1 week"},
	{moderation.MaxTimeout, "28 days"},
}

// banDeleteChoices are how far back a ban deletes the member's messages, up to the furthest Discord allows.
var banDeleteChoices = []durationChoice{
	{0, "Don't delete any"},
	{time.Hour, "1 hour"},
	{6 * time.Hour, "6 hours"},
	{24 * time.Hour, "1 day"},
	{3 * 24 * time.Hour, "3 days"},
	{moderation.MaxBanDeleteMessages, "7 days"},
}

// durationChoices is a radio group of choices with picked selected. Each value is the duration the way
// moderation.ParseDuration reads it.
func durationChoices(customID string, choices []durationChoice, picked time.Duration) discord.RadioGroupComponent {
	options := make([]discord.RadioGroupOption, len(choices))
	for i, choice := range choices {
		options[i] = discord.NewRadioGroupOption(durationValue(choice.duration), choice.label).WithDefault(choice.duration == picked)
	}
	return discord.NewRadioGroup(customID, options...)
}

func durationValue(duration time.Duration) string {
	if duration == 0 {
		return "0"
	}
	return moderation.FormatDuration(duration)
}

// actionModal asks for the reason of a timeout, kick or ban, and how long a timeout lasts or how many messages a ban deletes.
func actionModal(report dbsqlc.Report, action moderation.Action) discord.ModalCreate {
	reason := discord.NewLabel("Reason", discord.NewParagraphTextInput("reason").
		WithRequired(false).
		WithMaxLength(400).
		WithPlaceholder("Shows up in the audit log"))

	customID := fmt.Sprintf("/reports/%d/act/%s", report.ID, action)
	switch action {
	case moderation.ActionTimeout:
		return discord.NewModalCreate(customID, fmt.Sprintf("Timeout for report #%d", report.ID),
			discord.NewLabel("Duration", durationChoices("duration", timeoutChoices, time.Hour)),
			reason,
		)
	case moderation.ActionBan:
		return discord.NewModalCreate(customID, fmt.Sprintf("Ban for report #%d", report.ID),
			discord.NewLabel("Delete their messages of the last", durationChoices("delete-messages", banDeleteChoices, 0)),
			reason,
		)
	default:
		return discord.NewModalCreate(customID, fmt.Sprintf("Kick for report #%d", report.ID), reason)
	}
}

func (c *commands) OnReportActionModal(e *handler.ModalEvent) error {
	reportID, err := reportIDVar(e.Vars)
	if err != nil {
		return err
	}
	action := moderation.Action(e.Vars["action"])
	if member := e.Member(); member == nil || !member.Permissions.Has(action.Permission()) {
		return e.CreateMessage(ui.CreateError("You need the %s permission for that.", action.Permission()))
	}

	request := moderation.ActionRequest{Action: action, Reason: strings.TrimSpace(e.Data.Text("reason"))}
	switch action {
	case moderation.ActionTimeout:
		value, _ := e.Data.OptRadioGroupValue("duration")
		if request.Duration, err = moderation.ParseDuration(value); err != nil {
			return e.CreateMessage(ui.CreateError(err.Error()))
		}
		if request.Duration <= 0 || request.Duration > moderation.MaxTimeout {
			return e.CreateMessage(ui.CreateError("A timeout lasts up to 28 days."))
		}
	case moderation.ActionBan:
		if text, _ := e.Data.OptRadioGroupValue("delete-messages"); text != "" && text != "0" {
			if request.DeleteMessages, err = moderation.ParseDuration(text); err != nil {
				return e.CreateMessage(ui.CreateError(err.Error()))
			}
			if request.DeleteMessages > moderation.MaxBanDeleteMessages {
				return e.CreateMessage(ui.CreateError("A ban deletes messages of up to the last 7 days."))
			}
		}
	}

	if err = e.DeferUpdateMessage(); err != nil {
		return err
	}
	report, err := c.Moderation.Act(e.Ctx, *e.GuildID(), reportID, e.User(), request)
	if err != nil {
		_, err = e.CreateFollowupMessage(reportError(err, "Failed to "+string(action)+" the member"))
		return err
	}
	done := map[moderation.Action]string{
		moderation.ActionTimeout: "Timed out %s for " + moderation.FormatDuration(request.Duration) + ".",
		moderation.ActionKick:    "Kicked %s.",
		moderation.ActionBan:     "Banned %s.",
	}[action]
	followup := ephemeral(ui.Createf(done, discord.UserMention(snowflake.ID(report.UserID))))
	followup.AllowedMentions = &discord.AllowedMentions{}
	_, err = e.CreateFollowupMessage(followup)
	return err
}

func plural(count int, one string, many string) string {
	if count == 1 {
		return one
	}
	return many
}
