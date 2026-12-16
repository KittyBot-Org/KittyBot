package bot

import (
	"context"
	"net/http"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
)

// RemoveQueueTrack removes the queue track at index. The error is a 404, see IsNotFound, when there is none.
func RemoveQueueTrack(ctx context.Context, node *disgolink.Node, guildID snowflake.ID, index int) error {
	queue, err := lavaqueue.GetQueue(ctx, node, guildID)
	if err != nil {
		return err
	}
	// The plugin answers with a 500 for an index that isn't in the queue.
	if index < 0 || index >= len(queue.Tracks) {
		return lavalink.Error{Status: http.StatusNotFound, Message: "That song isn't in the queue anymore"}
	}
	return lavaqueue.RemoveQueueTrack(ctx, node, guildID, index)
}

// setQueue replaces the queue's tracks, keeping who requested them.
func setQueue(ctx context.Context, node *disgolink.Node, guildID snowflake.ID, tracks []lavalink.Track) error {
	queueTracks := make([]lavaqueue.QueueTrack, len(tracks))
	for i, track := range tracks {
		queueTracks[i] = lavaqueue.QueueTrack{Encoded: track.Encoded, UserData: track.UserData}
	}
	_, err := lavaqueue.UpdateQueue(ctx, node, guildID, lavaqueue.QueueUpdate{Tracks: &queueTracks})
	return err
}

// SkipTrack plays the next track of the queue and returns it. With an empty queue it ends the playing track, as if it ran
// out, and returns nil. The error is a 404, see IsNotFound, when nothing is playing either.
func SkipTrack(ctx context.Context, player *disgolink.Player) (*lavalink.Track, error) {
	track, err := lavaqueue.QueueNextTrack(ctx, player.Node, player.GuildID, 1)
	if err == nil {
		return track, nil
	}
	if !IsNotFound(err) || player.Track == nil {
		return nil, err
	}
	// A player that stays paused would keep what is queued next paused too.
	if err = player.Update(ctx, disgolink.WithNullTrack(), disgolink.WithPaused(false)); err != nil {
		return nil, err
	}
	// Otherwise it is only gone once Lavalink's event for it arrives, and whoever asked still sees it playing.
	player.Track = nil
	return nil, nil
}
