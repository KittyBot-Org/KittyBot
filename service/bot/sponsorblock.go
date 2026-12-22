package bot

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/disgoorg/sponsorblock-plugin"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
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

// trackSegments are the parts SponsorBlock skips of the song that played when they loaded.
type trackSegments struct {
	encoded  string
	segments []botwire.Segment
}

// onSegmentsLoaded keeps the segments of the playing song.
func (b *Bot) onSegmentsLoaded(player *disgolink.Player, guildID snowflake.ID, segments []sponsorblock.Segment) {
	if player == nil || player.Track == nil {
		return
	}
	loaded := make([]botwire.Segment, len(segments))
	for i, segment := range segments {
		loaded[i] = botwire.Segment{
			Category: string(segment.Category),
			Label:    botwire.SponsorBlockLabel(string(segment.Category)),
			Start:    segment.Start.Milliseconds(),
			End:      segment.End.Milliseconds(),
		}
	}
	slices.SortFunc(loaded, func(a, b botwire.Segment) int { return cmp.Compare(a.Start, b.Start) })
	b.segments.Store(guildID, trackSegments{encoded: player.Track.Encoded, segments: loaded})
}

// onSegmentSkipped notes that the player is at the end of the skipped segment. The node seeks there on its own, and only
// tells the new position with its next update.
func (b *Bot) onSegmentSkipped(player *disgolink.Player, segment sponsorblock.Segment) {
	if player == nil || player.Track == nil {
		return
	}
	b.moved(player, segment.End)
}

// Segments are the parts of the playing song SponsorBlock skips, none when it skips none or they didn't load yet.
func (b *Bot) Segments(player *disgolink.Player) []botwire.Segment {
	if player == nil || player.Track == nil {
		return nil
	}
	stored, ok := b.segments.Load(player.GuildID)
	if !ok {
		return nil
	}
	found := stored.(trackSegments)
	if found.encoded != player.Track.Encoded {
		return nil
	}
	return found.segments
}
