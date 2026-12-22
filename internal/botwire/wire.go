// Package botwire holds the NATS subjects and messages the backend uses to talk to the bot.
// The bot owns the Lavalink players, so everything about music goes through it.
package botwire

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"time"

	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavasrc-plugin"
	"github.com/disgoorg/snowflake/v2"
	"github.com/disgoorg/sponsorblock-plugin"
)

const (
	// SubjectStats is a request every bot answers with its numbers, like how many players are playing, see RequestStats.
	SubjectStats = "kittybot.bot.stats"
	// SubjectNodeMove is a request every bot answers after it moved its players off a Lavalink node, see RequestNodeMove.
	SubjectNodeMove = "kittybot.bot.node.move"
	// subjectPlayerGet is the prefix of the request/reply for a guild's player, see PlayerGetSubject.
	subjectPlayerGet = "kittybot.bot.player.get."
	// subjectPlayerCommand is the prefix of the request/reply that changes a guild's player, see PlayerCommandSubject.
	subjectPlayerCommand = "kittybot.bot.player.command."
	// SubjectPlayerSearch is a request/reply that loads tracks without playing them. Any bot can, so one of them does.
	SubjectPlayerSearch = "kittybot.bot.player.search"
	// SubjectLyrics is a request/reply for a song's lyrics. Any bot can, so one of them does.
	SubjectLyrics = "kittybot.bot.lyrics"
	// SubjectPlayerWatch is published by the backend while someone watches a guild's player,
	// so the bot only builds player events for guilds someone looks at.
	SubjectPlayerWatch = "kittybot.bot.player.watch"
	// SubjectSettingsChanged is published by the backend when someone saved a guild's settings on the website.
	SubjectSettingsChanged = "kittybot.bot.settings_changed"
	// SubjectMemberChanged is published by the bots when someone's roles or permissions changed, so the backend asks Discord
	// about them again.
	SubjectMemberChanged = "kittybot.bot.member_changed"
	// subjectPlayerEvents is the prefix of the subject the bot publishes a guild's player on when it changes.
	subjectPlayerEvents = "kittybot.bot.player.events."
)

// AllShards stands for every shard in PlayerGetSubject and PlayerCommandSubject, for a bot that handles all of them.
const AllShards = -1

func shardToken(shard int) string {
	if shard == AllShards {
		return "*"
	}
	return strconv.Itoa(shard)
}

// PlayerGetSubject is the subject to ask for the player of a guild on the shard.
func PlayerGetSubject(shard int) string {
	return subjectPlayerGet + shardToken(shard)
}

// PlayerCommandSubject is the subject to change the player of a guild on the shard.
func PlayerCommandSubject(shard int) string {
	return subjectPlayerCommand + shardToken(shard)
}

// PlayerEventsSubject is the subject the bot publishes the guild's Player on whenever it changes.
func PlayerEventsSubject(guildID snowflake.ID) string {
	return subjectPlayerEvents + guildID.String()
}

// WatchInterval is how often the backend republishes a PlayerWatch while someone watches.
// The bot stops publishing a guild's events after missing two of them.
const WatchInterval = 30 * time.Second

// SettingsChanged says whose settings were saved.
type SettingsChanged struct {
	GuildID snowflake.ID `json:"guild_id"`
}

// MemberChanged says who changed. UserID is 0 when it may be anyone in the guild.
type MemberChanged struct {
	GuildID snowflake.ID `json:"guild_id"`
	UserID  snowflake.ID `json:"user_id"`
}

// StatsRequest asks for the bot's numbers. With Ping set, it also measures how fast the Lavalink nodes answer. With
// Details, it does that and returns the players of all guilds and what the nodes tell about themselves.
type StatsRequest struct {
	Ping    bool `json:"ping,omitzero"`
	Details bool `json:"details,omitzero"`
}

type StatsResponse struct {
	// Players counts the players that are playing a track.
	Players int `json:"players"`
	// VoiceConnections counts the voice channels the bot is in, playing or not.
	VoiceConnections int       `json:"voice_connections"`
	Commands         int       `json:"commands"`
	Version          string    `json:"version"`
	Commit           string    `json:"commit"`
	Started          time.Time `json:"started"`
	// Shards are the shards the bot handles, empty for all of them, and ShardCount how many there are, if it knows.
	Shards     []int         `json:"shards,omitempty"`
	ShardCount int           `json:"shard_count,omitzero"`
	Nodes      []NodeStatus  `json:"nodes,omitempty"`
	Guilds     []GuildPlayer `json:"guilds,omitempty"`
}

// Stats are the numbers of all bots together.
type Stats struct {
	StatsResponse
	// Bots is how many bots answered.
	Bots int
}

// Handles is whether one of the bots handles the shard.
func (s Stats) Handles(shard int) bool {
	return s.Bots > 0 && (len(s.Shards) == 0 || slices.Contains(s.Shards, shard))
}

// MergeStats adds up the answers of the bots. The build and start are the ones of the bot that runs the longest.
func MergeStats(responses []StatsResponse) Stats {
	stats := Stats{Bots: len(responses)}
	// They answer in any order, so sort them by their shards to always get the same node names.
	responses = slices.Clone(responses)
	slices.SortStableFunc(responses, func(a, b StatsResponse) int { return slices.Compare(a.Shards, b.Shards) })
	all := false
	nodes := map[string]int{}
	for _, response := range responses {
		stats.Players += response.Players
		stats.VoiceConnections += response.VoiceConnections
		stats.Commands = max(stats.Commands, response.Commands)
		stats.ShardCount = max(stats.ShardCount, response.ShardCount)
		stats.Guilds = append(stats.Guilds, response.Guilds...)
		if stats.Started.IsZero() || response.Started.Before(stats.Started) {
			stats.Started, stats.Version, stats.Commit = response.Started, response.Version, response.Commit
		}
		all = all || len(response.Shards) == 0
		stats.Shards = append(stats.Shards, response.Shards...)
		// The bots share the nodes, so one that a bot reaches is online.
		for _, node := range response.Nodes {
			i, seen := nodes[node.key()]
			if !seen {
				nodes[node.key()] = len(stats.Nodes)
				stats.Nodes = append(stats.Nodes, node)
				continue
			}
			stats.Nodes[i] = stats.Nodes[i].merge(node)
		}
	}
	if all {
		stats.Shards = nil
	}
	return stats
}

// complete is whether every shard's bot answered.
func (s Stats) complete() bool {
	if s.Bots == 0 || len(s.Shards) == 0 {
		return s.Bots > 0
	}
	for shard := range s.ShardCount {
		if !slices.Contains(s.Shards, shard) {
			return false
		}
	}
	return s.ShardCount > 0
}

// NodeStatus is how a Lavalink node, which plays the music, is doing.
type NodeStatus struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Online  bool   `json:"online"`
	// Uptime is how long it runs in milliseconds, 0 until it told.
	Uptime int64 `json:"uptime,omitzero"`
	// Players are KittyBot's players on the node. Stats counts those of other bots as well.
	Players int            `json:"players"`
	Stats   lavalink.Stats `json:"stats"`
	// Ping is how long the node took to answer in milliseconds, 0 when it didn't or nobody asked.
	Ping int64 `json:"ping,omitzero"`
	// Info is what the node answers on /v4/info, as it is. It is only there when asked for, and when the node answered.
	Info jsontext.Value `json:"info,omitzero"`
}

// key tells the nodes apart. The bots can have different names for the same node.
func (n NodeStatus) key() string {
	if n.Address != "" {
		return n.Address
	}
	return n.Name
}

// merge puts together what two bots know about the same node.
func (n NodeStatus) merge(other NodeStatus) NodeStatus {
	players := n.Players + other.Players
	// A bot that can't reach the node knows less about it.
	if !n.Online && other.Online || n.Online == other.Online && n.Ping == 0 && other.Ping > 0 {
		other.Name = n.Name
		n, other = other, n
	}
	n.Players = players
	n.Uptime = max(n.Uptime, other.Uptime)
	if n.Info == nil {
		n.Info = other.Info
	}
	return n
}

// NodeMoveRequest asks the bots to move their players off a Lavalink node. From and To are addresses, since the bots can
// have different names for the same node. Without To, each bot takes its node with the least to do.
type NodeMoveRequest struct {
	From string `json:"from"`
	To   string `json:"to,omitempty"`
}

type NodeMoveResponse struct {
	Error *Error `json:"error,omitzero"`
	// Shards and ShardCount are those of StatsResponse.
	Shards     []int `json:"shards,omitempty"`
	ShardCount int   `json:"shard_count,omitzero"`
	// Players is how many players the node had, and Moved how many of them are on another node now. The rest waits for one.
	Players int `json:"players"`
	Moved   int `json:"moved"`
}

// mergeNodeMoves adds up the answers of the bots, with the first error.
func mergeNodeMoves(responses []NodeMoveResponse) (merged NodeMoveResponse) {
	for _, response := range responses {
		merged.Players += response.Players
		merged.Moved += response.Moved
		if merged.Error == nil {
			merged.Error = response.Error
		}
	}
	return merged
}

// GuildPlayer sums up one guild's player for the dev page.
type GuildPlayer struct {
	GuildID     snowflake.ID `json:"guild_id"`
	Playing     bool         `json:"playing"`
	QueueSize   int          `json:"queue_size"`
	HistorySize int          `json:"history_size"`
}

// PlayerWatch is published while someone watches the guild's player.
type PlayerWatch struct {
	GuildID snowflake.ID `json:"guild_id"`
}

// PlayerRequest asks for a guild's player. With UserID set, the response says whether that user is a DJ.
type PlayerRequest struct {
	GuildID snowflake.ID `json:"guild_id"`
	UserID  snowflake.ID `json:"user_id,omitzero"`
}

// Player is a guild's player as the website shows it.
type Player struct {
	GuildID snowflake.ID `json:"guild_id"`
	// Active is false when the bot has no player in the guild; the fields about the music are then empty.
	Active bool `json:"active"`
	// VoiceChannelID is the voice channel the bot is in, also without a player.
	VoiceChannelID *snowflake.ID `json:"voice_channel_id"`
	Track          *Track        `json:"track"`
	// Position is how far into Track the player was at PositionAt, in milliseconds.
	Position   int64     `json:"position"`
	PositionAt time.Time `json:"position_at"`
	// Speed is how much of the song plays in a second right now. After a change it takes some seconds to be the filters'.
	Speed  float64 `json:"speed"`
	Paused bool    `json:"paused"`
	// Waiting is whether the player waits for a music server, since its own went offline.
	Waiting bool `json:"waiting,omitzero"`
	Volume  int  `json:"volume"`
	// QueueType is normal, repeat_track or repeat_queue.
	QueueType string `json:"queue_type"`
	// Autoplay is whether similar songs are queued once the queue runs out.
	Autoplay bool    `json:"autoplay"`
	Queue    []Track `json:"queue"`
	History  []Track `json:"history"`
	// Filters change how the music sounds.
	Filters lavalink.Filters `json:"filters"`
	// DJ is the guild's DJ mode, nil when the guild has no DJ role.
	DJ *DJMode `json:"dj"`
	// Votes are the votes running about the music, see ProposalVote.
	Votes []Proposal `json:"votes"`
	// Chapters are the chapters of the playing song, from YouTube. Empty when it has none.
	Chapters []Chapter `json:"chapters"`
	// ChaptersFailed is true when the playing song's chapters couldn't be loaded, so it isn't known whether it has any.
	ChaptersFailed bool `json:"chapters_failed"`
	// Segments are the parts of the playing song SponsorBlock skips. Empty when it skips none.
	Segments []Segment `json:"segments"`
}

// Chapter is a part of a song with a name, from Start to End in milliseconds.
type Chapter struct {
	Name  string `json:"name"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
}

// Segment is a part of a song SponsorBlock skips, from Start to End in milliseconds.
type Segment struct {
	Category string `json:"category"`
	// Label is what the settings call the category.
	Label string `json:"label"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
}

// DJMode is how the guild's DJ role works right now.
type DJMode struct {
	// Enabled is whether DJ mode is on; DJs turn it off and on.
	Enabled bool `json:"enabled"`
	// Active is whether DJ mode applies right now: it is on and a DJ is in the bot's voice channel.
	// While it applies, what non-DJs do to the music becomes a Proposal a DJ approves or denies.
	Active    bool       `json:"active"`
	Proposals []Proposal `json:"proposals"`
	// Muted are the users DJs keep from proposing. Only DJs get to see them.
	Muted []Mute `json:"muted,omitempty"`
}

// Mute keeps a user from proposing anything until it ends.
type Mute struct {
	UserID snowflake.ID `json:"user_id"`
	Until  time.Time    `json:"until"`
}

// ProposalKind is who decides on a Proposal.
type ProposalKind string

const (
	// ProposalDJ waits for a DJ to approve or deny it.
	ProposalDJ ProposalKind = "dj"
	// ProposalVote passes once more than half of the listeners voted for it.
	ProposalVote ProposalKind = "vote"
)

// Proposal is something someone wants to do to the music: for a non-DJ while DJ mode applies, waiting for a DJ, or
// something that throws away songs others queued, waiting for the listeners' votes.
type Proposal struct {
	ID     string       `json:"id"`
	Kind   ProposalKind `json:"kind"`
	UserID snowflake.ID `json:"user_id"`
	Action PlayerAction `json:"action"`
	// Description says what happens if it passes, like "skip Never Gonna Give You Up".
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	// Voters are who voted for a vote, who proposed it first. Only the ones still listening count.
	Voters []snowflake.ID `json:"voters,omitempty"`
	// Votes counts the Voters still listening, and Needed is how many votes it takes to pass.
	Votes  int `json:"votes,omitzero"`
	Needed int `json:"needed,omitzero"`
}

// Track is a song of a player. Encoded is only set where it is needed to play it, like search results.
type Track struct {
	Encoded     string       `json:"encoded,omitempty"`
	Title       string       `json:"title"`
	Author      string       `json:"author"`
	URI         string       `json:"uri,omitempty"`
	ArtworkURL  string       `json:"artwork_url,omitempty"`
	SourceName  string       `json:"source_name"`
	Length      int64        `json:"length"`
	IsStream    bool         `json:"is_stream"`
	RequesterID snowflake.ID `json:"requester_id,omitzero"`
	ISRC        string       `json:"isrc,omitempty"`

	// What LavaSrc knows on top, for Spotify, Apple Music, Deezer and the like. Empty for other sources.
	AlbumName        string `json:"album_name,omitempty"`
	AlbumURL         string `json:"album_url,omitempty"`
	ArtistURL        string `json:"artist_url,omitempty"`
	ArtistArtworkURL string `json:"artist_artwork_url,omitempty"`
	PreviewURL       string `json:"preview_url,omitempty"`
}

// NewTrack describes a Lavalink track for the website, with what LavaSrc adds when it loaded the track.
func NewTrack(track lavalink.Track) Track {
	var info lavasrc.TrackInfo
	_ = track.PluginInfo.Unmarshal(&info)
	wire := Track{
		Title:            track.Info.Title,
		Author:           track.Info.Author,
		SourceName:       track.Info.SourceName,
		Length:           track.Info.Length.Milliseconds(),
		IsStream:         track.Info.IsStream,
		AlbumName:        info.AlbumName,
		AlbumURL:         info.AlbumURL,
		ArtistURL:        info.ArtistURL,
		ArtistArtworkURL: info.ArtistArtworkURL,
		PreviewURL:       info.PreviewURL,
	}
	if track.Info.URI != nil {
		wire.URI = *track.Info.URI
	}
	if track.Info.ArtworkURL != nil {
		wire.ArtworkURL = *track.Info.ArtworkURL
	}
	if track.Info.ISRC != nil {
		wire.ISRC = *track.Info.ISRC
	}
	return wire
}

// PlayerAction is what a PlayerCommand does.
type PlayerAction string

const (
	// ActionPlay queues Query, or the tracks in Encoded, joining the user's voice channel if needed.
	ActionPlay     PlayerAction = "play"
	ActionPause    PlayerAction = "pause"
	ActionResume   PlayerAction = "resume"
	ActionStop     PlayerAction = "stop"
	ActionNext     PlayerAction = "next"
	ActionPrevious PlayerAction = "previous"
	// ActionSeek seeks to Position.
	ActionSeek PlayerAction = "seek"
	// ActionVolume sets Volume.
	ActionVolume PlayerAction = "volume"
	// ActionQueueRemove removes the queue track at Index, or the ones at Indices.
	ActionQueueRemove PlayerAction = "queue_remove"
	// ActionQueueMove moves the queue track at Index to To.
	ActionQueueMove PlayerAction = "queue_move"
	// ActionQueueSwap swaps the queue tracks at Index and To.
	ActionQueueSwap PlayerAction = "queue_swap"
	// ActionQueueDedupe removes the songs that are in the queue more than once, keeping the first.
	ActionQueueDedupe PlayerAction = "queue_dedupe"
	// ActionQueueJump plays the queue track at Index right away, skipping the ones before it.
	ActionQueueJump    PlayerAction = "queue_jump"
	ActionQueueShuffle PlayerAction = "queue_shuffle"
	ActionQueueClear   PlayerAction = "queue_clear"
	// ActionQueueType sets QueueType.
	ActionQueueType    PlayerAction = "queue_type"
	ActionHistoryClear PlayerAction = "history_clear"
	// ActionLike adds the playing track to the user's liked songs.
	ActionLike PlayerAction = "like"
	// ActionProposalApprove runs the Proposal a non-DJ made. Only DJs may.
	ActionProposalApprove PlayerAction = "proposal_approve"
	// ActionProposalDeny drops the Proposal a non-DJ made. Only DJs may.
	ActionProposalDeny PlayerAction = "proposal_deny"
	// ActionProposalMute denies the Proposal and keeps who made it from proposing for a while. Only DJs may.
	ActionProposalMute PlayerAction = "proposal_mute"
	// ActionUnmute lets the muted Target propose again. Only DJs may.
	ActionUnmute PlayerAction = "unmute"
	// ActionVote votes for the vote Proposal.
	ActionVote PlayerAction = "vote"
	// ActionFilters replaces the filters with Filters.
	ActionFilters PlayerAction = "filters"
	// ActionDJMode turns the guild's DJ mode on or off, as Enabled says. Only DJs may.
	ActionDJMode PlayerAction = "dj_mode"
	// ActionTimeout turns pausing and leaving once everyone left on or off, as Enabled says, until the player ends.
	ActionTimeout PlayerAction = "timeout"
	// ActionAutoplay turns queueing similar songs once the queue runs out on or off, as Enabled says, until the player ends.
	ActionAutoplay PlayerAction = "autoplay"
)

// PlayerCommand changes a guild's player on behalf of UserID, with the same checks as the slash commands.
type PlayerCommand struct {
	GuildID snowflake.ID `json:"guild_id"`
	UserID  snowflake.ID `json:"user_id"`
	Action  PlayerAction `json:"action"`

	Query     string   `json:"query,omitempty"`
	Encoded   []string `json:"encoded,omitempty"`
	Position  int64    `json:"position,omitzero"`
	Volume    int      `json:"volume,omitzero"`
	Index     int      `json:"index,omitzero"`
	Indices   []int    `json:"indices,omitempty"`
	To        int      `json:"to,omitzero"`
	QueueType string   `json:"queue_type,omitempty"`
	Proposal  string   `json:"proposal,omitempty"`
	Enabled   bool     `json:"enabled,omitzero"`

	Target  snowflake.ID      `json:"target,omitzero"`
	Filters *lavalink.Filters `json:"filters,omitzero"`
}

// ErrorCode says why a request failed, so the backend can pick an HTTP status.
type ErrorCode string

const (
	ErrorBadRequest ErrorCode = "bad_request"
	// ErrorNoPlayer means the guild has no player to change.
	ErrorNoPlayer ErrorCode = "no_player"
	// ErrorNotInVoice means the user has to join a voice channel first.
	ErrorNotInVoice ErrorCode = "not_in_voice"
	// ErrorForbidden means the user isn't a DJ, or the bot lacks permissions.
	ErrorForbidden ErrorCode = "forbidden"
	ErrorNotFound  ErrorCode = "not_found"
	ErrorFailed    ErrorCode = "failed"
)

// Error is a failed request, with a message to show the user.
type Error struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

func (e *Error) Error() string {
	return e.Message
}

// PlayerResponse answers a PlayerRequest or a PlayerCommand.
type PlayerResponse struct {
	Error *Error `json:"error,omitzero"`
	// Message describes what the command did, like "Added 3 songs to the queue".
	Message string  `json:"message,omitempty"`
	Player  *Player `json:"player,omitzero"`
	// ViewerDJ is whether the user of the request is a DJ in the guild, so the website shows them the proposals.
	ViewerDJ bool `json:"viewer_dj,omitzero"`
}

// SearchRequest loads tracks for Query. Source is a Lavalink search prefix like ytsearch, used when Query isn't a URL.
type SearchRequest struct {
	Query  string `json:"query"`
	Source string `json:"source,omitempty"`
}

type SearchResponse struct {
	Error *Error `json:"error,omitzero"`
	// Playlist is the name of the playlist, album or artist Query loaded, if it loaded one.
	Playlist string  `json:"playlist,omitempty"`
	Tracks   []Track `json:"tracks"`
	// Collections are the albums, artists and playlists a search found. Searching for a URL of one loads its songs.
	Collections []Collection `json:"collections,omitempty"`
}

// LyricsRequest asks for the lyrics of the encoded Track.
type LyricsRequest struct {
	Track string `json:"track"`
}

type LyricsResponse struct {
	Error *Error `json:"error,omitzero"`
	// Lyrics is nil when nobody has lyrics for the song.
	Lyrics *Lyrics `json:"lyrics"`
}

// Lyrics are a song's lyrics. Synced lyrics have Lines, with when each is sung; Text has them all either way.
type Lyrics struct {
	// Source is the music service that had them, Provider who wrote them down, like Musixmatch.
	Source   string       `json:"source"`
	Provider string       `json:"provider,omitempty"`
	Text     string       `json:"text"`
	Lines    []LyricsLine `json:"lines"`
}

// LyricsLine is a line of synced lyrics, sung from Start for Duration, in milliseconds into the song.
type LyricsLine struct {
	Start    int64  `json:"start"`
	Duration int64  `json:"duration"`
	Line     string `json:"line"`
}

// Collection is an album, artist or playlist on a music service.
type Collection struct {
	// Type is album, artist or playlist.
	Type       string `json:"type"`
	Name       string `json:"name"`
	Author     string `json:"author,omitempty"`
	URL        string `json:"url"`
	ArtworkURL string `json:"artwork_url,omitempty"`
	// Tracks is how many songs it has, 0 when that isn't known.
	Tracks int `json:"tracks,omitzero"`
}

// SponsorBlockCategory is a kind of part of YouTube videos SponsorBlock can skip, as the settings offer it.
type SponsorBlockCategory struct {
	Category    string `json:"category"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// SponsorBlockCategories are the kinds of parts the settings offer, in the order they show them.
var SponsorBlockCategories = []SponsorBlockCategory{
	{sponsorblock.SegmentCategoryMusicOfftopic, "Non-music parts", "Talking and skits in music videos"},
	{sponsorblock.SegmentCategorySponsor, "Sponsors", "Paid promotion"},
	{sponsorblock.SegmentCategorySelfpromo, "Self-promotion", "Merch, donations and shoutouts"},
	{sponsorblock.SegmentCategoryInteraction, "Interaction reminders", "Asking to like, subscribe or follow"},
	{sponsorblock.SegmentCategoryIntro, "Intros", "Intro animations and pauses"},
	{sponsorblock.SegmentCategoryOutro, "Outros", "Endcards and credits"},
	{sponsorblock.SegmentCategoryPreview, "Previews", "Recaps and previews of what comes"},
	{sponsorblock.SegmentCategoryFiller, "Filler", "Tangents and jokes that aren't needed"},
}

// SponsorBlockLabel is what the settings call the category, or the category itself when they don't offer it.
func SponsorBlockLabel(category string) string {
	for _, c := range SponsorBlockCategories {
		if c.Category == category {
			return c.Label
		}
	}
	return category
}

// IsSponsorBlockCategory reports whether the settings offer the category.
func IsSponsorBlockCategory(category string) bool {
	for _, c := range SponsorBlockCategories {
		if c.Category == category {
			return true
		}
	}
	return false
}
