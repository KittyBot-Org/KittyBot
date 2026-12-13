package commands

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/topi314/tint"
)

func decodeTrack(data []byte) (lavalink.Track, error) {
	var track lavalink.Track
	err := json.Unmarshal(data, &track)
	return track, err
}

// refreshTrack loads a saved track again by its uri, so it gets current info like the artist and album links.
// Saved tracks keep whatever the source returned back then, and playing them saves them again as they are.
// It returns the saved track when it has no uri or loading it fails.
func refreshTrack(ctx context.Context, node *disgolink.Node, track lavalink.Track) lavalink.Track {
	if node == nil || track.Info.URI == nil || *track.Info.URI == "" {
		return track
	}
	result, err := node.Rest.LoadTracks(ctx, *track.Info.URI)
	if err != nil {
		slog.WarnContext(ctx, "failed to refresh saved track", slog.String("uri", *track.Info.URI), tint.Err(err))
		return track
	}
	if fresh, ok := result.Data.(lavalink.Track); ok {
		return fresh
	}
	return track
}
