package bot

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/botwire"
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

// SwapQueueTracks swaps the queue tracks at a and b. Like moving, it replaces the whole queue.
func SwapQueueTracks(ctx context.Context, node *disgolink.Node, guildID snowflake.ID, a int, b int) error {
	queue, err := lavaqueue.GetQueue(ctx, node, guildID)
	if err != nil {
		return err
	}
	if a < 0 || a >= len(queue.Tracks) || b < 0 || b >= len(queue.Tracks) {
		return playerError(botwire.ErrorNotFound, "That song isn't in the queue anymore")
	}
	tracks := queue.Tracks
	tracks[a], tracks[b] = tracks[b], tracks[a]
	return setQueue(ctx, node, guildID, tracks)
}

// DuplicateIndices returns the positions of the tracks that are in tracks before already, the same song from the same
// source.
func DuplicateIndices(tracks []lavalink.Track) []int {
	seen := make(map[string]struct{}, len(tracks))
	var duplicates []int
	for i, track := range tracks {
		key := track.Info.SourceName + ":" + track.Info.Identifier
		if _, ok := seen[key]; ok {
			duplicates = append(duplicates, i)
			continue
		}
		seen[key] = struct{}{}
	}
	return duplicates
}

// DedupeQueue removes the songs that are in the queue more than once, keeping the first, and returns how many it
// removed.
func DedupeQueue(ctx context.Context, node *disgolink.Node, guildID snowflake.ID) (int, error) {
	queue, err := lavaqueue.GetQueue(ctx, node, guildID)
	if err != nil {
		return 0, err
	}
	duplicates := DuplicateIndices(queue.Tracks)
	if len(duplicates) == 0 {
		return 0, nil
	}
	tracks := queue.Tracks
	for i := len(duplicates) - 1; i >= 0; i-- {
		tracks = slices.Delete(tracks, duplicates[i], duplicates[i]+1)
	}
	return len(duplicates), setQueue(ctx, node, guildID, tracks)
}

// dedupedMessage says how many duplicates DedupeQueue removed.
func dedupedMessage(removed int) string {
	switch removed {
	case 0:
		return "No song is in the queue twice"
	case 1:
		return "Removed 1 duplicate song from the queue"
	}
	return fmt.Sprintf("Removed %d duplicate songs from the queue", removed)
}
