package backend

import (
	"crypto/hmac"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

// botList is a bot list that sends vote webhooks.
type botList struct {
	// voteCooldown is how often a user can vote there. A vote counts for one and a half cooldowns, like in the Java bot.
	voteCooldown time.Duration
	// userField is the field of the webhook body that holds the voter's id.
	userField string
}

// botLists are the bot lists KittyBot is still listed on.
var botLists = map[string]botList{
	"top_gg":               {12 * time.Hour, "user"},
	"discord_bot_list_com": {12 * time.Hour, "id"},
}

// handleVote records a vote a bot list tells us about. Voters get the perks of the bot while their vote lasts.
func (s *Server) handleVote(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("botlist")
	list, ok := botLists[name]
	if !ok {
		writeError(w, http.StatusNotFound, "botlist not found")
		return
	}
	token := s.Config.Votes.Tokens[name]
	if token == "" || !hmac.Equal([]byte(r.Header.Get("Authorization")), []byte(token)) {
		slog.ErrorContext(r.Context(), "unauthorized vote webhook", slog.String("botlist", name))
		writeError(w, http.StatusUnauthorized, "You are not authorized to use this endpoint")
		return
	}
	var body map[string]json.RawMessage
	if !decodeJSON(w, r, &body) {
		return
	}
	userID, err := voteUserID(body[list.userField])
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid user")
		return
	}
	duration := list.voteCooldown * 3 / 2
	// top.gg counts weekend votes double.
	var weekend bool
	if raw, ok := body["isWeekend"]; ok {
		_ = json.Unmarshal(raw, &weekend)
	}
	if weekend {
		duration *= 2
	}
	if err = s.Database.AddVote(r.Context(), dbsqlc.AddVoteParams{
		UserID:   int64(userID),
		Duration: pgtype.Interval{Microseconds: duration.Microseconds(), Valid: true},
	}); err != nil {
		slog.ErrorContext(r.Context(), "failed to add vote", slog.String("botlist", name), tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to add vote")
		return
	}
	slog.InfoContext(r.Context(), "received vote", slog.String("botlist", name), slog.String("user_id", userID.String()))
	w.WriteHeader(http.StatusOK)
}

// voteUserID reads a user id that a bot list sends as a string or a number.
func voteUserID(raw json.RawMessage) (snowflake.ID, error) {
	if len(raw) == 0 {
		return 0, errors.New("missing user id")
	}
	var id Snowflake
	if err := json.Unmarshal(raw, &id); err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, errors.New("missing user id")
	}
	return snowflake.ID(id), nil
}
