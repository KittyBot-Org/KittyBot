package bot

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/internal/filters"
)

// The website's music player talks to the bot over NATS, since the bot owns the Lavalink players.

// searchResults caps how many tracks a search returns to the website.
const searchResults = 20

// playerEventDelay collects the changes of one action, like a skip ending a song and starting the next,
// into one player event.
const playerEventDelay = 250 * time.Millisecond

var (
	// errOtherShard answers a request that came to the wrong bot, which happens for a moment when the shards change.
	errOtherShard = playerError(botwire.ErrorFailed, "KittyBot is just moving servers around, please try again in a moment")
	// ErrWaiting says that the player has no Lavalink node right now.
	ErrWaiting = playerError(botwire.ErrorFailed, "The music server is offline right now. The music goes on as soon as there is one again")
)

// Waiting is whether the guild's player waits for a Lavalink node to come online.
func (b *Bot) Waiting(guildID snowflake.ID) bool {
	return b.failover.isHeld(guildID)
}

// startPlayerRemote answers the backend's requests about the players.
func (b *Bot) startPlayerRemote() error {
	nc := b.remote.conn()
	if nc == nil {
		return errors.New("nats connection is closed")
	}
	if _, err := botwire.Handle(nc, botwire.SubjectStats, b.onStatsRequest); err != nil {
		return err
	}
	if _, err := botwire.Handle(nc, botwire.SubjectNodeMove, b.onNodeMove); err != nil {
		return err
	}
	handled := []int{botwire.AllShards}
	if set := b.Config.Bot.Shards; !set.All() {
		handled = set.IDs()
	}
	for _, shard := range handled {
		if _, err := botwire.Handle(nc, botwire.PlayerGetSubject(shard), b.onPlayerGet); err != nil {
			return err
		}
		if _, err := botwire.Handle(nc, botwire.PlayerCommandSubject(shard), b.onPlayerCommand); err != nil {
			return err
		}
	}
	if _, err := botwire.HandleAny(nc, botwire.SubjectPlayerSearch, b.onPlayerSearch); err != nil {
		return err
	}
	if _, err := botwire.HandleAny(nc, botwire.SubjectLyrics, b.onLyrics); err != nil {
		return err
	}
	if _, err := nc.Subscribe(botwire.SubjectSettingsChanged, b.onSettingsChanged); err != nil {
		return err
	}
	_, err := nc.Subscribe(botwire.SubjectPlayerWatch, b.onPlayerWatch)
	return err
}

func (b *Bot) onStatsRequest(ctx context.Context, request botwire.StatsRequest) botwire.StatsResponse {
	response := botwire.StatsResponse{
		Players:          b.ActivePlayers(),
		VoiceConnections: b.VoiceConnections(),
		Commands:         len(b.commands),
		Version:          b.Version,
		Commit:           b.Commit,
		Started:          b.Started,
		Shards:           b.Config.Bot.Shards.IDs(),
		ShardCount:       b.Config.Bot.ShardCount,
	}
	response.Nodes = b.nodeStatuses(ctx, request)
	if !request.Details {
		return response
	}
	for player := range b.Lavalink.Players() {
		entry := botwire.GuildPlayer{GuildID: player.GuildID, Playing: player.Track != nil}
		if player.Node != nil {
			if queue, err := lavaqueue.GetQueue(ctx, player.Node, player.GuildID); err == nil {
				entry.QueueSize = len(queue.Tracks)
			}
			if history, err := lavaqueue.GetHistory(ctx, player.Node, player.GuildID); err == nil {
				entry.HistorySize = len(history)
			}
		}
		response.Guilds = append(response.Guilds, entry)
	}
	return response
}

// onNodeMove moves the bot's players off a Lavalink node, for the dev page.
func (b *Bot) onNodeMove(ctx context.Context, request botwire.NodeMoveRequest) botwire.NodeMoveResponse {
	response := botwire.NodeMoveResponse{Shards: b.Config.Bot.Shards.IDs(), ShardCount: b.Config.Bot.ShardCount}
	var from, to *disgolink.Node
	for node := range b.Lavalink.Nodes() {
		switch node.Config.Address {
		case request.From:
			from = node
		case request.To:
			to = node
		}
	}
	if from == nil {
		// Another bot's node, so there is nothing to move here.
		return response
	}
	if request.To != "" && to == nil {
		response.Error = playerError(botwire.ErrorNotFound, "KittyBot isn't connected to %s", request.To)
		return response
	}
	moved, players, err := b.MoveNodePlayers(from, to)
	response.Moved, response.Players = moved, players
	if err != nil && !errors.As(err, &response.Error) {
		slog.ErrorContext(ctx, "failed to move players off a node", slog.String("node", from.Config.Name), tint.Err(err))
		response.Error = playerError(botwire.ErrorFailed, "Failed to move the players")
	}
	return response
}

// nodeStatuses says how the Lavalink nodes are doing, by name.
func (b *Bot) nodeStatuses(ctx context.Context, request botwire.StatsRequest) []botwire.NodeStatus {
	players := map[*disgolink.Node]int{}
	for player := range b.Lavalink.Players() {
		if player.Node != nil {
			players[player.Node]++
		}
	}
	nodes := slices.Collect(b.Lavalink.Nodes())
	slices.SortFunc(nodes, func(a, b *disgolink.Node) int { return strings.Compare(a.Config.Name, b.Config.Name) })

	ctx, cancel := context.WithTimeout(ctx, botwire.NodePingTimeout)
	defer cancel()
	var wg sync.WaitGroup
	statuses := make([]botwire.NodeStatus, len(nodes))
	for i, node := range nodes {
		status := &statuses[i]
		*status = botwire.NodeStatus{
			Name:    node.Config.Name,
			Address: node.Config.Address,
			Online:  node.Status() == disgolink.StatusConnected,
			Uptime:  node.Stats().Uptime.Milliseconds(),
			Players: players[node],
			Stats:   node.Stats(),
		}
		if !status.Online || !request.Ping && !request.Details {
			continue
		}
		// Ask all of them at once, so a slow one doesn't hold up the others.
		wg.Go(func() {
			asked := time.Now()
			var err error
			if request.Details {
				status.Info, err = rawNodeInfo(ctx, node)
			} else {
				_, err = node.Rest.Version(ctx)
			}
			if err != nil {
				slog.WarnContext(ctx, "lavalink node didn't answer", slog.String("node", status.Name), tint.Err(err))
				return
			}
			status.Ping = max(time.Since(asked).Milliseconds(), 1)
		})
	}
	wg.Wait()
	return statuses
}

// maxNodeInfo caps how much a node may tell about itself.
const maxNodeInfo = 1 << 20

// rawNodeInfo gets everything the node says about itself, also what disgolink doesn't know.
func rawNodeInfo(ctx context.Context, node *disgolink.Node) (jsontext.Value, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, string(disgolink.EndpointInfo), nil)
	if err != nil {
		return nil, err
	}
	response, err := node.Rest.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %s", response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxNodeInfo))
	if err != nil {
		return nil, err
	}
	if !jsontext.Value(body).IsValid() {
		return nil, errors.New("the answer isn't JSON")
	}
	return body, nil
}

// onSettingsChanged applies settings saved on the website that show right away.
func (b *Bot) onSettingsChanged(msg *nats.Msg) {
	var changed botwire.SettingsChanged
	if err := json.Unmarshal(msg.Data, &changed); err != nil || !b.handles(changed.GuildID) {
		return
	}
	b.VoiceStatusChanged(changed.GuildID)
	if settings, err := b.Database.GuildSettings(b.ctx, int64(changed.GuildID)); err == nil && !settings.VotesEnabled {
		b.VotesChanged(changed.GuildID, false)
	}
	b.SponsorBlockChanged(changed.GuildID)
	// The player shows whether autoplay is on, which follows the guild's default unless someone changed it.
	b.PlayerChanged(changed.GuildID)
}

func (b *Bot) onPlayerWatch(msg *nats.Msg) {
	var watch botwire.PlayerWatch
	if err := json.Unmarshal(msg.Data, &watch); err != nil {
		return
	}
	b.watchMu.Lock()
	b.watched[watch.GuildID] = time.Now()
	b.watchMu.Unlock()
}

// PlayerChanged publishes the guild's player to the website soon, if someone watches it there.
func (b *Bot) PlayerChanged(guildID snowflake.ID) {
	if b.Lavalink.ExistingPlayer(guildID) != nil {
		b.copyQueueSoon(guildID)
		b.updateVoiceStatus(guildID, false)
	}
	b.watchMu.Lock()
	watchedAt, ok := b.watched[guildID]
	if !ok || time.Since(watchedAt) > 2*botwire.WatchInterval+5*time.Second {
		delete(b.watched, guildID)
		b.watchMu.Unlock()
		return
	}
	if b.pending[guildID] {
		b.watchMu.Unlock()
		return
	}
	b.pending[guildID] = true
	b.watchMu.Unlock()

	go func() {
		time.Sleep(playerEventDelay)
		// A change while the player is read below publishes again.
		b.watchMu.Lock()
		delete(b.pending, guildID)
		b.watchMu.Unlock()

		ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
		defer cancel()
		player := b.playerSnapshot(ctx, guildID)
		if nc := b.remote.conn(); nc != nil {
			botwire.Publish(nc, botwire.PlayerEventsSubject(guildID), player)
		}
	}()
}

func (b *Bot) onPlayerGet(ctx context.Context, request botwire.PlayerRequest) botwire.PlayerResponse {
	if !b.handles(request.GuildID) {
		return botwire.PlayerResponse{Error: errOtherShard}
	}
	response := botwire.PlayerResponse{Player: b.playerSnapshot(ctx, request.GuildID)}
	if request.UserID != 0 {
		response.ViewerDJ = b.viewerIsDJ(ctx, request.GuildID, request.UserID)
	}
	return response
}

// viewerIsDJ reports whether the website's user is a DJ, so it shows them the proposals. Guilds without a DJ role
// have no DJs, which spares looking the member up.
func (b *Bot) viewerIsDJ(ctx context.Context, guildID snowflake.ID, userID snowflake.ID) bool {
	settings, err := b.Database.GuildSettings(ctx, int64(guildID))
	if err != nil || settings.DjRoleID <= 0 {
		return false
	}
	isDJ, err := b.remoteIsDJ(ctx, guildID, userID)
	if err != nil {
		var wireErr *botwire.Error
		if !errors.As(err, &wireErr) {
			slog.ErrorContext(ctx, "failed to check DJ", slog.String("guild_id", guildID.String()), tint.Err(err))
		}
		return false
	}
	return isDJ
}

// playerSnapshot reads the guild's player, queue and history.
func (b *Bot) playerSnapshot(ctx context.Context, guildID snowflake.ID) *botwire.Player {
	snapshot := &botwire.Player{
		GuildID:    guildID,
		QueueType:  string(lavaqueue.QueueTypeNormal),
		PositionAt: time.Now(),
		Queue:      []botwire.Track{},
		History:    []botwire.Track{},
	}
	// The bot can be in a channel without a player, and the user has to be in it then too.
	snapshot.VoiceChannelID = b.voiceChannel(guildID, b.Discord.ApplicationID)
	player := b.Lavalink.ExistingPlayer(guildID)
	snapshot.DJ = b.djSnapshot(ctx, guildID, player != nil && player.Node != nil)
	snapshot.Votes = b.voteSnapshot(guildID)
	snapshot.Chapters = []botwire.Chapter{}
	snapshot.Segments = []botwire.Segment{}
	if player == nil || player.Node == nil {
		return snapshot
	}
	snapshot.Active = true
	if chapters := b.Chapters(player); chapters != nil {
		snapshot.Chapters = chapters
	}
	snapshot.ChaptersFailed = b.ChaptersFailed(player)
	if segments := b.Segments(player); segments != nil {
		snapshot.Segments = segments
	}
	snapshot.Autoplay = b.Autoplay(ctx, guildID)
	snapshot.Paused = player.Paused
	snapshot.Volume = player.Volume
	snapshot.Filters = filters.Clean(player.Filters)
	position, speed, next := b.songProgress(player)
	snapshot.Position = position.Milliseconds()
	snapshot.Speed = speed
	if next > 0 && !player.Paused {
		// Whoever watches counts on at the old speed until they hear of the new one.
		time.AfterFunc(time.Duration(next)*time.Millisecond, func() { b.PlayerChanged(guildID) })
	}
	if player.Track != nil {
		// The website saves the playing and queued songs to playlists, which needs them encoded.
		track := wireTrack(*player.Track)
		snapshot.Track = &track
	}

	if snapshot.Waiting = b.Waiting(guildID); snapshot.Waiting {
		// Nobody can tell what is in the queue right now, so show what it was.
		queue, _ := b.queues.get(guildID)
		if queue.Mode != "" {
			snapshot.QueueType = string(queue.Mode)
		}
		for _, track := range queue.Tracks {
			snapshot.Queue = append(snapshot.Queue, wireTrack(track))
		}
		return snapshot
	}
	queue, err := lavaqueue.GetQueue(ctx, player.Node, guildID)
	if err == nil {
		snapshot.QueueType = string(queue.Mode)
		for _, track := range queue.Tracks {
			snapshot.Queue = append(snapshot.Queue, wireTrack(track))
		}
	} else if !IsNotFound(err) {
		slog.ErrorContext(ctx, "failed to get queue", slog.String("guild_id", guildID.String()), tint.Err(err))
	}
	history, err := lavaqueue.GetHistory(ctx, player.Node, guildID)
	if err == nil {
		// Lavaqueue lists the history oldest first; the website shows the most recent first.
		for _, track := range slices.Backward(history) {
			snapshot.History = append(snapshot.History, wireTrack(track))
		}
	} else if !IsNotFound(err) {
		slog.ErrorContext(ctx, "failed to get history", slog.String("guild_id", guildID.String()), tint.Err(err))
	}
	return snapshot
}

// wireTrack is a track for the website. It carries the encoded track, so the website can queue it again or save it
// to a playlist.
func wireTrack(track lavalink.Track) botwire.Track {
	wire := botwire.NewTrack(track)
	wire.RequesterID = Requester(track)
	wire.Encoded = track.Encoded
	return wire
}

func playerError(code botwire.ErrorCode, format string, a ...any) *botwire.Error {
	return &botwire.Error{Code: code, Message: fmt.Sprintf(format, a...)}
}

func (b *Bot) onPlayerCommand(ctx context.Context, command botwire.PlayerCommand) botwire.PlayerResponse {
	var (
		message string
		err     error
	)
	if !b.handles(command.GuildID) {
		return botwire.PlayerResponse{Error: errOtherShard}
	}
	if b.Waiting(command.GuildID) && command.Action != botwire.ActionStop {
		return botwire.PlayerResponse{Error: ErrWaiting}
	}
	switch command.Action {
	case botwire.ActionPlay:
		message, err = b.remotePlay(ctx, command)
	case botwire.ActionLike:
		message, err = b.remoteLike(ctx, command)
	case botwire.ActionProposalApprove, botwire.ActionProposalDeny, botwire.ActionProposalMute:
		message, err = b.remoteDecide(ctx, command)
	case botwire.ActionUnmute:
		message, err = b.remoteUnmute(ctx, command)
	case botwire.ActionVote:
		message, err = b.remoteVote(ctx, command)
	case botwire.ActionDJMode:
		message, err = b.remoteDJMode(ctx, command)
	default:
		message, err = b.remoteControl(ctx, command)
	}
	if err != nil {
		var wireErr *botwire.Error
		if !errors.As(err, &wireErr) {
			slog.ErrorContext(ctx, "failed to run player command", slog.String("action", string(command.Action)), slog.String("guild_id", command.GuildID.String()), tint.Err(err))
			wireErr = playerError(botwire.ErrorFailed, "Something went wrong, please try again")
		}
		return botwire.PlayerResponse{Error: wireErr}
	}
	b.PlayerChanged(command.GuildID)
	return botwire.PlayerResponse{
		Message:  message,
		Player:   b.playerSnapshot(ctx, command.GuildID),
		ViewerDJ: b.viewerIsDJ(ctx, command.GuildID, command.UserID),
	}
}

// remotePlay queues a query or search results in the user's voice channel, like /play.
func (b *Bot) remotePlay(ctx context.Context, command botwire.PlayerCommand) (string, error) {
	channelID, err := b.PlayChannel(command.GuildID, command.UserID)
	if err != nil {
		return "", err
	}
	canJoin, err := b.CanJoin(command.GuildID, channelID)
	if err != nil {
		return "", err
	}
	if !canJoin {
		return "", playerError(botwire.ErrorForbidden, "I don't have permission to join or speak in your voice channel")
	}
	if err = b.CheckMusicVoice(ctx, command.GuildID, channelID); err != nil {
		return "", err
	}

	player := b.Lavalink.Player(command.GuildID)
	if player.Node == nil {
		return "", playerError(botwire.ErrorFailed, "No music server is available right now")
	}

	var (
		tracks      []lavalink.Track
		description string
	)
	switch {
	case len(command.Encoded) > 0:
		tracks, err = player.Node.Rest.DecodeTracks(ctx, command.Encoded)
	case strings.TrimSpace(command.Query) != "":
		tracks, description, err = b.LoadQuery(ctx, player.Node, command.Query, "")
	default:
		return "", playerError(botwire.ErrorBadRequest, "Tell me what to play")
	}
	if errors.Is(err, ErrNoResults) || (err == nil && len(tracks) == 0) {
		return "", playerError(botwire.ErrorNotFound, "No results found for %s", command.Query)
	}
	if err != nil {
		return "", fmt.Errorf("load tracks: %w", err)
	}

	// While DJ mode applies, a DJ decides about what others add.
	mayControl, err := b.remoteMayControl(ctx, command.GuildID, command.UserID)
	if err != nil {
		return "", err
	}
	if !mayControl {
		proposal, created, err := b.ProposeTracks(ctx, command.GuildID, command.UserID, Ask{ChannelID: channelID}, tracks, description)
		if err != nil {
			return "", err
		}
		return askedDJ(proposal, created), nil
	}

	if err = b.ConnectVoice(ctx, command.GuildID, channelID); err != nil {
		return "", fmt.Errorf("join voice channel: %w", err)
	}
	started, err := b.QueueTracks(ctx, command.GuildID, command.UserID, tracks)
	if err != nil {
		return "", fmt.Errorf("queue tracks: %w", err)
	}

	return queuedMessage(started, tracks, description), nil
}

// askedDJ tells the website's user that a DJ decides about what they want to do.
func askedDJ(proposal botwire.Proposal, created bool) string {
	if !created {
		return "A DJ was asked to " + proposal.Description + " already"
	}
	return "Asked a DJ to " + proposal.Description
}

// queuedMessage says what adding tracks did. started is the one that began to play because of it, if any, and
// description where they came from, e.g. " from album `x`".
func queuedMessage(started *lavalink.Track, tracks []lavalink.Track, description string) string {
	// The description is made for Discord's markdown.
	description = strings.ReplaceAll(description, "`", "")
	added := len(tracks)
	switch {
	case started != nil && added == 1:
		return "Playing " + started.Info.Title
	case started != nil:
		return fmt.Sprintf("Playing %s and added %d more to the queue%s", started.Info.Title, added-1, description)
	case added == 1:
		return "Added " + tracks[0].Info.Title + " to the queue"
	default:
		return fmt.Sprintf("Added %d songs to the queue%s", added, description)
	}
}

// remoteLike adds the playing song to the user's liked songs, or removes it if it's liked already, like the like button.
func (b *Bot) remoteLike(ctx context.Context, command botwire.PlayerCommand) (string, error) {
	player := b.Lavalink.ExistingPlayer(command.GuildID)
	if player == nil || player.Track == nil {
		return "", playerError(botwire.ErrorNoPlayer, "Nothing is playing right now")
	}
	track := *player.Track

	if track.Info.URI != nil {
		liked, err := b.Database.FindLikedTrack(ctx, dbsqlc.FindLikedTrackParams{UserID: int64(command.UserID), Uri: *track.Info.URI})
		if err == nil {
			if err = b.Database.RemoveLikedTrack(ctx, dbsqlc.RemoveLikedTrackParams{ID: liked.ID, UserID: int64(command.UserID)}); err != nil {
				return "", err
			}
			return "Removed " + track.Info.Title + " from your liked songs", nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
	}

	// The user data says who queued it, which doesn't belong in someone's liked songs.
	track.UserData = nil
	encoded, err := json.Marshal(track)
	if err != nil {
		return "", err
	}
	if err = b.Database.AddLikedTrack(ctx, dbsqlc.AddLikedTrackParams{UserID: int64(command.UserID), Track: encoded}); err != nil {
		return "", err
	}
	return "Added " + track.Info.Title + " to your liked songs", nil
}

// remoteControl runs the commands that need a player and the DJ, like the /player, /filter and /queue commands.
// While DJ mode applies, a non-DJ's command becomes a proposal, asked about in the bot's voice channel.
func (b *Bot) remoteControl(ctx context.Context, command botwire.PlayerCommand) (string, error) {
	player := b.Lavalink.ExistingPlayer(command.GuildID)
	if player == nil || player.Node == nil {
		return "", playerError(botwire.ErrorNoPlayer, "No player found")
	}
	if err := b.CheckVoice(command.GuildID, command.UserID); err != nil {
		return "", err
	}
	mayControl, err := b.remoteMayControl(ctx, command.GuildID, command.UserID)
	if err != nil {
		return "", err
	}
	// Voice channels have a text chat, where the DJs or the listeners see the question.
	var channelID snowflake.ID
	if voiceState, ok := b.Discord.Caches.VoiceState(command.GuildID, b.Discord.ApplicationID); ok && voiceState.ChannelID != nil {
		channelID = *voiceState.ChannelID
	}
	if mayControl {
		needed, err := b.VoteNeeded(ctx, command, func() ([]snowflake.ID, discord.Permissions, error) {
			return b.remoteMember(ctx, command.GuildID, command.UserID)
		})
		if err != nil {
			return "", err
		}
		if !needed {
			return b.RunPlayerCommand(ctx, command)
		}
		result, created, err := b.StartVote(ctx, command, Ask{ChannelID: channelID})
		if err != nil {
			return "", err
		}
		return votedMessage(result, created), nil
	}

	proposal, created, err := b.Propose(ctx, command, Ask{ChannelID: channelID})
	if err != nil {
		return "", err
	}
	return askedDJ(proposal, created), nil
}

// remoteDecide approves or denies a proposal, for DJs only.
func (b *Bot) remoteDecide(ctx context.Context, command botwire.PlayerCommand) (string, error) {
	isDJ, err := b.remoteIsDJ(ctx, command.GuildID, command.UserID)
	if err != nil {
		return "", err
	}
	if !isDJ {
		return "", playerError(botwire.ErrorForbidden, "Only DJs can decide on proposals")
	}
	if err = b.CheckVoice(command.GuildID, command.UserID); err != nil {
		return "", err
	}
	verdict := VerdictDeny
	switch command.Action {
	case botwire.ActionProposalApprove:
		verdict = VerdictApprove
	case botwire.ActionProposalMute:
		verdict = VerdictMute
	}
	decision, err := b.DecideProposal(ctx, command.GuildID, command.Proposal, command.UserID, verdict, true)
	if err != nil {
		return "", err
	}
	if verdict == VerdictMute {
		return "Muted their requests for " + formatWait(mutePause), nil
	}
	if verdict == VerdictDeny {
		return "Denied the proposal to " + decision.Proposal.Description, nil
	}
	if decision.Message != "" {
		return decision.Message, nil
	}
	return "Approved the proposal to " + decision.Proposal.Description, nil
}

// remoteVote votes for a vote, for the listeners only. The vote of a DJ or admin passes it.
func (b *Bot) remoteVote(ctx context.Context, command botwire.PlayerCommand) (string, error) {
	if err := b.CheckVoice(command.GuildID, command.UserID); err != nil {
		return "", err
	}
	roleIDs, permissions, err := b.remoteMember(ctx, command.GuildID, command.UserID)
	if err != nil {
		return "", err
	}
	result, err := b.CastVote(ctx, command.GuildID, command.Proposal, command.UserID, b.BypassesVotes(ctx, command.GuildID, roleIDs, permissions), true)
	if err != nil {
		return "", err
	}
	return votedMessage(result, false), nil
}

// votedMessage says what starting or voting for a vote did, for the website.
func votedMessage(result VoteResult, created bool) string {
	vote := result.Proposal
	switch {
	case created:
		return fmt.Sprintf("Started a vote to %s, it needs %d votes", vote.Description, vote.Needed)
	case result.Passed && result.Message != "":
		return result.Message
	case result.Passed:
		return "The vote to " + vote.Description + " passed"
	case !result.Voted:
		return fmt.Sprintf("You voted to %s already, %d of %d votes", vote.Description, vote.Votes, vote.Needed)
	}
	return fmt.Sprintf("Voted to %s, %d of %d votes", vote.Description, vote.Votes, vote.Needed)
}

// remoteUnmute lets someone a DJ muted propose again, for DJs only.
func (b *Bot) remoteUnmute(ctx context.Context, command botwire.PlayerCommand) (string, error) {
	isDJ, err := b.remoteIsDJ(ctx, command.GuildID, command.UserID)
	if err != nil {
		return "", err
	}
	if !isDJ {
		return "", playerError(botwire.ErrorForbidden, "Only DJs can unmute people")
	}
	if !b.Unmute(command.GuildID, command.Target) {
		return "", playerError(botwire.ErrorNotFound, "They aren't muted anymore")
	}
	return "Unmuted, they can ask again", nil
}

// remoteDJMode turns DJ mode on or off, for DJs only.
func (b *Bot) remoteDJMode(ctx context.Context, command botwire.PlayerCommand) (string, error) {
	settings, err := b.Database.GuildSettings(ctx, int64(command.GuildID))
	if err != nil {
		return "", err
	}
	if settings.DjRoleID <= 0 {
		return "", playerError(botwire.ErrorBadRequest, "This server has no DJ role, set one in the settings first")
	}
	isDJ, err := b.remoteIsDJ(ctx, command.GuildID, command.UserID)
	if err != nil {
		return "", err
	}
	if !isDJ {
		return "", playerError(botwire.ErrorForbidden, "Only DJs can turn DJ mode on or off")
	}
	if err = b.SetDJMode(ctx, command.GuildID, command.Enabled); err != nil {
		return "", err
	}
	if command.Enabled {
		return "Turned DJ mode on", nil
	}
	return "Turned DJ mode off", nil
}

// RunPlayerCommand changes the guild's player as the command says, without checking who sent it.
// The website's commands and approved proposals run through it.
func (b *Bot) RunPlayerCommand(ctx context.Context, command botwire.PlayerCommand) (string, error) {
	player := b.Lavalink.ExistingPlayer(command.GuildID)
	if player == nil || player.Node == nil {
		return "", playerError(botwire.ErrorNoPlayer, "No player found")
	}

	var err error
	guildID := command.GuildID
	switch command.Action {
	case botwire.ActionPlay:
		// Only approved proposals come here: the website's plays go through remotePlay, which finds the songs first.
		tracks, err := player.Node.Rest.DecodeTracks(ctx, command.Encoded)
		if err != nil {
			return "", fmt.Errorf("decode tracks: %w", err)
		}
		if len(tracks) == 0 {
			return "", playerError(botwire.ErrorNotFound, "There is nothing to play")
		}
		started, err := b.QueueTracks(ctx, guildID, command.UserID, tracks)
		if err != nil {
			return "", fmt.Errorf("queue tracks: %w", err)
		}
		return queuedMessage(started, tracks, ""), nil

	case botwire.ActionPause, botwire.ActionResume:
		paused := command.Action == botwire.ActionPause
		if err = player.Update(ctx, disgolink.WithPaused(paused)); err != nil {
			return "", err
		}
		if paused {
			return "Paused the player", nil
		}
		return "Resumed the player", nil

	case botwire.ActionStop:
		if err = b.DestroyPlayer(ctx, player); err != nil {
			return "", err
		}
		if err = b.Discord.UpdateVoiceState(ctx, guildID, nil, false, false); err != nil {
			return "", fmt.Errorf("leave voice channel: %w", err)
		}
		b.PlayerStopped(guildID)
		return "Stopped the player", nil

	case botwire.ActionNext:
		track, err := SkipTrack(ctx, player)
		if IsNotFound(err) {
			return "", playerError(botwire.ErrorNotFound, "No more songs in queue")
		}
		if err != nil {
			return "", err
		}
		if track == nil {
			return "Skipped the last song, the queue is empty", nil
		}
		return "Playing " + track.Info.Title, nil

	case botwire.ActionPrevious:
		track, err := lavaqueue.QueuePreviousTrack(ctx, player.Node, guildID, 1)
		if IsNotFound(err) {
			return "", playerError(botwire.ErrorNotFound, "No songs in history")
		}
		if err != nil {
			return "", err
		}
		return "Playing " + track.Info.Title, nil

	case botwire.ActionSeek:
		if player.Track == nil {
			return "", playerError(botwire.ErrorNoPlayer, "Nothing is playing right now")
		}
		position := lavalink.Duration(max(command.Position, 0))
		if !player.Track.Info.IsStream {
			position = min(position, player.Track.Info.Length)
		}
		if err = b.Seek(ctx, player, position); err != nil {
			return "", err
		}
		return "", nil

	case botwire.ActionVolume:
		volume := min(max(command.Volume, 0), 200)
		if err = player.Update(ctx, disgolink.WithVolume(volume)); err != nil {
			return "", err
		}
		// The slider shows the volume, so like seeking this needs no toast.
		return "", nil

	case botwire.ActionQueueRemove:
		if len(command.Indices) > 0 {
			return b.removeQueueTracks(ctx, player.Node, guildID, command.Indices)
		}
		if err = RemoveQueueTrack(ctx, player.Node, guildID, command.Index); err != nil {
			if IsNotFound(err) {
				return "", playerError(botwire.ErrorNotFound, "That song isn't in the queue anymore")
			}
			return "", err
		}
		return "Removed the song from the queue", nil

	case botwire.ActionQueueMove:
		return "", b.moveQueueTrack(ctx, player.Node, guildID, command.Index, command.To)

	case botwire.ActionQueueSwap:
		if command.Index == command.To {
			return "", nil
		}
		if err = SwapQueueTracks(ctx, player.Node, guildID, command.Index, command.To); err != nil {
			return "", err
		}
		return "Swapped the songs", nil

	case botwire.ActionQueueDedupe:
		removed, err := DedupeQueue(ctx, player.Node, guildID)
		if err != nil {
			return "", err
		}
		return dedupedMessage(removed), nil

	case botwire.ActionQueueJump:
		if command.Index < 0 {
			return "", playerError(botwire.ErrorNotFound, "That song isn't in the queue anymore")
		}
		track, err := lavaqueue.QueueNextTrack(ctx, player.Node, guildID, command.Index+1)
		if IsNotFound(err) {
			return "", playerError(botwire.ErrorNotFound, "That song isn't in the queue anymore")
		}
		if err != nil {
			return "", err
		}
		return "Playing " + track.Info.Title, nil

	case botwire.ActionQueueShuffle:
		if err = lavaqueue.ShuffleQueue(ctx, player.Node, guildID); err != nil {
			return "", err
		}
		return "Shuffled the queue", nil

	case botwire.ActionQueueClear:
		if err = lavaqueue.ClearQueue(ctx, player.Node, guildID); err != nil {
			return "", err
		}
		return "Cleared the queue", nil

	case botwire.ActionQueueType:
		queueType := lavaqueue.QueueType(command.QueueType)
		if !slices.Contains([]lavaqueue.QueueType{lavaqueue.QueueTypeNormal, lavaqueue.QueueTypeRepeatTrack, lavaqueue.QueueTypeRepeatQueue}, queueType) {
			return "", playerError(botwire.ErrorBadRequest, "Unknown queue type %s", command.QueueType)
		}
		if _, err = lavaqueue.UpdateQueue(ctx, player.Node, guildID, lavaqueue.QueueUpdate{Mode: &queueType}); err != nil {
			return "", err
		}
		return "", nil

	case botwire.ActionHistoryClear:
		if err = lavaqueue.ClearHistory(ctx, player.Node, guildID); err != nil {
			return "", err
		}
		return "Cleared the history", nil

	case botwire.ActionTimeout:
		if err = b.SetTimeout(ctx, guildID, command.Enabled); err != nil {
			return "", err
		}
		if command.Enabled {
			return "Turned the timeout on", nil
		}
		return "Turned the timeout off until the music is stopped", nil

	case botwire.ActionAutoplay:
		if err = b.SetAutoplay(ctx, guildID, command.Enabled); err != nil {
			return "", err
		}
		if command.Enabled {
			return "Turned autoplay on", nil
		}
		return "Turned autoplay off", nil

	case botwire.ActionFilters:
		if command.Filters == nil {
			return "", playerError(botwire.ErrorBadRequest, "Tell me which filters to set")
		}
		wanted := filters.Clean(*command.Filters)
		if err = b.SetFilters(ctx, player, wanted); err != nil {
			return "", err
		}
		if name := filters.Name(wanted); name != "" {
			return "Set the filters to " + name, nil
		}
		return "Turned the filters off", nil
	}
	return "", playerError(botwire.ErrorBadRequest, "Unknown action %s", command.Action)
}

// moveQueueTrack moves the queue track at from to the position to. Lavaqueue can't move a track,
// so it replaces the whole queue with the reordered one.
func (b *Bot) moveQueueTrack(ctx context.Context, node *disgolink.Node, guildID snowflake.ID, from int, to int) error {
	queue, err := lavaqueue.GetQueue(ctx, node, guildID)
	if err != nil {
		return err
	}
	if from < 0 || from >= len(queue.Tracks) || to < 0 || to >= len(queue.Tracks) {
		return playerError(botwire.ErrorNotFound, "That song isn't in the queue anymore")
	}
	tracks := queue.Tracks
	track := tracks[from]
	tracks = slices.Delete(tracks, from, from+1)
	tracks = slices.Insert(tracks, to, track)

	return setQueue(ctx, node, guildID, tracks)
}

const (
	// remoteMemberAge is how long the bot trusts what Discord said about a member, and remoteMemberStale how much longer while
	// it asks again in the background. Asking takes longer than everything else a click does together. When Discord tells
	// about a change, it is forgotten right away, see onMemberChange.
	remoteMemberAge   = 30 * time.Second
	remoteMemberStale = 5 * time.Minute
)

type remoteMemberKey struct {
	guildID snowflake.ID
	userID  snowflake.ID
}

type remoteMember struct {
	roleIDs     []snowflake.ID
	permissions discord.Permissions
}

// remoteMember looks the member's roles and permissions up over REST, since the website's requests come without them.
func (b *Bot) remoteMember(ctx context.Context, guildID snowflake.ID, userID snowflake.ID) ([]snowflake.ID, discord.Permissions, error) {
	found, err := b.remoteMembers.GetStale(remoteMemberKey{guildID, userID}, func() (remoteMember, error) {
		// Others wait for this too, so it doesn't end with the request.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return b.loadRemoteMember(ctx, guildID, userID)
	})
	return found.roleIDs, found.permissions, err
}

func (b *Bot) loadRemoteMember(ctx context.Context, guildID snowflake.ID, userID snowflake.ID) (remoteMember, error) {
	var (
		wg             sync.WaitGroup
		permissions    discord.Permissions
		permissionsErr error
	)
	wg.Go(func() {
		permissions, permissionsErr = b.Discord.Rest.GetGuildMemberPermissions(guildID, userID, rest.WithCtx(ctx))
	})
	member, err := b.Discord.Rest.GetMember(guildID, userID, rest.WithCtx(ctx))
	wg.Wait()
	if rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownMember) {
		return remoteMember{}, playerError(botwire.ErrorForbidden, "You are not a member of this server")
	}
	if err != nil {
		return remoteMember{}, fmt.Errorf("get member: %w", err)
	}
	if permissionsErr != nil {
		return remoteMember{}, fmt.Errorf("get member permissions: %w", permissionsErr)
	}
	return remoteMember{roleIDs: member.RoleIDs, permissions: permissions}, nil
}

// remoteMayControl is MayControl for the website's user. It only looks the member up when it matters who they are. The
// backend made sure already that they are in the guild.
func (b *Bot) remoteMayControl(ctx context.Context, guildID snowflake.ID, userID snowflake.ID) (bool, error) {
	settings, err := b.Database.GuildSettings(ctx, int64(guildID))
	if err != nil {
		slog.ErrorContext(ctx, "failed to load guild settings", slog.String("guild_id", guildID.String()), tint.Err(err))
		return true, nil
	}
	if !djModeApplies(settings, b.listeners(guildID)) {
		return true, nil
	}
	roleIDs, permissions, err := b.remoteMember(ctx, guildID, userID)
	if err != nil {
		return false, err
	}
	return IsDJMember(settings.DjRoleID, roleIDs, permissions), nil
}

// remoteIsDJ reports whether the website's user is a DJ, looking the member up over REST.
func (b *Bot) remoteIsDJ(ctx context.Context, guildID snowflake.ID, userID snowflake.ID) (bool, error) {
	roleIDs, permissions, err := b.remoteMember(ctx, guildID, userID)
	if err != nil {
		return false, err
	}
	return b.MemberIsDJ(ctx, guildID, roleIDs, permissions)
}

func (b *Bot) onPlayerSearch(ctx context.Context, request botwire.SearchRequest) botwire.SearchResponse {
	response := botwire.SearchResponse{Tracks: []botwire.Track{}}
	node := b.Lavalink.BestNode()
	if node == nil {
		response.Error = playerError(botwire.ErrorFailed, "No music server is available right now")
		return response
	}
	query := strings.TrimSpace(request.Query)
	if query == "" {
		return response
	}
	query = SearchQuery(query, request.Source)
	collections := collectionsAsync(ctx, node, query, "")

	result, err := node.Rest.LoadTracks(ctx, query)
	if err != nil {
		slog.ErrorContext(ctx, "failed to search tracks", slog.String("query", query), tint.Err(err))
		response.Error = playerError(botwire.ErrorFailed, "Failed to search, please try again")
		return response
	}
	var tracks []lavalink.Track
	switch data := result.Data.(type) {
	case lavalink.Track:
		tracks = []lavalink.Track{data}
	case lavalink.Playlist:
		response.Playlist = data.Info.Name
		tracks = data.Tracks
	case lavalink.Search:
		tracks = data[:min(len(data), searchResults)]
	case lavalink.Exception:
		response.Error = playerError(botwire.ErrorFailed, "Failed to load: %s", data.Message)
		return response
	}
	for _, track := range tracks {
		response.Tracks = append(response.Tracks, wireTrack(track))
	}
	response.Collections = <-collections
	return response
}

// removeQueueTracks removes several queue tracks. It goes from the back, so removing one doesn't shift the indices of
// the ones still to remove. Songs that left the queue in the meantime are skipped.
func (b *Bot) removeQueueTracks(ctx context.Context, node *disgolink.Node, guildID snowflake.ID, indices []int) (string, error) {
	indices = slices.Clone(indices)
	slices.Sort(indices)
	indices = slices.Compact(indices)
	queue, err := lavaqueue.GetQueue(ctx, node, guildID)
	if err != nil && !IsNotFound(err) {
		return "", err
	}
	length := 0
	if queue != nil {
		length = len(queue.Tracks)
	}
	removed := 0
	for i := len(indices) - 1; i >= 0; i-- {
		if indices[i] < 0 || indices[i] >= length {
			continue
		}
		if err = lavaqueue.RemoveQueueTrack(ctx, node, guildID, indices[i]); err != nil {
			return "", err
		}
		removed++
	}
	if removed == 0 {
		return "", playerError(botwire.ErrorNotFound, "Those songs aren't in the queue anymore")
	}
	if removed == 1 {
		return "Removed 1 song from the queue", nil
	}
	return fmt.Sprintf("Removed %d songs from the queue", removed), nil
}
