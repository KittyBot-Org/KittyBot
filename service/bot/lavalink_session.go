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
// Then the node takes the players that wait for one.
func (b *Bot) onLavalinkReady(e *disgolink.ReadyEvent) {
	node := e.Node()
	if b.failover.isRetired(node) {
		return
	}
	logger := slog.With(slog.String("node", node.Config.Name), slog.String("session_id", e.SessionID))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if !hasLavaQueue(ctx, node) {
		logger.Error("this lavalink node has no LavaQueue plugin, which the queues need, so it isn't used")
		// disgolink waits for this event, so close the node after it.
		go func() {
			b.failover.retire(node)
			node.Close()
			b.Lavalink.RemoveNode(node.Config.Name)
		}()
		return
	}

	if err := b.saveLavalinkSession(ctx, node.Config.Name, e.SessionID); err != nil {
		logger.Error("failed to save lavalink session id", tint.Err(err))
	}

	if !e.Resumed {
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
	}

	b.failover.moving.Lock()
	defer b.failover.moving.Unlock()
	if e.Resumed {
		b.restoreLavalinkPlayers(ctx, node, logger)
	} else if players := b.playersOn(node); len(players) > 0 {
		// The current song continues where it was, with the copy of its queue.
		b.movePlayers(node, players, false)
	}
	b.failover.setUsable(node, true)
	for _, player := range b.playersOn(node) {
		b.copyQueueSoon(player.GuildID)
	}
	if waiting := b.waitingPlayers(); len(waiting) > 0 {
		b.movePlayers(node, waiting, false)
	}
}

// saveLavalinkSession saves the session to resume after a restart. Every bot has its own on each node.
func (b *Bot) saveLavalinkSession(ctx context.Context, node string, sessionID string) error {
	if b.saveSession != nil {
		return b.saveSession(node, sessionID)
	}
	return b.Database.UpsertLavalinkNode(ctx, dbsqlc.UpsertLavalinkNodeParams{
		Name:      node,
		Bot:       b.name(),
		SessionID: pgtype.Text{String: sessionID, Valid: true},
	})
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
		if player.Node != node && player.Node != nil {
			// It moved to another node while this one was gone.
			if err = node.Rest.DestroyPlayer(ctx, p.GuildID); err != nil {
				logger.Error("failed to end a player that moved away", slog.String("guild_id", p.GuildID.String()), tint.Err(err))
			}
			continue
		}
		player.Node = node
		player.Track = p.Track
		player.Volume = p.Volume
		player.Paused = p.Paused
		player.State = p.State
		player.Voice = p.Voice
		player.Filters = p.Filters
		if p.Voice.ChannelID != 0 {
			b.channels.Store(p.GuildID, p.Voice.ChannelID)
		}
		b.failover.release(p.GuildID)
		b.playheads.unfreeze(p.GuildID)
		b.PlayerChanged(p.GuildID)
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
		b.forgetPlayer(guildID)
		// It edits messages, and this runs before the node's next event is read.
		go b.PlayerStopped(guildID)
		b.PlayerChanged(guildID)
	}
	logger.Info("restored lavalink players", slog.Int("players", len(players)), slog.Int("ended", len(ended)))
}
