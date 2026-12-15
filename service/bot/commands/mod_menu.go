package commands

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/internal/moderation"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// The ban and report lists of /mod. Their custom ids carry the page, and for reports the member they are about.

// maxBans is how many bans the ban list loads. Discord hands out at most this many per request.
const maxBans = 1000

func (c *commands) OnAdminBanList(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if !hasPerm(e, discord.PermissionBanMembers) {
		return e.CreateMessage(ui.CreateError("You need the Ban Members permission"))
	}
	list, err := c.bansList(*e.GuildID(), 0, "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to list bans", err))
	}
	return e.CreateMessage(ui.CreateList(list))
}

func (c *commands) bansList(guildID snowflake.ID, page int, notice string) (ui.List, error) {
	bans, err := c.Discord.Rest.GetBans(guildID, 0, 0, maxBans)
	if err != nil {
		return ui.List{}, err
	}
	title := fmt.Sprintf("Bans · %d", len(bans))
	if len(bans) == maxBans {
		title = fmt.Sprintf("Bans · the first %d", maxBans)
	}
	page, pages, start, end := ui.Paginate(len(bans), page)
	list := ui.List{
		Title:  title,
		Notice: notice,
		Empty:  "Nobody is banned.",
		Page:   page,
		Pages:  pages,
		PageID: func(page int) string { return fmt.Sprintf("/mod/bans/%d", page) },
	}
	var options []discord.StringSelectMenuOption
	for _, ban := range bans[start:end] {
		reason := "no reason given"
		if ban.Reason != nil && *ban.Reason != "" {
			reason = *ban.Reason
		}
		list.Lines = append(list.Lines, fmt.Sprintf("%s `%s` · %s", ban.User.Mention(), ban.User.Tag(), ui.Trim(strings.ReplaceAll(reason, "\n", " "), 120)))
		options = append(options, ui.Option(ban.User.Tag(), ban.User.ID.String(), reason))
	}
	list.Selects = []ui.ListSelect{{CustomID: fmt.Sprintf("/mod/unban/%d", page), Placeholder: "Unban someone", Options: options}}
	return list, nil
}

func (c *commands) OnModBansPage(e *handler.ComponentEvent) error {
	return c.updateBansList(e, "")
}

func (c *commands) updateBansList(e *handler.ComponentEvent, notice string) error {
	if member := e.Member(); member == nil || !member.Permissions.Has(discord.PermissionBanMembers) {
		return e.CreateMessage(ui.CreateError("You need the Ban Members permission"))
	}
	list, err := c.bansList(*e.GuildID(), pageVar(e.Vars), notice)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to list bans", err))
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

func (c *commands) OnModUnbanSelect(e *handler.ComponentEvent) error {
	if member := e.Member(); member == nil || !member.Permissions.Has(discord.PermissionBanMembers) {
		return e.CreateMessage(ui.CreateError("You need the Ban Members permission"))
	}
	userID, err := snowflake.Parse(selected(e))
	if err != nil {
		return err
	}
	if err = c.Discord.Rest.DeleteBan(*e.GuildID(), userID, rest.WithReason("Unbanned by "+e.User().Tag())); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to unban that user", err))
	}
	return c.updateBansList(e, "Unbanned "+discord.UserMention(userID))
}

// reportsList draws a page of the reports about a member, newest first.
func (c *commands) reportsList(ctx context.Context, guildID snowflake.ID, userID snowflake.ID, page int, notice string) (ui.List, error) {
	userParam := pgtype.Int8{Int64: int64(userID), Valid: true}
	total, err := c.Database.CountReports(ctx, dbsqlc.CountReportsParams{GuildID: int64(guildID), UserID: userParam})
	if err != nil {
		return ui.List{}, err
	}
	page, pages, start, end := ui.Paginate(int(total), page)
	reports, err := c.Database.ListReports(ctx, dbsqlc.ListReportsParams{GuildID: int64(guildID), UserID: userParam, Skip: int32(start), MaxResults: int32(end - start)})
	if err != nil {
		return ui.List{}, err
	}
	list := ui.List{
		Title:  fmt.Sprintf("%d %s", total, plural(int(total), "report", "reports")),
		Notice: notice,
		Empty:  fmt.Sprintf("There are no reports about %s.", discord.UserMention(userID)),
		Page:   page,
		Pages:  pages,
		PageID: func(page int) string { return fmt.Sprintf("/mod/reports/%d/%d", userID, page) },
	}
	if total > 0 {
		list.Title += " about " + discord.UserMention(userID)
	}
	var options []discord.StringSelectMenuOption
	for _, report := range reports {
		status := "open"
		if report.Confirmed {
			status = "confirmed"
		}
		description := strings.ReplaceAll(moderation.Trim(report.Description, 60), "\n", " ")
		list.Lines = append(list.Lines, fmt.Sprintf("`#%d` <t:%d:R> · %s · %s · %s", report.ID, report.CreatedAt.Time.Unix(), report.Source, status, description))
		options = append(options, ui.Option(fmt.Sprintf("#%d · %s · %s", report.ID, report.Source, status), strconv.FormatInt(report.ID, 10), description))
	}
	list.Selects = []ui.ListSelect{{CustomID: fmt.Sprintf("/mod/report-open/%d/%d", userID, page), Placeholder: "Open a report", Options: options}}
	return list, nil
}

func (c *commands) OnModReportsPage(e *handler.ComponentEvent) error {
	if !isModerator(e.Member()) {
		return e.CreateMessage(ui.CreateError("Only moderators can view reports."))
	}
	userID, err := snowflake.Parse(e.Vars["user"])
	if err != nil {
		return err
	}
	list, err := c.reportsList(e.Ctx, *e.GuildID(), userID, pageVar(e.Vars), "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to load the reports", err))
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

// OnModReportOpen shows a report from the list with its buttons, like in the moderation log, and a way back.
func (c *commands) OnModReportOpen(e *handler.ComponentEvent) error {
	if !isModerator(e.Member()) {
		return e.CreateMessage(ui.CreateError("Only moderators can view reports."))
	}
	reportID, err := strconv.ParseInt(selected(e), 10, 64)
	if err != nil {
		return err
	}
	report, err := c.Moderation.Get(e.Ctx, *e.GuildID(), reportID)
	if err != nil {
		return e.CreateMessage(reportError(err, "Failed to load the report"))
	}
	components := append(c.Moderation.Summary(e.Ctx, report),
		discord.NewActionRow(discord.NewSecondaryButton("Back to the list", fmt.Sprintf("/mod/reports/%s/%s", e.Vars["user"], e.Vars["page"]))),
	)
	update := ui.UpdateComponents(components...)
	update.AllowedMentions = &discord.AllowedMentions{}
	return e.UpdateMessage(update)
}
