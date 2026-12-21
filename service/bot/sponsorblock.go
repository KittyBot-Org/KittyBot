package bot

import (
	"context"
	"log/slog"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/disgoorg/sponsorblock-plugin"
	"github.com/topi314/tint"
)

// SponsorBlock skips the parts of YouTube videos that its users marked, like sponsor reads or the talking in a music
// video. Each guild picks the kinds of parts to skip, and the Lavalink plugin needs them per player.

// applySponsorBlock tells the player's node what to skip for the guild. The node forgets it with the player, so it is
// set again whenever music is queued, and when a player moves to another node. It doesn't stop the music when it fails.
func (b *Bot) applySponsorBlock(ctx context.Context, node *disgolink.Node, guildID snowflake.ID) {
	// Without a database, as in tests, there are no settings to apply.
	if node == nil || node.SessionID() == "" || b.Database == nil {
		return
	}
	settings, err := b.Database.GuildSettings(ctx, int64(guildID))
	if err != nil {
		slog.ErrorContext(ctx, "failed to load guild settings", slog.String("guild_id", guildID.String()), tint.Err(err))
		return
	}
	categories := make([]sponsorblock.SegmentCategory, len(settings.SponsorblockCategories))
	for i, category := range settings.SponsorblockCategories {
		categories[i] = sponsorblock.SegmentCategory(category)
	}
	if err = sponsorblock.SetCategories(ctx, node.Rest, node.SessionID(), guildID, categories); err != nil {
		slog.WarnContext(ctx, "failed to set the sponsorblock categories", slog.String("guild_id", guildID.String()), slog.String("node", node.Config.Name), tint.Err(err))
	}
}

// SponsorBlockChanged applies changed categories to the guild's player, from the next song on.
func (b *Bot) SponsorBlockChanged(guildID snowflake.ID) {
	player := b.Lavalink.ExistingPlayer(guildID)
	if player == nil || player.Node == nil {
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	b.applySponsorBlock(ctx, player.Node, guildID)
}
