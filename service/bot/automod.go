package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/moderation"
)

// autoModDedupe is how long the actions of one AutoMod hit count as the same hit.
// A rule with several actions, like blocking the message and timing the member out, sends an event for each.
const autoModDedupe = 10 * time.Second

type autoModHit struct {
	guildID snowflake.ID
	userID  snowflake.ID
	ruleID  snowflake.ID
	content string
}

var (
	autoModMu   sync.Mutex
	autoModSeen = map[autoModHit]time.Time{}
)

// seenAutoModHit reports whether the hit was reported already, and remembers it otherwise.
func seenAutoModHit(hit autoModHit) bool {
	autoModMu.Lock()
	defer autoModMu.Unlock()
	now := time.Now()
	for key, at := range autoModSeen {
		if now.Sub(at) > autoModDedupe {
			delete(autoModSeen, key)
		}
	}
	if _, ok := autoModSeen[hit]; ok {
		return true
	}
	autoModSeen[hit] = now
	return false
}

// onAutoModeration files a report for what AutoMod caught, so moderators see it next to the members' reports.
func (b *Bot) onAutoModeration(e *events.AutoModerationActionExecution) {
	if seenAutoModHit(autoModHit{guildID: e.GuildID, userID: e.UserID, ruleID: e.RuleID, content: e.Content}) {
		return
	}

	var lines []string
	switch e.Action.Type {
	case discord.AutoModerationActionTypeBlockMessage:
		lines = append(lines, "AutoMod blocked a message.")
	case discord.AutoModerationActionTypeTimeout:
		lines = append(lines, "AutoMod timed the member out.")
	case discord.AutoModerationActionTypeBlockMemberInteraction:
		lines = append(lines, "AutoMod blocked the member from interacting.")
	default:
		lines = append(lines, "AutoMod flagged a message.")
	}
	if e.MatchedKeywords != nil && *e.MatchedKeywords != "" {
		lines = append(lines, fmt.Sprintf("Matched keyword: %s", *e.MatchedKeywords))
	}
	if e.MatchedContent != nil && *e.MatchedContent != "" {
		lines = append(lines, fmt.Sprintf("Matched content: %s", *e.MatchedContent))
	}
	// The content only comes with the Message Content intent, which the bot doesn't request.
	if e.Content != "" {
		lines = append(lines, "", e.Content)
	}

	report := moderation.NewReport{
		GuildID:     e.GuildID,
		UserID:      e.UserID,
		Source:      moderation.SourceAutoMod,
		Description: strings.Join(lines, "\n"),
	}
	if e.ChannelID != nil {
		report.ChannelID = *e.ChannelID
	}
	if e.MessageID != nil {
		report.MessageID = *e.MessageID
	}

	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	if _, err := b.Moderation.Create(ctx, report); err != nil && !errors.Is(err, moderation.ErrDisabled) {
		slog.Error("failed to report automod hit", slog.String("guild_id", e.GuildID.String()), tint.Err(err))
	}
}
