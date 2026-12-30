// Package moderation files reports about members and acts on them. The bot and the backend both use it,
// so a report looks and behaves the same whether a moderator handles it in Discord or on the website.
package moderation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/omit"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/db"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

var (
	// ErrDisabled means the guild has no moderation log channel, which reports need.
	ErrDisabled = errors.New("moderation is not set up on this server")
	// ErrNotFound means the report doesn't exist in the guild.
	ErrNotFound = errors.New("report not found")
	// ErrNoMessage means the report is about a member, not a message, so there is no message to delete.
	ErrNoMessage = errors.New("this report has no message")
)

// Source is what filed a report.
type Source string

const (
	SourceMessage Source = "message"
	SourceUser    Source = "user"
	SourceAutoMod Source = "automod"
)

// Action is what a moderator does about a report.
type Action string

const (
	ActionDeleteMessage Action = "delete-message"
	ActionTimeout       Action = "timeout"
	ActionKick          Action = "kick"
	ActionBan           Action = "ban"
)

// Actions lists the actions in the order they are offered.
var Actions = []Action{ActionDeleteMessage, ActionTimeout, ActionKick, ActionBan}

// Permission is the permission a moderator needs to take the action.
func (a Action) Permission() discord.Permissions {
	switch a {
	case ActionDeleteMessage:
		return discord.PermissionManageMessages
	case ActionTimeout:
		return discord.PermissionModerateMembers
	case ActionKick:
		return discord.PermissionKickMembers
	case ActionBan:
		return discord.PermissionBanMembers
	}
	return discord.PermissionAdministrator
}

func (a Action) Valid() bool {
	switch a {
	case ActionDeleteMessage, ActionTimeout, ActionKick, ActionBan:
		return true
	}
	return false
}

// ModeratorPermissions are the permissions of which a member needs one to see and handle reports.
const ModeratorPermissions = discord.PermissionKickMembers | discord.PermissionBanMembers | discord.PermissionModerateMembers

// MaxTimeout is the longest timeout Discord allows.
const MaxTimeout = 28 * 24 * time.Hour

// MaxBanDeleteMessages is how far back a ban can delete the member's messages.
const MaxBanDeleteMessages = 7 * 24 * time.Hour

const (
	openColor      = 0xf0b232
	confirmedColor = 0xd43535
)

// Moderation files and handles reports.
type Moderation struct {
	Rest rest.Rest
	DB   *db.DB
	// WebsiteURL links a report's log message to the guild's moderation page, if set.
	WebsiteURL string
	// Emoji looks up the bot's application emoji with the given name, see service/bot/ui/emojis.go. Without it, or
	// when it doesn't know the emoji, the actions show a standard emoji instead.
	Emoji func(ctx context.Context, name string) (discord.ComponentEmoji, bool)
}

// emoji returns the application emoji with the given name, or fallback.
func (m *Moderation) emoji(ctx context.Context, name string, fallback string) discord.ComponentEmoji {
	if m.Emoji != nil {
		if emoji, ok := m.Emoji(ctx, name); ok {
			return emoji
		}
	}
	return discord.ComponentEmoji{Name: fallback}
}

// NewReport is a report to file.
type NewReport struct {
	GuildID snowflake.ID
	// UserID is the reported member.
	UserID snowflake.ID
	// ReporterID is who reported, 0 for AutoMod.
	ReporterID  snowflake.ID
	Source      Source
	Description string
	// ChannelID and MessageID are the reported message, if the report is about one.
	ChannelID snowflake.ID
	MessageID snowflake.ID
}

// Create files a report and posts it to the guild's moderation log.
// A report that couldn't be posted is still filed, and shows up on the website.
func (m *Moderation) Create(ctx context.Context, report NewReport) (dbsqlc.Report, error) {
	settings, err := m.DB.GuildSettings(ctx, int64(report.GuildID))
	if err != nil {
		return dbsqlc.Report{}, err
	}
	if settings.ModerationLogChannelID <= 0 {
		return dbsqlc.Report{}, ErrDisabled
	}
	created, err := m.DB.CreateReport(ctx, dbsqlc.CreateReportParams{
		GuildID:     int64(report.GuildID),
		UserID:      int64(report.UserID),
		ReporterID:  int64(report.ReporterID),
		Source:      string(report.Source),
		Description: report.Description,
		ChannelID:   int64(report.ChannelID),
		MessageID:   int64(report.MessageID),
	})
	if err != nil {
		return dbsqlc.Report{}, fmt.Errorf("create report: %w", err)
	}

	logChannelID := snowflake.ID(settings.ModerationLogChannelID)
	message := discord.MessageCreate{
		Components:      m.render(ctx, created, nil, true),
		Flags:           discord.MessageFlagIsComponentsV2,
		AllowedMentions: &discord.AllowedMentions{},
	}
	logMessage, err := m.Rest.CreateMessage(logChannelID, message, rest.WithCtx(ctx))
	if err != nil {
		slog.ErrorContext(ctx, "failed to post report to the moderation log", slog.Int64("report_id", created.ID), slog.String("channel_id", logChannelID.String()), tint.Err(err))
		return created, nil
	}
	if err = m.DB.SetReportLogMessage(ctx, dbsqlc.SetReportLogMessageParams{
		ID:           created.ID,
		LogChannelID: int64(logChannelID),
		LogMessageID: int64(logMessage.ID),
	}); err != nil {
		slog.ErrorContext(ctx, "failed to store the report's log message", slog.Int64("report_id", created.ID), tint.Err(err))
	}
	created.LogChannelID = int64(logChannelID)
	created.LogMessageID = int64(logMessage.ID)
	return created, nil
}

// Get returns a report of the guild.
func (m *Moderation) Get(ctx context.Context, guildID snowflake.ID, reportID int64) (dbsqlc.Report, error) {
	report, err := m.DB.GetReport(ctx, dbsqlc.GetReportParams{GuildID: int64(guildID), ID: reportID})
	if errors.Is(err, pgx.ErrNoRows) {
		return report, ErrNotFound
	}
	return report, err
}

// Confirm marks a report as valid, which offers the actions in its log message.
func (m *Moderation) Confirm(ctx context.Context, guildID snowflake.ID, reportID int64) (dbsqlc.Report, error) {
	report, err := m.DB.ConfirmReport(ctx, dbsqlc.ConfirmReportParams{GuildID: int64(guildID), ID: reportID})
	if errors.Is(err, pgx.ErrNoRows) {
		return report, ErrNotFound
	}
	if err != nil {
		return report, err
	}
	m.refresh(ctx, report)
	return report, nil
}

// Delete deletes a report and its log message.
func (m *Moderation) Delete(ctx context.Context, guildID snowflake.ID, reportID int64) error {
	report, err := m.DB.DeleteReport(ctx, dbsqlc.DeleteReportParams{GuildID: int64(guildID), ID: reportID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	m.deleteLogMessage(ctx, report)
	return nil
}

// DeleteUser deletes all reports about a member and their log messages, returning how many there were.
func (m *Moderation) DeleteUser(ctx context.Context, guildID snowflake.ID, userID snowflake.ID) (int, error) {
	reports, err := m.DB.DeleteUserReports(ctx, dbsqlc.DeleteUserReportsParams{GuildID: int64(guildID), UserID: int64(userID)})
	if err != nil {
		return 0, err
	}
	for _, report := range reports {
		m.deleteLogMessage(ctx, report)
	}
	return len(reports), nil
}

func (m *Moderation) deleteLogMessage(ctx context.Context, report dbsqlc.Report) {
	if report.LogMessageID == 0 {
		return
	}
	if err := m.Rest.DeleteMessage(snowflake.ID(report.LogChannelID), snowflake.ID(report.LogMessageID), rest.WithCtx(ctx)); err != nil && !rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownMessage) {
		slog.ErrorContext(ctx, "failed to delete the report's log message", slog.Int64("report_id", report.ID), tint.Err(err))
	}
}

// ActionRequest is an action a moderator takes about a report.
type ActionRequest struct {
	Action Action
	Reason string
	// Duration is how long a timeout lasts.
	Duration time.Duration
	// DeleteMessages is how much of the member's recent messages a ban deletes.
	DeleteMessages time.Duration
}

// Act takes the action against the reported member, records it on the report, and confirms the report if it wasn't yet.
// The caller checks that the moderator has the action's permission.
func (m *Moderation) Act(ctx context.Context, guildID snowflake.ID, reportID int64, moderator discord.User, request ActionRequest) (dbsqlc.Report, error) {
	report, err := m.Get(ctx, guildID, reportID)
	if err != nil {
		return report, err
	}

	reason := fmt.Sprintf("Report #%d, by %s", report.ID, moderator.Tag())
	if request.Reason != "" {
		reason = request.Reason + " (" + reason + ")"
	}
	opts := []rest.RequestOpt{rest.WithCtx(ctx), rest.WithReason(reason)}
	userID := snowflake.ID(report.UserID)

	switch request.Action {
	case ActionDeleteMessage:
		if report.MessageID == 0 {
			return report, ErrNoMessage
		}
		err = m.Rest.DeleteMessage(snowflake.ID(report.ChannelID), snowflake.ID(report.MessageID), opts...)
		if rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownMessage) {
			// Someone deleted it already, which is what the moderator wants.
			err = nil
		}
	case ActionTimeout:
		if request.Duration <= 0 || request.Duration > MaxTimeout {
			return report, fmt.Errorf("a timeout lasts between a second and 28 days")
		}
		until := time.Now().Add(request.Duration)
		_, err = m.Rest.UpdateMember(guildID, userID, discord.MemberUpdate{CommunicationDisabledUntil: omit.New(&until)}, opts...)
	case ActionKick:
		err = m.Rest.RemoveMember(guildID, userID, opts...)
	case ActionBan:
		deleteMessages := min(max(request.DeleteMessages, 0), MaxBanDeleteMessages)
		err = m.Rest.AddBan(guildID, userID, deleteMessages, opts...)
	default:
		return report, fmt.Errorf("unknown action %q", request.Action)
	}
	if err != nil {
		return report, err
	}

	if _, err = m.DB.AddReportAction(ctx, dbsqlc.AddReportActionParams{
		ReportID:    report.ID,
		ModeratorID: int64(moderator.ID),
		Action:      describeAction(request),
		Reason:      request.Reason,
	}); err != nil {
		slog.ErrorContext(ctx, "failed to record report action", slog.Int64("report_id", report.ID), tint.Err(err))
	}
	if !report.Confirmed {
		if confirmed, err := m.DB.ConfirmReport(ctx, dbsqlc.ConfirmReportParams{GuildID: int64(guildID), ID: report.ID}); err == nil {
			report = confirmed
		}
	}
	m.refresh(ctx, report)
	return report, nil
}

// describeAction is how an action shows up in the report's history, like "timeout 1h".
func describeAction(request ActionRequest) string {
	switch request.Action {
	case ActionTimeout:
		return string(request.Action) + " " + FormatDuration(request.Duration)
	case ActionBan:
		if request.DeleteMessages > 0 {
			return string(request.Action) + " " + FormatDuration(request.DeleteMessages)
		}
	}
	return string(request.Action)
}

// refresh redraws the report's log message, after it was confirmed or acted on.
func (m *Moderation) refresh(ctx context.Context, report dbsqlc.Report) {
	if report.LogMessageID == 0 {
		return
	}
	actions, err := m.DB.ListReportActions(ctx, []int64{report.ID})
	if err != nil {
		slog.ErrorContext(ctx, "failed to load report actions", slog.Int64("report_id", report.ID), tint.Err(err))
	}
	components := m.render(ctx, report, actions, true)
	if _, err = m.Rest.UpdateMessage(snowflake.ID(report.LogChannelID), snowflake.ID(report.LogMessageID), discord.MessageUpdate{
		Components:      omit.New(components),
		AllowedMentions: &discord.AllowedMentions{},
	}, rest.WithCtx(ctx)); err != nil && !rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownMessage) {
		slog.ErrorContext(ctx, "failed to update the report's log message", slog.Int64("report_id", report.ID), tint.Err(err))
	}
}

// Summary shows the report like its log message, without the buttons to handle it.
func (m *Moderation) Summary(ctx context.Context, report dbsqlc.Report) []discord.LayoutComponent {
	actions, err := m.DB.ListReportActions(ctx, []int64{report.ID})
	if err != nil {
		slog.ErrorContext(ctx, "failed to load report actions", slog.Int64("report_id", report.ID), tint.Err(err))
	}
	return m.render(ctx, report, actions, false)
}

// render builds the report's log message. controls adds the buttons and menu to handle the report.
func (m *Moderation) render(ctx context.Context, report dbsqlc.Report, actions []dbsqlc.ReportAction, controls bool) []discord.LayoutComponent {
	userID := snowflake.ID(report.UserID)
	status, color := "Open", openColor
	if report.Confirmed {
		status, color = "Confirmed", confirmedColor
	}

	details := []string{fmt.Sprintf("### Report #%d · %s", report.ID, status)}
	member := discord.UserMention(userID)
	var avatar string
	if user, err := m.Rest.GetUser(userID, rest.WithCtx(ctx)); err == nil {
		member += " `" + user.Tag() + "`"
		avatar = user.EffectiveAvatarURL()
	}
	details = append(details, "**Member:** "+member)
	switch {
	case Source(report.Source) == SourceAutoMod:
		details = append(details, "**Reported by:** AutoMod")
	default:
		details = append(details, "**Reported by:** "+discord.UserMention(snowflake.ID(report.ReporterID)))
	}
	if report.MessageID != 0 {
		details = append(details, fmt.Sprintf("**Message:** [jump to it](%s) in %s",
			discord.MessageURL(snowflake.ID(report.GuildID), snowflake.ID(report.ChannelID), snowflake.ID(report.MessageID)),
			discord.ChannelMention(snowflake.ID(report.ChannelID))))
	} else if report.ChannelID != 0 {
		details = append(details, "**Channel:** "+discord.ChannelMention(snowflake.ID(report.ChannelID)))
	}
	details = append(details, fmt.Sprintf("**Reported:** <t:%d:R>", report.CreatedAt.Time.Unix()))

	var header discord.ContainerSubComponent = discord.NewTextDisplay(strings.Join(details, "\n"))
	if avatar != "" {
		header = discord.NewSection(discord.NewTextDisplay(strings.Join(details, "\n"))).WithAccessory(discord.NewThumbnail(avatar))
	}
	body := []discord.ContainerSubComponent{header}
	if description := strings.TrimSpace(report.Description); description != "" {
		body = append(body, discord.NewTextDisplay(Quote(Trim(description, 1500))))
	}

	if len(actions) > 0 {
		lines := make([]string, len(actions))
		for i, action := range actions {
			line := fmt.Sprintf("-# %s by %s <t:%d:R>", action.Action, discord.UserMention(snowflake.ID(action.ModeratorID)), action.CreatedAt.Time.Unix())
			if action.Reason != "" {
				line += " · " + Trim(action.Reason, 200)
			}
			lines[i] = line
		}
		// Closed by default, so a long history doesn't push the controls down.
		label := "1 action taken"
		if len(actions) > 1 {
			label = fmt.Sprintf("%d actions taken", len(actions))
		}
		latest := actions[len(actions)-1]
		body = append(body, discord.NewSmallSeparator(), discord.NewCollapsible(discord.NewCollapsibleItem(label, discord.NewTextDisplay(strings.Join(lines, "\n"))).
			WithDescription(Trim(fmt.Sprintf("Latest: %s", latest.Action), 100))))
	}

	if !controls {
		return []discord.LayoutComponent{discord.NewContainer(body...).WithAccentColor(color)}
	}

	body = append(body, discord.NewSmallSeparator())
	id := report.ID
	if !report.Confirmed {
		buttons := []discord.ActionRowSubComponent{
			discord.NewSuccessButton("Confirm", fmt.Sprintf("/reports/%d/confirm", id)),
			discord.NewDangerButton("Delete", fmt.Sprintf("/reports/%d/delete", id)),
		}
		if link := m.link(report); link != "" {
			buttons = append(buttons, discord.NewLinkButton("Open website", link))
		}
		body = append(body, discord.NewActionRow(buttons...))
	} else {
		var options []discord.StringSelectMenuOption
		if report.MessageID != 0 {
			options = append(options, discord.NewStringSelectMenuOption("Delete message", string(ActionDeleteMessage)).WithEmoji(m.emoji(ctx, "kb_i_clear", "🗑️")))
		}
		options = append(options,
			discord.NewStringSelectMenuOption("Timeout member", string(ActionTimeout)).WithEmoji(m.emoji(ctx, "kb_i_hourglass", "⏳")),
			discord.NewStringSelectMenuOption("Kick member", string(ActionKick)).WithEmoji(m.emoji(ctx, "kb_i_door", "👢")),
			discord.NewStringSelectMenuOption("Ban member", string(ActionBan)).WithEmoji(m.emoji(ctx, "kb_i_block", "🔨")),
			discord.NewStringSelectMenuOption("Show their reports", "show-reports").WithEmoji(m.emoji(ctx, "kb_i_list", "📜")),
			discord.NewStringSelectMenuOption("Delete report", "delete-report").WithEmoji(m.emoji(ctx, "kb_i_offline", "✖️")),
		)
		body = append(body, discord.NewActionRow(discord.NewStringSelectMenu(fmt.Sprintf("/reports/%d/action", id), "Take an action", options...)))
		if link := m.link(report); link != "" {
			body = append(body, discord.NewActionRow(discord.NewLinkButton("Open website", link)))
		}
	}

	return []discord.LayoutComponent{discord.NewContainer(body...).WithAccentColor(color)}
}

func (m *Moderation) link(report dbsqlc.Report) string {
	if m.WebsiteURL == "" {
		return ""
	}
	return fmt.Sprintf("%s/guilds/%d/moderation?report=%d", strings.TrimSuffix(m.WebsiteURL, "/"), report.GuildID, report.ID)
}

// Quote formats text as a markdown block quote.
func Quote(text string) string {
	return "> " + strings.ReplaceAll(text, "\n", "\n> ")
}

// Trim shortens text to at most limit runes, ending it with … when it was cut.
func Trim(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

// ParseDuration reads a duration like "1h30m" or "2d", which time.ParseDuration can't, since it has no days.
func ParseDuration(text string) (time.Duration, error) {
	text = strings.TrimSpace(strings.ToLower(text))
	var days time.Duration
	if index := strings.Index(text, "d"); index > 0 {
		var count int
		if _, err := fmt.Sscanf(text[:index], "%d", &count); err != nil {
			return 0, fmt.Errorf("invalid duration %q", text)
		}
		days = time.Duration(count) * 24 * time.Hour
		text = text[index+1:]
		if text == "" {
			return days, nil
		}
	}
	duration, err := time.ParseDuration(text)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q, use something like 10m, 1h or 2d", text)
	}
	return days + duration, nil
}

// FormatDuration writes a duration the way ParseDuration reads it, like 2d3h.
func FormatDuration(duration time.Duration) string {
	var parts []string
	if days := duration / (24 * time.Hour); days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
		duration -= days * 24 * time.Hour
	}
	if hours := duration / time.Hour; hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
		duration -= hours * time.Hour
	}
	if minutes := duration / time.Minute; minutes > 0 {
		parts = append(parts, fmt.Sprintf("%dm", minutes))
		duration -= minutes * time.Minute
	}
	if seconds := duration / time.Second; seconds > 0 || len(parts) == 0 {
		parts = append(parts, fmt.Sprintf("%ds", seconds))
	}
	return strings.Join(parts, "")
}
