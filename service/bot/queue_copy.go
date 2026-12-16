package bot

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
)

// Lavalink keeps the queues, and they are gone with the node. So the bot copies a queue whenever something about its
// player changed, to bring it along when the player has to move to another node. The history isn't copied: there is no
// way to give it to a node.

// queueCopyDelay collects the changes of one action into one copy.
const queueCopyDelay = 250 * time.Millisecond

type queueCopies struct {
	mu     sync.Mutex
	queues map[snowflake.ID]lavaqueue.Queue
	// pending marks the guilds whose queue is about to be copied.
	pending map[snowflake.ID]bool
}

func (c *queueCopies) get(guildID snowflake.ID) (lavaqueue.Queue, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	queue, ok := c.queues[guildID]
	queue.Tracks = slices.Clone(queue.Tracks)
	return queue, ok
}

func (c *queueCopies) set(guildID snowflake.ID, queue lavaqueue.Queue) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.queues == nil {
		c.queues = map[snowflake.ID]lavaqueue.Queue{}
	}
	c.queues[guildID] = queue
}

func (c *queueCopies) drop(guildID snowflake.ID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.queues, guildID)
}

// begin is whether to copy the guild's queue soon, false when that is planned already.
func (c *queueCopies) begin(guildID snowflake.ID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending[guildID] {
		return false
	}
	if c.pending == nil {
		c.pending = map[snowflake.ID]bool{}
	}
	c.pending[guildID] = true
	return true
}

func (c *queueCopies) end(guildID snowflake.ID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, guildID)
}

// copyQueueSoon copies the guild's queue after a change.
func (b *Bot) copyQueueSoon(guildID snowflake.ID) {
	if !b.queues.begin(guildID) {
		return
	}
	go func() {
		time.Sleep(queueCopyDelay)
		// A change while the queue is read copies it again.
		b.queues.end(guildID)
		b.copyQueue(guildID)
	}()
}

func (b *Bot) copyQueue(guildID snowflake.ID) {
	player := b.Lavalink.ExistingPlayer(guildID)
	if player == nil {
		b.queues.drop(guildID)
		return
	}
	// A node that is gone, or came back without its players, has nothing to copy. The last copy is what counts then.
	node := player.Node
	if !b.failover.usable(node) {
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	queue, err := lavaqueue.GetQueue(ctx, node, guildID)
	if err != nil || !b.failover.usable(node) || player.Node != node {
		return
	}
	b.queues.set(guildID, *queue)
}

// queueUpdate is what gives a copied queue to a node.
func queueUpdate(queue lavaqueue.Queue) lavaqueue.QueueUpdate {
	tracks := make([]lavaqueue.QueueTrack, len(queue.Tracks))
	for i, track := range queue.Tracks {
		tracks[i] = lavaqueue.QueueTrack{Encoded: track.Encoded, UserData: track.UserData}
	}
	update := lavaqueue.QueueUpdate{Tracks: &tracks}
	if queue.Type != "" {
		update.Type = &queue.Type
	}
	return update
}

// queueTracks are the tracks in the copy of the guild's queue.
func (c *queueCopies) tracks(guildID snowflake.ID) []lavalink.Track {
	queue, _ := c.get(guildID)
	return queue.Tracks
}
