package bot

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

// When a Lavalink node goes offline, its players move to another one. Without another one the bot holds on to them for a
// while, and gives them to the first node that connects. The song goes on where it was, with the queue, the filters and
// everything else.

const (
	// nodeGrace is how long a node may be gone before its players move. A short drop of only the connection doesn't
	// stop the music, and moving it would.
	nodeGrace = 2 * time.Second
	// playerHoldTime is how long the bot keeps a player without a node. After that it leaves the voice channel.
	playerHoldTime = 2 * time.Minute
	// playerMoveTimeout is how long moving one player may take, playerMoves how many move at once.
	playerMoveTimeout = 10 * time.Second
	playerMoves       = 8
	// lavaQueuePlugin is the plugin a node needs, or it has no queues.
	lavaQueuePlugin = "lavaqueue-plugin"
)

// errNoVoice is why a player can't move: Discord's side of the voice connection is gone as well.
var errNoVoice = errors.New("the player has no voice connection")

type failover struct {
	grace time.Duration
	hold  time.Duration
	// moving lets only one node's players move at a time.
	moving sync.Mutex

	mu sync.Mutex
	// ready are the nodes that can take players: connected, and done with the players they had before.
	ready map[*disgolink.Node]bool
	// retired are the nodes that were replaced by a new connection, see replaceNode.
	retired map[*disgolink.Node]bool
	// held are the players waiting for a node, with the timer that gives up on them.
	held map[snowflake.ID]*time.Timer
}

// usable is whether the node is online and has its players.
func (f *failover) usable(node *disgolink.Node) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return node != nil && f.ready[node]
}

func (f *failover) setUsable(node *disgolink.Node, usable bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !usable || f.retired[node] {
		delete(f.ready, node)
		return
	}
	if f.ready == nil {
		f.ready = map[*disgolink.Node]bool{}
	}
	f.ready[node] = true
}

// best is the usable node with the least to do besides except, nil when there is none.
func (f *failover) best(except *disgolink.Node) *disgolink.Node {
	f.mu.Lock()
	defer f.mu.Unlock()
	var best *disgolink.Node
	for node := range f.ready {
		if node != except && node.Status() == disgolink.StatusConnected && (best == nil || node.Stats().Better(best.Stats())) {
			best = node
		}
	}
	return best
}

func (f *failover) retire(node *disgolink.Node) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.retired == nil {
		f.retired = map[*disgolink.Node]bool{}
	}
	f.retired[node] = true
	delete(f.ready, node)
}

func (f *failover) isRetired(node *disgolink.Node) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.retired[node]
}

func (f *failover) isHeld(guildID snowflake.ID) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.held[guildID] != nil
}

// release stops waiting for a node for the guild's player. It is false when nothing waited.
func (f *failover) release(guildID snowflake.ID) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	timer := f.held[guildID]
	if timer == nil {
		return false
	}
	timer.Stop()
	delete(f.held, guildID)
	return true
}

// nodeWatcher tells the bot when the connection to a node drops, which disgolink only tells plugins.
type nodeWatcher struct{ b *Bot }

func (nodeWatcher) Name() string    { return "kittybot-node-watcher" }
func (nodeWatcher) Version() string { return "1" }

func (nodeWatcher) OnNodeOpen(*disgolink.Node)        {}
func (nodeWatcher) OnNewPlayer(*disgolink.Player)     {}
func (nodeWatcher) OnDestroyPlayer(*disgolink.Player) {}

func (w nodeWatcher) OnNodeClose(node *disgolink.Node) {
	w.b.failover.setUsable(node, false)
	// disgolink holds its locks while it calls this.
	go w.b.onNodeOffline(node, time.Now())
}

// onNodeOffline moves the players of a node that went offline at the given time.
func (b *Bot) onNodeOffline(node *disgolink.Node, at time.Time) {
	if b.ctx.Err() != nil || b.failover.isRetired(node) {
		return
	}
	logger := slog.With(slog.String("node", node.Config.Name))
	logger.Warn("lavalink node went offline")
	// The music stopped with the node. If only the connection dropped, the node tells the position when it is back.
	for _, player := range b.playersOn(node) {
		b.playheads.freeze(player.GuildID, b.songPositionAt(player, at))
	}
	time.Sleep(b.failover.grace)

	b.failover.moving.Lock()
	defer b.failover.moving.Unlock()
	if b.ctx.Err() != nil || node.Status() == disgolink.StatusConnected {
		// It is back already, and onLavalinkReady takes care of its players.
		return
	}
	players := b.playersOn(node)
	if len(players) == 0 {
		return
	}
	target := b.failover.best(node)
	if target == nil {
		logger.Warn("no other lavalink node is online, waiting for one", slog.Int("players", len(players)), slog.Duration("timeout", b.failover.hold))
		for _, player := range players {
			b.holdPlayer(player)
		}
		return
	}
	if moved := b.movePlayers(target, players, false); len(moved) > 0 {
		go b.replaceNode(node, moved)
	}
}

// playersOn lists the players of a node.
func (b *Bot) playersOn(node *disgolink.Node) []*disgolink.Player {
	// Copy the players first: disgolink holds its players lock while iterating.
	var players []*disgolink.Player
	for player := range b.Lavalink.Players() {
		if player.Node == node {
			players = append(players, player)
		}
	}
	return players
}

// waitingPlayers lists the players that need a node.
func (b *Bot) waitingPlayers() []*disgolink.Player {
	var players []*disgolink.Player
	for player := range b.Lavalink.Players() {
		if player.Node == nil || b.failover.isHeld(player.GuildID) {
			players = append(players, player)
		}
	}
	return players
}

// holdPlayer keeps a player until a node is there, or gives up on it after a while.
func (b *Bot) holdPlayer(player *disgolink.Player) {
	guildID := player.GuildID
	b.failover.mu.Lock()
	if b.failover.held == nil {
		b.failover.held = map[snowflake.ID]*time.Timer{}
	}
	if b.failover.held[guildID] == nil {
		b.failover.held[guildID] = time.AfterFunc(b.failover.hold, func() { b.giveUpPlayer(guildID) })
	}
	b.failover.mu.Unlock()
	b.PlayerChanged(guildID)
}

// giveUpPlayer ends a player no node took in time.
func (b *Bot) giveUpPlayer(guildID snowflake.ID) {
	// Not while a node takes the waiting players right now.
	b.failover.moving.Lock()
	defer b.failover.moving.Unlock()
	if b.ctx.Err() != nil || !b.failover.release(guildID) {
		return
	}
	slog.Warn("no lavalink node came back in time, stopping the player", slog.String("guild_id", guildID.String()))
	b.dropPlayer(guildID)
}

// dropPlayer forgets a player and leaves its voice channel, without asking the node, which doesn't have it anymore.
func (b *Bot) dropPlayer(guildID snowflake.ID) {
	b.forgetPlayer(guildID)
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	if err := b.Discord.UpdateVoiceState(ctx, guildID, nil, false, false); err != nil {
		slog.ErrorContext(ctx, "failed to leave the voice channel", slog.String("guild_id", guildID.String()), tint.Err(err))
	}
	b.PlayerStopped(guildID)
	b.PlayerChanged(guildID)
}

// forgetPlayer drops everything the bot knows about a guild's player.
func (b *Bot) forgetPlayer(guildID snowflake.ID) {
	b.failover.release(guildID)
	b.Lavalink.RemovePlayer(guildID)
	b.playheads.drop(guildID)
	b.queues.drop(guildID)
	b.channels.Delete(guildID)
	b.clearVoiceStatus(guildID)
	b.resetTimeout(guildID)
	b.resetAutoplay(guildID)
}

// DestroyPlayer stops the guild's player. It also works for one whose node is offline.
func (b *Bot) DestroyPlayer(ctx context.Context, player *disgolink.Player) error {
	if b.failover.usable(player.Node) {
		if err := player.Destroy(ctx); err != nil {
			return err
		}
	}
	b.forgetPlayer(player.GuildID)
	return nil
}

// movePlayers gives the players to a node, and returns those that are there now. One that can't move waits for the next
// node, or ends when there is no voice connection to bring along. playing is whether they still play on their old node.
func (b *Bot) movePlayers(target *disgolink.Node, players []*disgolink.Player, playing bool) []snowflake.ID {
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		moved []snowflake.ID
		limit = make(chan struct{}, playerMoves)
	)
	for _, player := range players {
		wg.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()
			guildID := player.GuildID
			if b.Lavalink.ExistingPlayer(guildID) != player {
				// Stopped meanwhile.
				return
			}
			logger := slog.With(slog.String("guild_id", guildID.String()), slog.String("node", target.Config.Name))
			err := b.movePlayer(target, player, playing)
			switch {
			case errors.Is(err, errNoVoice):
				logger.Warn("stopping a player without a voice connection")
				b.dropPlayer(guildID)
			case err != nil:
				logger.Error("failed to move a player, waiting for another node", tint.Err(err))
				b.holdPlayer(player)
			default:
				b.failover.release(guildID)
				b.PlayerChanged(guildID)
				mu.Lock()
				moved = append(moved, guildID)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	slog.Info("moved players to a lavalink node", slog.String("node", target.Config.Name), slog.Int("players", len(moved)), slog.Int("total", len(players)))
	return moved
}

// movePlayer makes the player on target what it was on its node. With playing, it ends there right before target takes
// the voice connection, which only one of them can have.
func (b *Bot) movePlayer(target *disgolink.Node, player *disgolink.Player, playing bool) error {
	ctx, cancel := context.WithTimeout(b.ctx, playerMoveTimeout)
	defer cancel()

	// Updating the player takes over what the node answers, so remember how it was.
	track, voice, paused, before := player.Track, player.Voice, player.Paused, player.Node
	endBefore := func() {
		if !playing {
			return
		}
		if err := before.Rest.DestroyPlayer(ctx, player.GuildID); err != nil && !IsNotFound(err) {
			slog.WarnContext(ctx, "failed to end a player that moves away", slog.String("guild_id", player.GuildID.String()), tint.Err(err))
		}
	}
	if track == nil {
		// Nothing plays. The next song joins the voice channel again when there is no connection.
		player.Node = target
		if voice.Token == "" || voice.Endpoint == "" || voice.SessionID == "" {
			player.Voice = lavalink.VoiceState{}
			endBefore()
			return nil
		}
		endBefore()
		if err := player.Update(ctx, disgolink.WithVoice(voice), disgolink.WithVolume(player.Volume), disgolink.WithPaused(paused), disgolink.WithFilters(player.Filters)); err != nil {
			player.Node, player.Voice = before, voice
			return err
		}
		b.applySponsorBlock(ctx, target, player.GuildID)
		return nil
	}
	rejoins := false
	if voice.Token == "" || voice.Endpoint == "" || voice.SessionID == "" {
		// Lavalink said that the connection is gone. The bot can join again if it knows where.
		channelID, ok := b.lastChannel(player)
		if !ok {
			return errNoVoice
		}
		voice, rejoins = lavalink.VoiceState{ChannelID: channelID}, true
	}

	position := b.SongPosition(player)
	b.playheads.startAt(player.GuildID, position)
	player.Node = target
	// It plays without a voice connection first, so nothing is heard yet. LavaQueue starts the next song when it gets a
	// queue while nothing plays, which is also what it takes a paused song for.
	err := player.Update(ctx,
		disgolink.WithVolume(player.Volume),
		disgolink.WithFilters(player.Filters),
		disgolink.WithTrack(*track),
		disgolink.WithPosition(position),
		disgolink.WithPaused(false),
	)
	if err == nil {
		player.Track = track
		b.moved(player, position)
		// The node has the player only now. The song that moves keeps its sponsors, the next ones skip them.
		b.applySponsorBlock(ctx, target, player.GuildID)
		if queue, ok := b.queues.get(player.GuildID); ok {
			if _, queueErr := lavaqueue.UpdateQueue(ctx, target, player.GuildID, queueUpdate(queue)); queueErr != nil {
				// The song is worth more than its queue.
				slog.ErrorContext(ctx, "failed to move a queue", slog.String("guild_id", player.GuildID.String()), tint.Err(queueErr))
			}
		}
		err = player.Update(ctx, disgolink.WithPaused(paused))
	}
	if err != nil {
		// Back to how it was, for the next try.
		player.Node, player.Track, player.Voice, player.Paused = before, track, voice, paused
		b.playheads.freeze(player.GuildID, position)
		return err
	}
	endBefore()
	if !rejoins {
		// Lavalink connects right away, and says so when Discord doesn't take the connection anymore.
		if err = player.Update(ctx, disgolink.WithVoice(voice)); err != nil {
			slog.WarnContext(ctx, "the voice connection of a moved player is gone, joining again", slog.String("guild_id", player.GuildID.String()), tint.Err(err))
			rejoins = true
		}
	}
	if rejoins {
		player.Voice = lavalink.VoiceState{ChannelID: voice.ChannelID}
		go b.rejoinVoice(player.GuildID)
		return nil
	}
	// The gateway may have restarted as well.
	go b.recoverVoice(player.GuildID)
	return nil
}

// replaceNode connects to a node anew after its players moved away. If it only lost the connection, its session would
// otherwise come back with those players, and disgolink would take its events about them for the moved ones'.
func (b *Bot) replaceNode(node *disgolink.Node, moved []snowflake.ID) {
	b.reconnectNode(node)

	// The node forgets the session by itself after a while. Until then it may still play.
	for _, guildID := range moved {
		ctx, cancel := context.WithTimeout(b.ctx, 3*time.Second)
		err := node.Rest.DestroyPlayer(ctx, guildID)
		cancel()
		if err != nil {
			// It is really gone.
			return
		}
	}
}

// reconnectNode gives up the connection to a node and its session, and connects anew.
func (b *Bot) reconnectNode(node *disgolink.Node) {
	b.failover.retire(node)
	// This waits for an attempt to connect that is under way.
	node.Close()
	b.Lavalink.RemoveNode(node.Config.Name)

	config := node.Config
	config.SessionID = ""
	go b.addLavalinkNode(config)
}

// MoveNodePlayers moves the players of a node that works to another one, like before restarting it. Without a target it
// takes the one with the least to do. It returns how many players the node had, and how many of them moved. The others
// wait for a node, which is their old one as soon as it is connected again. The error is a *botwire.Error to show.
func (b *Bot) MoveNodePlayers(from *disgolink.Node, target *disgolink.Node) (moved int, total int, err error) {
	b.failover.moving.Lock()
	defer b.failover.moving.Unlock()
	if !b.failover.usable(from) {
		return 0, 0, playerError(botwire.ErrorNoPlayer, "%s is offline, its players move by themselves", from.Config.Name)
	}
	if target == nil {
		if target = b.failover.best(from); target == nil {
			return 0, 0, playerError(botwire.ErrorNoPlayer, "There is no other node online")
		}
	}
	if target == from {
		return 0, 0, playerError(botwire.ErrorBadRequest, "The players are on %s already", from.Config.Name)
	}
	if !b.failover.usable(target) || target.Status() != disgolink.StatusConnected {
		return 0, 0, playerError(botwire.ErrorNoPlayer, "%s is offline", target.Config.Name)
	}
	players := b.playersOn(from)
	if len(players) == 0 {
		return 0, 0, nil
	}
	// The copies can be a moment behind, and here the node can still tell.
	var wg sync.WaitGroup
	limit := make(chan struct{}, playerMoves)
	for _, player := range players {
		wg.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()
			b.copyQueue(player.GuildID)
		})
	}
	wg.Wait()

	slog.Info("moving all players off a lavalink node", slog.String("node", from.Config.Name), slog.String("target", target.Config.Name), slog.Int("players", len(players)))
	// disgolink would take what the node says about the ended players for the moved ones', so stop listening to it first.
	// The music plays on there until each player moves.
	b.reconnectNode(from)
	// Some may have come while the queues were copied.
	players = b.playersOn(from)
	done := b.movePlayers(target, players, true)
	for _, player := range players {
		if slices.Contains(done, player.GuildID) {
			continue
		}
		// Whoever takes it next starts it again.
		ctx, cancel := context.WithTimeout(b.ctx, 3*time.Second)
		if err := from.Rest.DestroyPlayer(ctx, player.GuildID); err != nil && !IsNotFound(err) {
			slog.WarnContext(ctx, "failed to end a player that couldn't move", slog.String("guild_id", player.GuildID.String()), tint.Err(err))
		}
		cancel()
	}
	return len(done), len(players), nil
}

// hasLavaQueue is whether the node has the plugin for the queues. When it can't tell, it counts as having it.
func hasLavaQueue(ctx context.Context, node *disgolink.Node) bool {
	info, err := node.Rest.Info(ctx)
	if err != nil {
		slog.WarnContext(ctx, "failed to get the plugins of a lavalink node", slog.String("node", node.Config.Name), tint.Err(err))
		return true
	}
	return slices.ContainsFunc(info.Plugins, func(plugin lavalink.Plugin) bool { return strings.EqualFold(plugin.Name, lavaQueuePlugin) })
}
