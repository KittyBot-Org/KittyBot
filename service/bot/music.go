package bot

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// The music logic both the slash commands and the website's player use.

var (
	urlPattern    = regexp.MustCompile("^https?://[-a-zA-Z0-9+&@#/%?=~_|!:,.;]*[-a-zA-Z0-9+&@#/%=~_|]?")
	searchPattern = regexp.MustCompile(`^(.{2,3})(search|isrc):(.+)`)
	// savedQueryTypes are the prefixes of queries that play a saved song or playlist by id, like "playlist:12".
	// The play autocomplete offers them.
	savedQueryTypes = []string{"liked_track", "playlist", "play_history"}
)

// ErrNoResults is returned by LoadQuery when the query found nothing.
var ErrNoResults = errors.New("no results")

// IsNotFound reports whether err is a Lavalink 404, which lavaqueue returns for an empty queue or history.
// lavaqueue returns lavalink.Error as a value, so errors.As needs a value target.
func IsNotFound(err error) bool {
	var lavalinkErr lavalink.Error
	return errors.As(err, &lavalinkErr) && lavalinkErr.Status == http.StatusNotFound
}

// LoadQuery loads the tracks to play for a query: a URL, a search, or a saved song or playlist like "playlist:12".
// source is the search prefix to use when the query is plain text, YouTube by default.
// description says where the tracks came from, e.g. " from album `x`", for the player message.
// A search plays its first result only.
func (b *Bot) LoadQuery(ctx context.Context, node *disgolink.Node, query string, source string) (tracks []lavalink.Track, description string, err error) {
	if parts := strings.SplitN(query, ":", 2); len(parts) == 2 && slices.Contains(savedQueryTypes, parts[0]) {
		if id, err := strconv.ParseInt(parts[1], 10, 64); err == nil {
			return b.loadSaved(ctx, node, parts[0], id)
		}
	}
	result, err := node.Rest.LoadTracks(ctx, SearchQuery(query, source))
	if err != nil {
		return nil, "", err
	}
	switch data := result.Data.(type) {
	case lavalink.Track:
		return []lavalink.Track{data}, "", nil
	case lavalink.Playlist:
		playlistType, name := ui.FormatPlaylist(data)
		return data.Tracks, fmt.Sprintf(" from %s %s", playlistType, name), nil
	case lavalink.Search:
		if len(data) == 0 {
			return nil, "", ErrNoResults
		}
		return data[:1], "", nil
	case lavalink.Exception:
		return nil, "", data
	}
	return nil, "", ErrNoResults
}

// SearchQuery turns plain text into a search with the source's prefix, YouTube by default.
// URLs and queries that already name a search like "scsearch:x" stay as they are.
func SearchQuery(query string, source string) string {
	if urlPattern.MatchString(query) || searchPattern.MatchString(query) {
		return query
	}
	if source == "" {
		source = string(lavalink.SearchTypeYouTube)
	}
	return lavalink.SearchType(source).Apply(query)
}

func (b *Bot) loadSaved(ctx context.Context, node *disgolink.Node, queryType string, id int64) ([]lavalink.Track, string, error) {
	switch queryType {
	case "liked_track":
		row, err := b.Database.GetLikedTrack(ctx, id)
		if err != nil {
			return nil, "", fmt.Errorf("get liked song: %w", err)
		}
		track, err := DecodeTrack(row.Track)
		if err != nil {
			return nil, "", fmt.Errorf("get liked song: %w", err)
		}
		return []lavalink.Track{RefreshTrack(ctx, node, track)}, "", nil
	case "playlist":
		playlist, tracks, err := b.Database.LoadPlaylist(ctx, id)
		if err != nil {
			return nil, "", fmt.Errorf("get playlist: %w", err)
		}
		return tracks, fmt.Sprintf(" from playlist `%s`", playlist.Name), nil
	default:
		row, err := b.Database.GetPlayHistoryTrack(ctx, id)
		if err != nil {
			return nil, "", fmt.Errorf("get play history song: %w", err)
		}
		track, err := DecodeTrack(row.Track)
		if err != nil {
			return nil, "", fmt.Errorf("get play history song: %w", err)
		}
		return []lavalink.Track{RefreshTrack(ctx, node, track)}, "", nil
	}
}

func DecodeTrack(data []byte) (lavalink.Track, error) {
	var track lavalink.Track
	err := json.Unmarshal(data, &track)
	return track, err
}

// RefreshTrack loads a saved track again by its uri, so it gets current info like the artist and album links.
// Saved tracks keep whatever the source returned back then, and playing them saves them again as they are.
// It returns the saved track when it has no uri or loading it fails.
func RefreshTrack(ctx context.Context, node *disgolink.Node, track lavalink.Track) lavalink.Track {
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

// voiceConnectTimeout is how long to wait for Discord to hand the voice connection to Lavalink.
const voiceConnectTimeout = 10 * time.Second

// ConnectVoice makes sure Lavalink has a voice connection for the guild before anything is queued.
// After a bot restart the bot can still sit in a channel while Lavalink has no voice connection for it,
// so in that case it leaves and rejoins to get a fresh voice session from Discord.
// The other way around, after a gateway restart, Lavalink can still have one for a channel Discord removed the bot from.
func (b *Bot) ConnectVoice(ctx context.Context, guildID snowflake.ID, channelID snowflake.ID) error {
	player := b.Lavalink.Player(guildID)
	inVoice := b.voiceChannel(guildID, b.Discord.ApplicationID) != nil
	if inVoice && player.Voice.Endpoint != "" && player.Voice.SessionID != "" {
		return nil
	}
	// Start over, so Lavalink gets the new voice session once it is complete and not mixed with the old one.
	player.Voice = lavalink.VoiceState{}

	if inVoice {
		b.leaving.Store(guildID, true)
		if err := b.Discord.UpdateVoiceState(ctx, guildID, nil, false, false); err != nil {
			b.leaving.Delete(guildID)
			return fmt.Errorf("leave voice channel: %w", err)
		}
	}
	if err := b.Discord.UpdateVoiceState(ctx, guildID, &channelID, false, false); err != nil {
		return fmt.Errorf("join voice channel: %w", err)
	}

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.After(voiceConnectTimeout)
	for {
		select {
		case <-ticker.C:
			if player = b.Lavalink.Player(guildID); player.Voice.Endpoint != "" && player.Voice.SessionID != "" {
				return nil
			}
		case <-timeout:
			return errors.New("timed out waiting for the voice connection")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// CanJoin reports whether the bot may connect and speak in the voice channel.
func (b *Bot) CanJoin(guildID snowflake.ID, channelID snowflake.ID) (bool, error) {
	channel, ok := b.Discord.Caches.Channel(channelID)
	if !ok {
		return false, fmt.Errorf("voice channel %s not found", channelID)
	}
	selfMember, err := b.Discord.Rest.GetMember(guildID, b.Discord.ID())
	if err != nil {
		return false, fmt.Errorf("get current member: %w", err)
	}
	perms := b.Discord.Caches.MemberPermissionsInChannel(channel, *selfMember)
	return perms.Has(discord.PermissionConnect) && perms.Has(discord.PermissionSpeak), nil
}

// QueueTracks adds tracks to the guild's queue as requested by userID and saves them to the user's play history.
// It returns the track that started playing because of it, if any.
func (b *Bot) QueueTracks(ctx context.Context, guildID snowflake.ID, userID snowflake.ID, tracks []lavalink.Track) (*lavalink.Track, error) {
	userData, _ := json.Marshal(UserData{
		Requester: userID,
	})

	queueTracks := make([]lavaqueue.QueueTrack, len(tracks))
	for i, track := range tracks {
		queueTracks[i] = lavaqueue.QueueTrack{
			Encoded:  track.Encoded,
			UserData: userData,
		}
	}

	player := b.Lavalink.Player(guildID)
	// Before the first song starts, so its sponsors are skipped too.
	b.applySponsorBlock(ctx, player.Node, guildID)
	track, err := lavaqueue.AddQueueTracks(ctx, player.Node, guildID, queueTracks)
	if err != nil {
		return nil, err
	}

	go func() {
		if err := b.Database.AddPlayHistoryTracks(context.Background(), int64(userID), tracks); err != nil {
			slog.Error("error adding play history songs", tint.Err(err))
		}
	}()
	b.PlayerChanged(guildID)
	return track, nil
}

// Requester returns the user who queued the track, or 0 if it isn't known.
func Requester(track lavalink.Track) snowflake.ID {
	var userData UserData
	if len(track.UserData) == 0 || json.Unmarshal([]byte(track.UserData), &userData) != nil {
		return 0
	}
	return userData.Requester
}

// ActivePlayers counts the players that are playing a track.
// VoiceConnections counts the voice channels the bot is in, playing or not.
func (b *Bot) VoiceConnections() int {
	count := 0
	b.channels.Range(func(any, any) bool {
		count++
		return true
	})
	return count
}

func (b *Bot) ActivePlayers() int {
	count := 0
	for player := range b.Lavalink.Players() {
		if player.Track != nil {
			count++
		}
	}
	return count
}
