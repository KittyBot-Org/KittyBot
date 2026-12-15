package bot

import (
	"context"
	"log/slog"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

// lavalinkResumeTimeout is how long Lavalink keeps a session and its players alive after the bot disconnects.
const lavalinkResumeTimeout = 60 * time.Second

// onLavalinkReady keeps a node's session resumable across bot restarts.
// It saves the session ID right away, so it survives a crash, and enables resuming for new sessions.
// For a resumed session it restores the players, since the bot starts without any.
// For a new session it recreates the players the bot still has, since Lavalink lost them with the old session.
func (b *Bot) onLavalinkReady(e *disgolink.ReadyEvent) {
	node := e.Node()
	logger := slog.With(slog.String("node", node.Config.Name), slog.String("session_id", e.SessionID))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := b.Database.UpsertLavalinkNode(ctx, dbsqlc.UpsertLavalinkNodeParams{
		Name:      node.Config.Name,
		SessionID: pgtype.Text{String: e.SessionID, Valid: true},
	}); err != nil {
		logger.Error("failed to save lavalink session id", tint.Err(err))
	}

	if e.Resumed {
		b.restoreLavalinkPlayers(ctx, node, logger)
		return
	}

	resuming := true
	timeout := int(lavalinkResumeTimeout.Seconds())
	if _, err := node.Rest.UpdateSession(ctx, lavalink.SessionUpdate{
		Resuming: &resuming,
		Timeout:  &timeout,
	}); err != nil {
		logger.Error("failed to enable lavalink session resuming", tint.Err(err))
	} else {
		logger.Info("enabled lavalink session resuming", slog.Duration("timeout", lavalinkResumeTimeout))
	}

	b.recreateLavalinkPlayers(ctx, node, logger)
}

// recreateLavalinkPlayers sends the players the bot still has to a node's new session.
// This happens when the bot reconnects after the old session expired or Lavalink restarted.
// The current song continues where it was; the lavaqueue queue was lost with the old session.
func (b *Bot) recreateLavalinkPlayers(ctx context.Context, node *disgolink.Node, logger *slog.Logger) {
	// Copy the players first: disgolink holds its players lock while iterating.
	var players []*disgolink.Player
	for player := range b.Lavalink.Players() {
		if player.Node == node {
			players = append(players, player)
		}
	}

	var recreated int
	for _, player := range players {
		playerLogger := logger.With(slog.String("guild", player.GuildID.String()))
		voice := player.Voice
		if voice.Token == "" || voice.Endpoint == "" || voice.SessionID == "" {
			// Without a voice connection there is nothing to restore; the next play joins voice again.
			player.Voice = lavalink.VoiceState{}
			continue
		}

		opts := []disgolink.PlayerUpdateOpt{
			disgolink.WithVoice(voice),
			disgolink.WithVolume(player.Volume),
			disgolink.WithPaused(player.Paused),
			disgolink.WithFilters(player.Filters),
		}
		if player.Track != nil {
			position := b.SongPosition(player)
			b.playheads.startAt(player.GuildID, position)
			opts = append(opts, disgolink.WithTrack(*player.Track), disgolink.WithPosition(position))
		}
		if err := player.Update(ctx, opts...); err != nil {
			// Forget the voice connection, so the next play joins voice again instead of playing into nothing.
			player.Voice = lavalink.VoiceState{}
			playerLogger.Error("failed to recreate lavalink player", tint.Err(err))
			continue
		}
		recreated++
		// The voice connection is as old as the session, and the gateway may have restarted since.
		go b.recoverVoice(player.GuildID)
	}
	if len(players) > 0 {
		logger.Info("recreated lavalink players", slog.Int("players", recreated), slog.Int("total", len(players)))
	}
}

// restoreLavalinkPlayers makes the client's players those of a resumed session: it loads them, and forgets the ones that
// ended while the bot was away.
func (b *Bot) restoreLavalinkPlayers(ctx context.Context, node *disgolink.Node, logger *slog.Logger) {
	players, err := node.Rest.Players(ctx)
	if err != nil {
		logger.Error("failed to restore lavalink players", tint.Err(err))
		return
	}
	alive := make(map[snowflake.ID]bool, len(players))
	for _, p := range players {
		alive[p.GuildID] = true
		player := b.Lavalink.PlayerOnNode(node, p.GuildID)
		player.Track = p.Track
		player.Volume = p.Volume
		player.Paused = p.Paused
		player.State = p.State
		player.Voice = p.Voice
		player.Filters = p.Filters
		// The gateway may have restarted with the bot, like in a deploy.
		go b.recoverVoice(p.GuildID)
	}
	// Copy the players first: disgolink holds its players lock while iterating.
	var ended []snowflake.ID
	for player := range b.Lavalink.Players() {
		// One without a song may be about to start its first.
		if player.Node == node && player.Track != nil && !alive[player.GuildID] {
			ended = append(ended, player.GuildID)
		}
	}
	for _, guildID := range ended {
		b.Lavalink.RemovePlayer(guildID)
		// It edits messages, and this runs before the node's next event is read.
		go b.PlayerStopped(guildID)
		b.PlayerChanged(guildID)
	}
	logger.Info("restored lavalink players", slog.Int("players", len(players)), slog.Int("ended", len(ended)))
}
