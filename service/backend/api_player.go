package backend

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/internal/filters"
	"github.com/kittybot-org/kittybot/internal/gatewaywire"
	"github.com/kittybot-org/kittybot/internal/shards"
)

// streamKeepAlive is how often the player stream writes a comment, so proxies don't close a quiet stream.
const streamKeepAlive = 20 * time.Second

// playerView is a guild's player with what the page needs around it.
type playerView struct {
	Player *botwire.Player `json:"player"`
	// Users are the song requesters, the users with proposals waiting for a DJ and, for DJs, the muted ones, by id.
	Users map[string]userInfo `json:"users"`
	// UserVoiceChannelID is the voice channel the user is in, which play joins.
	UserVoiceChannelID Snowflake `json:"user_voice_channel_id"`
	// Channels are the names of the bot's and the user's voice channels, by id.
	Channels map[string]string `json:"channels"`
	// ViewerDJ is whether the user is a DJ, who decides on the proposals of the player's DJ mode.
	ViewerDJ bool `json:"viewer_dj"`
}

func (s *Server) newPlayerView(r *http.Request, guildID snowflake.ID, userID snowflake.ID, player *botwire.Player, viewerDJ bool) playerView {
	view := playerView{Player: player, Users: map[string]userInfo{}, Channels: map[string]string{}, ViewerDJ: viewerDJ}
	addChannel := func(channelID snowflake.ID) {
		if channel, ok := s.Cache.Channel(channelID); ok {
			view.Channels[channelID.String()] = channel.Name()
		}
	}
	if voiceState, ok := s.Cache.VoiceState(guildID, userID); ok && voiceState.ChannelID != nil {
		view.UserVoiceChannelID = Snowflake(*voiceState.ChannelID)
		addChannel(*voiceState.ChannelID)
	}
	if player == nil {
		return view
	}
	if player.VoiceChannelID != nil && *player.VoiceChannelID != snowflake.ID(view.UserVoiceChannelID) {
		addChannel(*player.VoiceChannelID)
	}
	addUser := func(track *botwire.Track) {
		if track == nil || track.RequesterID == 0 {
			return
		}
		if _, ok := view.Users[track.RequesterID.String()]; ok {
			return
		}
		view.Users[track.RequesterID.String()] = s.userInfoOf(r, track.RequesterID)
	}
	addUser(player.Track)
	for _, vote := range player.Votes {
		if _, ok := view.Users[vote.UserID.String()]; !ok {
			view.Users[vote.UserID.String()] = s.userInfoOf(r, vote.UserID)
		}
	}
	if player.DJ != nil {
		userIDs := make([]snowflake.ID, 0, len(player.DJ.Proposals)+len(player.DJ.Muted))
		for _, proposal := range player.DJ.Proposals {
			userIDs = append(userIDs, proposal.UserID)
		}
		if viewerDJ {
			for _, mute := range player.DJ.Muted {
				userIDs = append(userIDs, mute.UserID)
			}
		} else {
			view.Player = withoutMutes(player)
		}
		for _, id := range userIDs {
			if _, ok := view.Users[id.String()]; !ok {
				view.Users[id.String()] = s.userInfoOf(r, id)
			}
		}
	}
	for i := range player.Queue {
		addUser(&player.Queue[i])
	}
	for i := range player.History {
		addUser(&player.History[i])
	}
	return view
}

// withoutMutes is the player for people who aren't DJs, who don't get to see who is muted.
func withoutMutes(player *botwire.Player) *botwire.Player {
	stripped, dj := *player, *player.DJ
	dj.Muted = nil
	stripped.DJ = &dj
	return &stripped
}

// handleFilterPresets lists the presets of the player's filter editor.
func (s *Server) handleFilterPresets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, filters.Presets)
}

// playerStatus is the HTTP status for a failed player request.
func playerStatus(code botwire.ErrorCode) int {
	switch code {
	case botwire.ErrorBadRequest:
		return http.StatusBadRequest
	case botwire.ErrorNoPlayer, botwire.ErrorNotInVoice:
		return http.StatusConflict
	case botwire.ErrorForbidden:
		return http.StatusForbidden
	case botwire.ErrorNotFound:
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}

// shardCountAge is how long the backend trusts the number of shards before it asks the gateway again.
const shardCountAge = 30 * time.Second

// shardOf is the shard a guild is on, which says which bot to ask about its player.
func (s *Server) shardOf(ctx context.Context, guildID snowflake.ID) (int, error) {
	count, err := s.shardCount.Get("", func() (int, error) {
		info, err := gatewaywire.RequestInfo(ctx, s.NATS)
		if err != nil {
			return 0, err
		}
		if info.ShardCount == 0 {
			return 0, errors.New("the gateway is still starting")
		}
		s.lastShardCount.Store(int64(info.ShardCount))
		return info.ShardCount, nil
	})
	if err != nil {
		// Without the gateway the number is most likely still what it was, and the players go on.
		if count = int(s.lastShardCount.Load()); count == 0 {
			return 0, err
		}
	}
	return shards.Of(guildID, count), nil
}

// writeBotError answers for a request the bot didn't answer.
func writeBotError(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "bot request failed", tint.Err(err))
	if errors.Is(err, nats.ErrNoResponders) {
		writeError(w, http.StatusServiceUnavailable, "KittyBot is offline right now, please try again later")
		return
	}
	status := http.StatusInternalServerError
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, nats.ErrTimeout) {
		status = http.StatusGatewayTimeout
	}
	writeError(w, status, "KittyBot didn't answer, please try again")
}

func (s *Server) handlePlayer(w http.ResponseWriter, r *http.Request, current *session, _ login, guild guildAccess) {
	shard, err := s.shardOf(r.Context(), guild.ID)
	if err != nil {
		writeBotError(w, r, err)
		return
	}
	response, err := botwire.Request[botwire.PlayerResponse](r.Context(), s.NATS, botwire.PlayerGetSubject(shard), botwire.PlayerRequest{GuildID: guild.ID, UserID: current.UserID})
	if err != nil {
		writeBotError(w, r, err)
		return
	}
	if response.Error != nil {
		writeError(w, playerStatus(response.Error.Code), response.Error.Message)
		return
	}
	writeJSON(w, http.StatusOK, s.newPlayerView(r, guild.ID, current.UserID, response.Player, response.ViewerDJ))
}

// handlePlayerEvents streams the guild's player as server-sent events: the player now, then again whenever it changes.
func (s *Server) handlePlayerEvents(w http.ResponseWriter, r *http.Request, current *session, _ login, guild guildAccess) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "Streaming isn't supported")
		return
	}

	// Subscribe before asking for the player, so no change slips in between.
	updates := make(chan *nats.Msg, 16)
	shard, err := s.shardOf(r.Context(), guild.ID)
	if err != nil {
		writeBotError(w, r, err)
		return
	}
	sub, err := s.NATS.ChanSubscribe(botwire.PlayerEventsSubject(guild.ID), updates)
	if err != nil {
		writeBotError(w, r, err)
		return
	}
	defer func() { _ = sub.Unsubscribe() }()
	watch := func() {
		botwire.Publish(s.NATS, botwire.SubjectPlayerWatch, botwire.PlayerWatch{GuildID: guild.ID})
	}
	watch()

	// Whether the user is a DJ is asked once, with the first player; the events after are the same for everyone.
	response, err := botwire.Request[botwire.PlayerResponse](r.Context(), s.NATS, botwire.PlayerGetSubject(shard), botwire.PlayerRequest{GuildID: guild.ID, UserID: current.UserID})
	if err != nil {
		writeBotError(w, r, err)
		return
	}
	viewerDJ := response.ViewerDJ

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	// Tells nginx not to buffer the stream.
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	send := func(player *botwire.Player) bool {
		data, err := json.Marshal(s.newPlayerView(r, guild.ID, current.UserID, player, viewerDJ))
		if err != nil {
			return false
		}
		if _, err = fmt.Fprintf(w, "event: player\ndata: %s\n\n", data); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !send(response.Player) {
		return
	}

	watchTicker := time.NewTicker(botwire.WatchInterval)
	defer watchTicker.Stop()
	keepAlive := time.NewTicker(streamKeepAlive)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.ctx.Done():
			return
		case <-watchTicker.C:
			watch()
		case <-keepAlive.C:
			if _, err = fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case msg := <-updates:
			var player botwire.Player
			if err = json.Unmarshal(msg.Data, &player); err != nil {
				slog.ErrorContext(r.Context(), "failed to decode player event", tint.Err(err))
				continue
			}
			if !send(&player) {
				return
			}
		}
	}
}

// playerCommandBody is what the page sends to change the player. Which fields count depends on the action.
type playerCommandBody struct {
	Query     string   `json:"query"`
	Encoded   []string `json:"encoded"`
	Position  int64    `json:"position"`
	Volume    int      `json:"volume"`
	Index     int      `json:"index"`
	Indices   []int    `json:"indices"`
	To        int      `json:"to"`
	QueueType string   `json:"queue_type"`
	Proposal  string   `json:"proposal"`
	Enabled   bool     `json:"enabled"`

	Target  snowflake.ID   `json:"target"`
	Filters jsontext.Value `json:"filters"`
}

var playerActions = map[botwire.PlayerAction]bool{
	botwire.ActionPlay:            true,
	botwire.ActionPause:           true,
	botwire.ActionResume:          true,
	botwire.ActionStop:            true,
	botwire.ActionNext:            true,
	botwire.ActionPrevious:        true,
	botwire.ActionSeek:            true,
	botwire.ActionVolume:          true,
	botwire.ActionQueueRemove:     true,
	botwire.ActionQueueMove:       true,
	botwire.ActionQueueSwap:       true,
	botwire.ActionQueueDedupe:     true,
	botwire.ActionQueueJump:       true,
	botwire.ActionQueueShuffle:    true,
	botwire.ActionQueueClear:      true,
	botwire.ActionQueueType:       true,
	botwire.ActionHistoryClear:    true,
	botwire.ActionLike:            true,
	botwire.ActionProposalApprove: true,
	botwire.ActionProposalDeny:    true,
	botwire.ActionProposalMute:    true,
	botwire.ActionUnmute:          true,
	botwire.ActionVote:            true,
	botwire.ActionFilters:         true,
	botwire.ActionDJMode:          true,
	botwire.ActionAutoplay:        true,
}

func (s *Server) handlePlayerCommand(w http.ResponseWriter, r *http.Request, current *session, _ login, guild guildAccess) {
	action := botwire.PlayerAction(r.PathValue("action"))
	if !playerActions[action] {
		writeError(w, http.StatusNotFound, "Unknown player action")
		return
	}
	var body playerCommandBody
	if r.ContentLength != 0 && !decodeJSON(w, r, &body) {
		return
	}
	if action == botwire.ActionPlay && len(body.Encoded) > maxPlaylistAdd {
		writeError(w, http.StatusBadRequest, "That's too many songs at once")
		return
	}
	if action == botwire.ActionPlay && len(body.Encoded) == 0 {
		if ok, err := s.ownsSavedQuery(r.Context(), current.UserID, guild.ID, body.Query); err != nil {
			slog.ErrorContext(r.Context(), "failed to check saved query", tint.Err(err))
			writeError(w, http.StatusInternalServerError, "Failed to load that")
			return
		} else if !ok {
			writeError(w, http.StatusNotFound, "That isn't one of your saved songs or playlists")
			return
		}
	}

	var wanted *lavalink.Filters
	if action == botwire.ActionFilters {
		parsed, err := filters.Parse(body.Filters)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Those filters don't work")
			return
		}
		wanted = &parsed
	}

	shard, err := s.shardOf(r.Context(), guild.ID)
	if err != nil {
		writeBotError(w, r, err)
		return
	}
	response, err := botwire.Request[botwire.PlayerResponse](r.Context(), s.NATS, botwire.PlayerCommandSubject(shard), botwire.PlayerCommand{
		GuildID:   guild.ID,
		UserID:    current.UserID,
		Action:    action,
		Query:     body.Query,
		Encoded:   body.Encoded,
		Position:  body.Position,
		Volume:    body.Volume,
		Index:     body.Index,
		Indices:   body.Indices,
		To:        body.To,
		QueueType: body.QueueType,
		Proposal:  body.Proposal,
		Enabled:   body.Enabled,
		Target:    body.Target,
		Filters:   wanted,
	})
	if err != nil {
		writeBotError(w, r, err)
		return
	}
	if response.Error != nil {
		writeError(w, playerStatus(response.Error.Code), response.Error.Message)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": response.Message,
		"view":    s.newPlayerView(r, guild.ID, current.UserID, response.Player, response.ViewerDJ),
	})
}

// ownsSavedQuery checks that a query playing a saved song or playlist, like "playlist:12", is the user's, or a
// playlist shared with the guild it plays in. The bot plays any id it is given, and on the website other users' ids
// are only a guess away.
func (s *Server) ownsSavedQuery(ctx context.Context, userID snowflake.ID, guildID snowflake.ID, query string) (bool, error) {
	queryType, rawID, ok := strings.Cut(strings.TrimSpace(query), ":")
	if !ok {
		return true, nil
	}
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil {
		// Not a saved query, like a URL.
		return true, nil
	}
	var owner int64
	switch queryType {
	case "liked_track":
		liked, err2 := s.Database.GetLikedTrack(ctx, id)
		owner, err = liked.UserID, err2
	case "playlist":
		shared, err2 := s.Database.IsPlaylistSharedWithGuild(ctx, dbsqlc.IsPlaylistSharedWithGuildParams{PlaylistID: id, GuildID: int64(guildID)})
		if err2 != nil {
			return false, err2
		}
		if shared {
			return true, nil
		}
		playlist, err2 := s.Database.GetPlaylist(ctx, id)
		owner, err = playlist.UserID, err2
	case "play_history":
		played, err2 := s.Database.GetPlayHistoryTrack(ctx, id)
		owner, err = played.UserID, err2
	default:
		return true, nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return owner == int64(userID), nil
}

// searchSources are the search prefixes the page offers.
var searchSources = map[string]bool{"": true, "ytsearch": true, "ytmsearch": true, "scsearch": true, "spsearch": true, "amsearch": true, "dzsearch": true}

// handleSearch finds songs, or loads the ones behind a link. Finding them plays nothing, so it needs no server.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request, _ *session, _ login) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	source := r.URL.Query().Get("source")
	if query == "" || len(query) > 500 {
		writeError(w, http.StatusBadRequest, "Search for something")
		return
	}
	if !searchSources[source] {
		writeError(w, http.StatusBadRequest, "Unknown search source")
		return
	}
	response, err := botwire.Request[botwire.SearchResponse](r.Context(), s.NATS, botwire.SubjectPlayerSearch, botwire.SearchRequest{Query: query, Source: source})
	if err != nil {
		writeBotError(w, r, err)
		return
	}
	if response.Error != nil {
		writeError(w, playerStatus(response.Error.Code), response.Error.Message)
		return
	}
	if response.Tracks == nil {
		response.Tracks = []botwire.Track{}
	}
	writeJSON(w, http.StatusOK, response)
}

// maxEncodedTrack is longer than any encoded track, which carries little more than a song's title, artist and links.
const maxEncodedTrack = 8 << 10

// handleLyrics finds the lyrics of the encoded track. Like searching it plays nothing, so it needs no server.
func (s *Server) handleLyrics(w http.ResponseWriter, r *http.Request, _ *session, _ login) {
	track := r.URL.Query().Get("track")
	if track == "" || len(track) > maxEncodedTrack {
		writeError(w, http.StatusBadRequest, "Tell me which song")
		return
	}
	response, err := botwire.Request[botwire.LyricsResponse](r.Context(), s.NATS, botwire.SubjectLyrics, botwire.LyricsRequest{Track: track})
	if err != nil {
		writeBotError(w, r, err)
		return
	}
	if response.Error != nil {
		writeError(w, playerStatus(response.Error.Code), response.Error.Message)
		return
	}
	// A song's lyrics don't change, so the browser keeps them while the song plays.
	w.Header().Set("Cache-Control", "private, max-age=3600")
	writeJSON(w, http.StatusOK, response)
}

// libraryTrack is a saved song; Query plays it.
type libraryTrack struct {
	ID    int64         `json:"id"`
	Query string        `json:"query"`
	Track botwire.Track `json:"track"`
}

type libraryPlaylist struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Query  string `json:"query"`
	Tracks int    `json:"tracks"`
}

// handleLibrary lists the user's liked songs, playlists and the songs they played last, which the player page can play.
func (s *Server) handleLibrary(w http.ResponseWriter, r *http.Request, current *session, _ login) {
	liked, err := s.Database.GetLikedTracks(r.Context(), int64(current.UserID))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load liked songs", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load your liked songs")
		return
	}
	playlists, err := s.Database.GetPlaylists(r.Context(), int64(current.UserID))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load playlists", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load your playlists")
		return
	}
	played, err := s.Database.ListPlayHistory(r.Context(), int64(current.UserID))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load play history", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the songs you played")
		return
	}

	likedPayload := make([]libraryTrack, 0, len(liked))
	for _, row := range liked {
		var track lavalink.Track
		if err = json.Unmarshal(row.Track, &track); err != nil {
			continue
		}
		likedPayload = append(likedPayload, libraryTrack{ID: row.ID, Query: "liked_track:" + strconv.FormatInt(row.ID, 10), Track: botwire.NewTrack(track)})
	}
	playedPayload := make([]libraryTrack, 0, len(played))
	for _, row := range played {
		var track lavalink.Track
		if err = json.Unmarshal(row.Track, &track); err != nil {
			continue
		}
		wire := botwire.NewTrack(track)
		// With the encoded track the song can be saved to a playlist.
		wire.Encoded = track.Encoded
		playedPayload = append(playedPayload, libraryTrack{ID: row.ID, Query: "play_history:" + strconv.FormatInt(row.ID, 10), Track: wire})
	}
	playlistPayload := make([]libraryPlaylist, 0, len(playlists))
	for _, playlist := range playlists {
		tracks, err := s.Database.ListPlaylistTracks(r.Context(), playlist.ID)
		if err != nil {
			slog.ErrorContext(r.Context(), "failed to load playlist tracks", tint.Err(err))
		}
		playlistPayload = append(playlistPayload, libraryPlaylist{
			ID:     playlist.ID,
			Name:   playlist.Name,
			Query:  "playlist:" + strconv.FormatInt(playlist.ID, 10),
			Tracks: len(tracks),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"liked": likedPayload, "playlists": playlistPayload, "played": playedPayload})
}
