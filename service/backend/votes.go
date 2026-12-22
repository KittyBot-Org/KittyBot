package backend

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/internal/logwebhook"
)

// errUnauthorized is a vote webhook that doesn't come from the bot list.
var errUnauthorized = errors.New("unauthorized")

// vote is what a bot list tells us about a vote.
type vote struct {
	userID snowflake.ID
	// id is the bot list's id of the vote, empty when it sends none. A retried webhook has the same id.
	id string
	// weight is how many votes it counts for, 2 on top.gg's weekends.
	weight int
	// test is a test the bot list's dashboard sends, which gets no perks.
	test bool
	// ignore is an event that isn't about a vote.
	ignore bool
	// name and avatar are the voter's, when the bot list sends them.
	name   string
	avatar string
}

// botList is a bot list that sends vote webhooks.
type botList struct {
	// title and page name the bot list in the log, page with the bot's id.
	title string
	page  string
	// voteCooldown is how often a user can vote there. A vote counts for one and a half cooldowns, like in the Java bot.
	voteCooldown time.Duration
	// read checks that the bot list sent the webhook, with the secret from the config, and reads the vote.
	read func(header http.Header, body []byte, secret string, now time.Time) (vote, error)
}

// botLists are the bot lists KittyBot is still listed on.
var botLists = map[string]botList{
	"top_gg":               {"top.gg", "https://top.gg/bot/%s", 12 * time.Hour, readTopGGVote},
	"discord_bot_list_com": {"discordbotlist.com", "https://discordbotlist.com/bots/%s", 12 * time.Hour, readDiscordBotListVote},
}

// topGGSignatureAge is how old a top.gg signature may be, which keeps a recorded webhook from being sent again later.
const topGGSignatureAge = 5 * time.Minute

// readTopGGVote reads top.gg's v1 webhooks, see https://docs.top.gg/webhooks/overview. They are signed with the
// webhook's secret, whs_..., in x-topgg-signature: t=<unix time>,v1=<hex HMAC-SHA256 of "<t>.<body>">.
func readTopGGVote(header http.Header, body []byte, secret string, now time.Time) (vote, error) {
	var timestamp, signature string
	for _, part := range strings.Split(header.Get("x-topgg-signature"), ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch key {
		case "t":
			timestamp = value
		case "v1":
			signature = value
		}
	}
	sent, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return vote{}, errUnauthorized
	}
	if age := now.Sub(time.Unix(sent, 0)); age > topGGSignatureAge || age < -topGGSignatureAge {
		return vote{}, errUnauthorized
	}
	got, err := hex.DecodeString(signature)
	if err != nil {
		return vote{}, errUnauthorized
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return vote{}, errUnauthorized
	}

	var event struct {
		Type string `json:"type"`
		Data struct {
			ID     string `json:"id"`
			Weight int    `json:"weight"`
			User   struct {
				PlatformID jsontext.Value `json:"platform_id"`
				Name       string         `json:"name"`
				AvatarURL  string         `json:"avatar_url"`
			} `json:"user"`
		} `json:"data"`
	}
	if err = json.Unmarshal(body, &event); err != nil {
		return vote{}, err
	}
	var v vote
	switch event.Type {
	case "vote.create":
	case "webhook.test":
		v.test = true
	default:
		return vote{ignore: true}, nil
	}
	if v.userID, err = voteUserID(event.Data.User.PlatformID); err != nil {
		return vote{}, err
	}
	v.id = event.Data.ID
	v.weight = max(event.Data.Weight, 1)
	v.name = event.Data.User.Name
	v.avatar = event.Data.User.AvatarURL
	return v, nil
}

// readDiscordBotListVote reads discordbotlist.com's webhooks, see https://docs.discordbotlist.com/vote-webhooks. They
// send the secret as is in the Authorization header.
func readDiscordBotListVote(header http.Header, body []byte, secret string, _ time.Time) (vote, error) {
	if !hmac.Equal([]byte(header.Get("Authorization")), []byte(secret)) {
		return vote{}, errUnauthorized
	}
	var event struct {
		ID       jsontext.Value `json:"id"`
		Username string         `json:"username"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		return vote{}, err
	}
	userID, err := voteUserID(event.ID)
	if err != nil {
		return vote{}, err
	}
	return vote{userID: userID, weight: 1, name: event.Username}, nil
}

// handleVote records a vote a bot list tells us about. Voters get the perks of the bot while their vote lasts.
func (s *Server) handleVote(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("botlist")
	list, ok := botLists[name]
	if !ok {
		writeError(w, http.StatusNotFound, "botlist not found")
		return
	}
	secret := s.Config.Votes.Tokens[name]
	if secret == "" {
		slog.ErrorContext(r.Context(), "vote webhook for a bot list without a secret", slog.String("botlist", name))
		writeError(w, http.StatusUnauthorized, "You are not authorized to use this endpoint")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodySize))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "That is too long")
		return
	}
	v, err := list.read(r.Header, body, secret, time.Now())
	if errors.Is(err, errUnauthorized) {
		slog.ErrorContext(r.Context(), "unauthorized vote webhook", slog.String("botlist", name))
		writeError(w, http.StatusUnauthorized, "You are not authorized to use this endpoint")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid vote")
		return
	}
	if v.ignore {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	duration := list.voteCooldown * 3 / 2 * time.Duration(v.weight)
	if v.test {
		slog.InfoContext(r.Context(), "received test vote", slog.String("botlist", name), slog.String("user_id", v.userID.String()))
		w.WriteHeader(http.StatusNoContent)
		go s.logVote(context.WithoutCancel(r.Context()), list, v, duration)
		return
	}
	// The bot list sends a vote again when our answer was late, which would add its time twice.
	key := name + ":" + v.id
	if v.id != "" && s.countedVotes.has(key) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err = s.Database.AddVote(r.Context(), dbsqlc.AddVoteParams{
		UserID:   int64(v.userID),
		Duration: pgtype.Interval{Microseconds: duration.Microseconds(), Valid: true},
	}); err != nil {
		slog.ErrorContext(r.Context(), "failed to add vote", slog.String("botlist", name), tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to add vote")
		return
	}
	if v.id != "" {
		s.countedVotes.add(key)
	}
	slog.InfoContext(r.Context(), "received vote", slog.String("botlist", name), slog.String("user_id", v.userID.String()))
	w.WriteHeader(http.StatusNoContent)
	go s.logVote(context.WithoutCancel(r.Context()), list, v, duration)
}

// logVote posts the vote to the log webhook.
func (s *Server) logVote(ctx context.Context, list botList, v vote, duration time.Duration) {
	if s.Log == nil {
		return
	}
	name, avatar := v.name, v.avatar
	if name == "" || avatar == "" {
		if user, err := s.user(ctx, v.userID); err == nil {
			name = user.Username
			avatar = user.EffectiveAvatarURL()
		}
	}
	who := fmt.Sprintf("<@%s> (`%s`)", v.userID, v.userID)
	if name != "" {
		who = fmt.Sprintf("**%s** (`%s`)", logwebhook.Escape(name), v.userID)
	}
	title := "Vote"
	perks := fmt.Sprintf("%d hours", int(duration.Hours()))
	if v.weight > 1 {
		perks += ", doubled for the weekend"
	}
	if v.test {
		title = "Test vote"
		perks = "None, it's a test"
	}
	s.Log.Log(logwebhook.Event{
		Title:       title,
		Description: fmt.Sprintf("%s voted on [%s](%s)", who, list.title, fmt.Sprintf(list.page, s.ApplicationID)),
		Fields:      []discord.EmbedField{{Name: "Perks", Value: perks}},
		Thumbnail:   avatar,
	})
}

// countedVotes remembers the votes that were counted for a while, by bot list and vote id.
type countedVotes struct {
	mu    sync.Mutex
	votes map[string]time.Time
}

// countedVoteAge is how long a vote is remembered, far longer than a bot list retries a webhook.
const countedVoteAge = time.Hour

func (c *countedVotes) has(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	counted, ok := c.votes[key]
	return ok && time.Since(counted) < countedVoteAge
}

func (c *countedVotes) add(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, counted := range c.votes {
		if now.Sub(counted) >= countedVoteAge {
			delete(c.votes, k)
		}
	}
	if c.votes == nil {
		c.votes = map[string]time.Time{}
	}
	c.votes[key] = now
}

// voteUserID reads a user id that a bot list sends as a string or a number.
func voteUserID(raw jsontext.Value) (snowflake.ID, error) {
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
