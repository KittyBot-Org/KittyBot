package backend

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

// overview is the start page of a guild's dashboard: a few numbers about the guild, and what the user's access lets
// them see of KittyBot's setup there. Fields the user can't see are left out.
type overview struct {
	MemberCount int       `json:"member_count"`
	CreatedAt   time.Time `json:"created_at"`
	// JoinedAt is when KittyBot joined the guild.
	JoinedAt     time.Time `json:"joined_at"`
	BoostTier    int       `json:"boost_tier"`
	Boosts       int       `json:"boosts"`
	Tags         int       `json:"tags"`
	PublishedTag int       `json:"published_tags"`

	Reports *overviewReports `json:"reports,omitempty"`
	Setup   *overviewSetup   `json:"setup,omitempty"`
}

type overviewReports struct {
	Enabled bool  `json:"enabled"`
	Open    int64 `json:"open"`
	Total   int64 `json:"total"`
}

// overviewSetup is what an admin may want to fix.
type overviewSetup struct {
	JoinMessages        bool `json:"join_messages"`
	LeaveMessages       bool `json:"leave_messages"`
	AnnouncementChannel bool `json:"announcement_channel"`
	DJRole              bool `json:"dj_role"`
	RoleSaver           bool `json:"role_saver"`
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	ctx := r.Context()
	result := overview{
		MemberCount: guild.Guild.MemberCount,
		CreatedAt:   guild.Guild.CreatedAt(),
		JoinedAt:    guild.Guild.JoinedAt,
		BoostTier:   int(guild.Guild.PremiumTier),
		Boosts:      guild.Guild.PremiumSubscriptionCount,
	}

	tags, err := s.Database.ListTags(ctx, int64(guild.ID))
	if err != nil {
		slog.ErrorContext(ctx, "failed to list tags", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the overview")
		return
	}
	result.Tags = len(tags)
	for _, tag := range tags {
		if tag.CommandID > 0 {
			result.PublishedTag++
		}
	}

	if guild.Access >= accessModerator {
		settings, err := s.Database.GuildSettings(ctx, int64(guild.ID))
		if err != nil {
			slog.ErrorContext(ctx, "failed to load settings", tint.Err(err))
			writeError(w, http.StatusInternalServerError, "Failed to load the overview")
			return
		}
		total, err := s.Database.CountReports(ctx, dbsqlc.CountReportsParams{GuildID: int64(guild.ID), UserID: pgtype.Int8{}})
		if err != nil {
			slog.ErrorContext(ctx, "failed to count reports", tint.Err(err))
			writeError(w, http.StatusInternalServerError, "Failed to load the overview")
			return
		}
		open, err := s.Database.CountOpenReports(ctx, int64(guild.ID))
		if err != nil {
			slog.ErrorContext(ctx, "failed to count reports", tint.Err(err))
			writeError(w, http.StatusInternalServerError, "Failed to load the overview")
			return
		}
		result.Reports = &overviewReports{Enabled: settings.ModerationLogChannelID > 0, Open: open, Total: total}

		if guild.Access >= accessAdmin {
			result.Setup = &overviewSetup{
				JoinMessages:        settings.JoinMessagesEnabled,
				LeaveMessages:       settings.LeaveMessagesEnabled,
				AnnouncementChannel: settings.AnnouncementChannelID > 0,
				DJRole:              settings.DjRoleID > 0,
				RoleSaver:           settings.RoleSaverEnabled,
			}
		}
	}
	writeJSON(w, http.StatusOK, result)
}
