package bot

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

// Autoplay keeps the music going when the queue runs out, with songs like the last one. Admins set whether new players
// start with it on. Whoever controls the player turns it on or off for as long as the player exists; the next player
// starts with the guild's default again.

// autoplayCount is how many songs autoplay queues each time the queue runs out.
const autoplayCount = 5

// autoplayPause is how long autoplay waits before it queues songs again. Songs that fail to play end the queue right
// away, which would otherwise ask for more again and again.
const autoplayPause = 30 * time.Second

// Autoplay is whether the guild's player fills the queue with similar songs once it runs out.
func (b *Bot) Autoplay(ctx context.Context, guildID snowflake.ID) bool {
	if enabled, ok := b.autoplay.Load(guildID); ok {
		return enabled.(bool)
	}
	if b.Database == nil {
		return false
	}
	settings, err := b.Database.GuildSettings(ctx, int64(guildID))
	if err != nil {
		slog.ErrorContext(ctx, "failed to load the autoplay setting", slog.String("guild_id", guildID.String()), tint.Err(err))
		return false
	}
	return settings.AutoplayEnabled
}

// SetAutoplay turns autoplay of the guild's player on or off until the player ends. Turned on with nothing left to play,
// it starts right away.
func (b *Bot) SetAutoplay(ctx context.Context, guildID snowflake.ID, enabled bool) error {
	if err := b.Database.SetPlayerAutoplay(ctx, dbsqlc.SetPlayerAutoplayParams{GuildID: int64(guildID), Enabled: enabled}); err != nil {
		return err
	}
	b.autoplay.Store(guildID, enabled)
	// Turning it on is asking for songs now.
	b.autoplayRan.Delete(guildID)
	b.PlayerChanged(guildID)
	if player := b.Lavalink.ExistingPlayer(guildID); enabled && player != nil && player.Track == nil {
		go b.runAutoplay(guildID)
	}
	return nil
}

// loadAutoplay remembers the players whose autoplay someone changed before the bot restarted.
func (b *Bot) loadAutoplay(ctx context.Context) {
	rows, err := b.Database.ListPlayerAutoplay(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "failed to load the players' autoplay", tint.Err(err))
		return
	}
	for _, row := range rows {
		if guildID := snowflake.ID(row.GuildID); b.handles(guildID) {
			b.autoplay.Store(guildID, row.Enabled)
		}
	}
}

// dropOldAutoplay forgets the players that ended while the bot was away, so the next ones start with the default.
func (b *Bot) dropOldAutoplay() {
	b.autoplay.Range(func(key, _ any) bool {
		if guildID := key.(snowflake.ID); b.Lavalink.ExistingPlayer(guildID) == nil {
			b.resetAutoplay(guildID)
		}
		return true
	})
}

// resetAutoplay goes back to the guild's default when the guild's player ends.
func (b *Bot) resetAutoplay(guildID snowflake.ID) {
	b.autoplayRan.Delete(guildID)
	if _, changed := b.autoplay.LoadAndDelete(guildID); !changed || b.Database == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Database.ClearPlayerAutoplay(ctx, int64(guildID)); err != nil {
		slog.ErrorContext(ctx, "failed to reset autoplay", slog.String("guild_id", guildID.String()), tint.Err(err))
	}
}

// runAutoplay queues songs like the last one played, when autoplay is on. It runs when the queue ran out.
func (b *Bot) runAutoplay(guildID snowflake.ID) {
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	player := b.Lavalink.ExistingPlayer(guildID)
	if player == nil || player.Node == nil || b.Waiting(guildID) || !b.Autoplay(ctx, guildID) {
		return
	}
	history, err := lavaqueue.GetHistory(ctx, player.Node, guildID)
	if err != nil && !IsNotFound(err) {
		slog.ErrorContext(ctx, "failed to get the history for autoplay", slog.String("guild_id", guildID.String()), tint.Err(err))
		return
	}
	if len(history) == 0 {
		return
	}
	if last, ok := b.autoplayRan.Load(guildID); ok && time.Since(last.(time.Time)) < autoplayPause {
		slog.WarnContext(ctx, "autoplay ran out of songs right away, waiting", slog.String("guild_id", guildID.String()))
		return
	}
	tracks, err := b.recommendations(ctx, player.Node, history)
	if err != nil {
		slog.ErrorContext(ctx, "failed to find songs for autoplay", slog.String("guild_id", guildID.String()), tint.Err(err))
		return
	}
	if len(tracks) == 0 {
		slog.InfoContext(ctx, "autoplay found no new songs", slog.String("guild_id", guildID.String()))
		return
	}
	// Someone may have queued something or turned autoplay off while the songs loaded.
	if player.Track != nil || !b.Autoplay(ctx, guildID) {
		return
	}
	// The bot is the requester, so the songs show up as autoplay's and stay out of anyone's play history.
	if _, err = b.queueAutoplay(ctx, guildID, tracks); err != nil {
		slog.ErrorContext(ctx, "failed to queue the autoplay songs", slog.String("guild_id", guildID.String()), tint.Err(err))
		return
	}
	b.autoplayRan.Store(guildID, time.Now())
}

// queueAutoplay queues tracks as the bot's own.
func (b *Bot) queueAutoplay(ctx context.Context, guildID snowflake.ID, tracks []lavalink.Track) (*lavalink.Track, error) {
	userData, err := json.Marshal(UserData{Requester: b.Discord.ApplicationID})
	if err != nil {
		return nil, err
	}
	queueTracks := make([]lavaqueue.QueueTrack, len(tracks))
	for i, track := range tracks {
		queueTracks[i] = lavaqueue.QueueTrack{Encoded: track.Encoded, UserData: userData}
	}
	track, err := lavaqueue.AddQueueTracks(ctx, b.Lavalink.Player(guildID).Node, guildID, queueTracks)
	if err != nil {
		return nil, err
	}
	b.PlayerChanged(guildID)
	return track, nil
}

// recommendations finds songs like the last one of history, leaving out those played already.
func (b *Bot) recommendations(ctx context.Context, node *disgolink.Node, history []lavalink.Track) ([]lavalink.Track, error) {
	seed := history[len(history)-1]
	query, err := recommendationQuery(ctx, node, seed)
	if err != nil || query == "" {
		return nil, err
	}
	result, err := node.Rest.LoadTracks(ctx, query)
	if err != nil {
		return nil, err
	}
	var found []lavalink.Track
	switch data := result.Data.(type) {
	case lavalink.Playlist:
		found = data.Tracks
	case lavalink.Search:
		found = data
	case lavalink.Track:
		found = []lavalink.Track{data}
	case lavalink.Exception:
		return nil, data
	}
	return pickNew(found, history, autoplayCount), nil
}

// recommendationQuery is what Lavalink loads for songs like seed: Spotify's and Deezer's recommendations for their
// songs, and YouTube's mix for everything else. Songs from elsewhere are looked up on YouTube Music first.
func recommendationQuery(ctx context.Context, node *disgolink.Node, seed lavalink.Track) (string, error) {
	switch seed.Info.SourceName {
	case "spotify":
		return "sprec:seed_tracks=" + seed.Info.Identifier, nil
	case "deezer":
		return "dzrec:" + seed.Info.Identifier, nil
	case "youtube":
		return youtubeMix(seed.Info.Identifier), nil
	}
	search := seed.Info.Title
	if seed.Info.Author != "" {
		search = seed.Info.Author + " " + search
	}
	result, err := node.Rest.LoadTracks(ctx, lavalink.SearchTypeYouTubeMusic.Apply(search))
	if err != nil {
		return "", fmt.Errorf("look up %q on YouTube Music: %w", search, err)
	}
	if results, ok := result.Data.(lavalink.Search); ok && len(results) > 0 {
		return youtubeMix(results[0].Info.Identifier), nil
	}
	return "", nil
}

// youtubeMix is YouTube's endless mix that starts with the video.
func youtubeMix(videoID string) string {
	return "https://www.youtube.com/watch?v=" + videoID + "&list=RD" + videoID
}

// pickNew takes the first count tracks of found that history doesn't have, by id or by title and artist, since the
// same song has other ids on other sources.
func pickNew(found []lavalink.Track, history []lavalink.Track, count int) []lavalink.Track {
	seen := make(map[string]bool, 2*len(history))
	for _, track := range history {
		seen[track.Info.Identifier] = true
		seen[songKey(track)] = true
	}
	var picked []lavalink.Track
	for _, track := range found {
		if len(picked) == count {
			break
		}
		if track.Info.IsStream || seen[track.Info.Identifier] || seen[songKey(track)] {
			continue
		}
		seen[track.Info.Identifier] = true
		seen[songKey(track)] = true
		picked = append(picked, track)
	}
	return picked
}

// songKey names a song by its title and artist, the same on every source.
func songKey(track lavalink.Track) string {
	return strings.ToLower(strings.TrimSpace(track.Info.Author)) + "\x00" + strings.ToLower(strings.TrimSpace(track.Info.Title))
}
