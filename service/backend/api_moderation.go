package backend

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/internal/moderation"
)

// reportsPageSize is how many reports the moderation page loads at once.
const reportsPageSize = 25

type reportInfo struct {
	ID          int64              `json:"id"`
	User        userInfo           `json:"user"`
	Reporter    *userInfo          `json:"reporter"`
	Source      moderation.Source  `json:"source"`
	Description string             `json:"description"`
	ChannelID   Snowflake          `json:"channel_id"`
	MessageID   Snowflake          `json:"message_id"`
	MessageURL  string             `json:"message_url,omitempty"`
	LogURL      string             `json:"log_url,omitempty"`
	Confirmed   bool               `json:"confirmed"`
	CreatedAt   time.Time          `json:"created_at"`
	Actions     []reportActionInfo `json:"actions"`
}

type reportActionInfo struct {
	Moderator userInfo  `json:"moderator"`
	Action    string    `json:"action"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Server) newReportInfo(r *http.Request, report dbsqlc.Report, actions []dbsqlc.ReportAction) reportInfo {
	info := reportInfo{
		ID:          report.ID,
		User:        s.userInfoOf(r, snowflake.ID(report.UserID)),
		Source:      moderation.Source(report.Source),
		Description: report.Description,
		ChannelID:   storedID(report.ChannelID),
		MessageID:   storedID(report.MessageID),
		Confirmed:   report.Confirmed,
		CreatedAt:   report.CreatedAt.Time,
		Actions:     []reportActionInfo{},
	}
	// AutoMod files its reports without a reporter.
	if report.ReporterID > 0 {
		reporter := s.userInfoOf(r, snowflake.ID(report.ReporterID))
		info.Reporter = &reporter
	}
	if report.MessageID > 0 {
		info.MessageURL = discord.MessageURL(snowflake.ID(report.GuildID), snowflake.ID(report.ChannelID), snowflake.ID(report.MessageID))
	}
	if report.LogMessageID > 0 {
		info.LogURL = discord.MessageURL(snowflake.ID(report.GuildID), snowflake.ID(report.LogChannelID), snowflake.ID(report.LogMessageID))
	}
	for _, action := range actions {
		if action.ReportID != report.ID {
			continue
		}
		info.Actions = append(info.Actions, reportActionInfo{
			Moderator: s.userInfoOf(r, snowflake.ID(action.ModeratorID)),
			Action:    action.Action,
			Reason:    action.Reason,
			CreatedAt: action.CreatedAt.Time,
		})
	}
	return info
}

// handleReports lists the guild's reports, newest first, optionally only those about one member.
func (s *Server) handleReports(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	query := r.URL.Query()
	var userID pgtype.Int8
	if raw := query.Get("user"); raw != "" {
		id, err := snowflake.Parse(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid user id")
			return
		}
		userID = pgtype.Int8{Int64: int64(id), Valid: true}
	}
	page, _ := strconv.Atoi(query.Get("page"))
	page = max(page, 0)

	reports, err := s.Database.ListReports(r.Context(), dbsqlc.ListReportsParams{
		GuildID:    int64(guild.ID),
		UserID:     userID,
		Skip:       int32(page * reportsPageSize),
		MaxResults: reportsPageSize,
	})
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to list reports", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the reports")
		return
	}
	total, err := s.Database.CountReports(r.Context(), dbsqlc.CountReportsParams{GuildID: int64(guild.ID), UserID: userID})
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to count reports", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the reports")
		return
	}
	ids := make([]int64, len(reports))
	for i, report := range reports {
		ids[i] = report.ID
	}
	actions, err := s.Database.ListReportActions(r.Context(), ids)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to list report actions", tint.Err(err))
	}

	payload := make([]reportInfo, len(reports))
	for i, report := range reports {
		payload[i] = s.newReportInfo(r, report, actions)
	}
	settings, err := s.Database.GuildSettings(r.Context(), int64(guild.ID))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load settings", tint.Err(err))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reports":   payload,
		"total":     total,
		"page_size": reportsPageSize,
		// Reports need a log channel; the page asks to set one up without it.
		"log_channel_id": storedID(settings.ModerationLogChannelID),
	})
}

// writeReport answers with the report and its actions.
func (s *Server) writeReport(w http.ResponseWriter, r *http.Request, report dbsqlc.Report) {
	actions, err := s.Database.ListReportActions(r.Context(), []int64{report.ID})
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to list report actions", tint.Err(err))
	}
	writeJSON(w, http.StatusOK, s.newReportInfo(r, report, actions))
}

func (s *Server) writeModerationError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, moderation.ErrNotFound):
		writeError(w, http.StatusNotFound, "That report doesn't exist")
	case errors.Is(err, moderation.ErrNoMessage):
		writeError(w, http.StatusBadRequest, "That report is about a member, there is no message to delete")
	case errors.Is(err, moderation.ErrDisabled):
		writeError(w, http.StatusBadRequest, "Set up a moderation log channel first")
	default:
		var restErr *rest.Error
		if errors.As(err, &restErr) {
			if rest.IsJSONErrorCode(err, rest.JSONErrorCodeLackPermissionsToPerformAction) || (restErr.Response != nil && restErr.Response.StatusCode == http.StatusForbidden) {
				writeError(w, http.StatusBadGateway, "KittyBot doesn't have permission for that. Check its role is above the member's.")
				return
			}
			if rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownMember) {
				writeError(w, http.StatusBadGateway, "That member isn't in the server any more")
				return
			}
		}
		slog.ErrorContext(r.Context(), "moderation failed", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "That didn't work: "+err.Error())
	}
}

func (s *Server) handleConfirmReport(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	reportID, ok := pathInt(r, "report")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid report id")
		return
	}
	report, err := s.Moderation.Confirm(r.Context(), guild.ID, reportID)
	if err != nil {
		s.writeModerationError(w, r, err)
		return
	}
	s.writeReport(w, r, report)
}

func (s *Server) handleDeleteReport(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	reportID, ok := pathInt(r, "report")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid report id")
		return
	}
	if err := s.Moderation.Delete(r.Context(), guild.ID, reportID); err != nil {
		s.writeModerationError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// actionBody is an action against a reported member. Durations are in seconds.
type actionBody struct {
	Action         moderation.Action `json:"action"`
	Reason         string            `json:"reason"`
	Duration       int64             `json:"duration"`
	DeleteMessages int64             `json:"delete_messages"`
}

func (s *Server) handleReportAction(w http.ResponseWriter, r *http.Request, _ *session, info login, guild guildAccess) {
	reportID, ok := pathInt(r, "report")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid report id")
		return
	}
	var body actionBody
	if !decodeJSON(w, r, &body) {
		return
	}
	if !body.Action.Valid() {
		writeError(w, http.StatusBadRequest, "Unknown action")
		return
	}
	if !guild.canModerate(body.Action) {
		writeError(w, http.StatusForbidden, "You don't have permission for that action")
		return
	}
	if len(body.Reason) > 400 {
		writeError(w, http.StatusBadRequest, "The reason can be at most 400 characters long")
		return
	}
	if body.Action == moderation.ActionTimeout && (body.Duration <= 0 || time.Duration(body.Duration)*time.Second > moderation.MaxTimeout) {
		writeError(w, http.StatusBadRequest, "A timeout lasts between a second and 28 days")
		return
	}
	report, err := s.Moderation.Act(r.Context(), guild.ID, reportID, info.User, moderation.ActionRequest{
		Action:         body.Action,
		Reason:         body.Reason,
		Duration:       time.Duration(body.Duration) * time.Second,
		DeleteMessages: time.Duration(body.DeleteMessages) * time.Second,
	})
	if err != nil {
		s.writeModerationError(w, r, err)
		return
	}
	s.writeReport(w, r, report)
}
