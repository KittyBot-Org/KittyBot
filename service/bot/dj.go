package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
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
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/cacheclient"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/internal/filters"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// DJ mode: when a guild has a DJ role, DJ mode is on, and a DJ is in the bot's voice channel, what non-DJs do to the
// music becomes a proposal that a DJ approves or denies, on Discord or on the website. Without a DJ listening,
// everyone controls the music as usual. DJ mode is on by default, and DJs can turn it off and on again.

const (
	// proposalTTL is how long a proposal waits for a DJ.
	proposalTTL = 5 * time.Minute
	// maxProposals caps the proposals waiting in a guild, so nobody can flood the DJs.
	maxProposals = 10
	// maxUserProposals caps how many of them are from one person.
	maxUserProposals = 2
	// proposalPause is how long someone waits between proposals.
	proposalPause = 10 * time.Second
	// deniedPause is how long someone waits after a DJ denied them. It doubles with each denial in a row, up to
	// maxDeniedPause, and an approval resets it.
	deniedPause    = 30 * time.Second
	maxDeniedPause = 10 * time.Minute
	// mutePause is how long someone waits after a DJ muted them.
	mutePause = 30 * time.Minute
	// proposalSweepInterval is how often expired proposals, and the ones of players that are gone, are dropped.
	proposalSweepInterval = 15 * time.Second
)

// Verdict is what a DJ decides about a proposal. Its value is the end of the button's custom id.
type Verdict string

const (
	VerdictApprove Verdict = "approve"
	VerdictDeny    Verdict = "deny"
	// VerdictMute denies everything the user proposed and keeps them from proposing for mutePause.
	VerdictMute Verdict = "mute"
)

// IsDJMember reports whether a member is a DJ: administrators and members with the DJ role are.
// Without a DJ role nobody is.
func IsDJMember(djRoleID int64, roleIDs []snowflake.ID, permissions discord.Permissions) bool {
	if djRoleID <= 0 {
		return false
	}
	return permissions.Has(discord.PermissionAdministrator) || slices.Contains(roleIDs, snowflake.ID(djRoleID))
}

// djModeApplies reports whether DJ mode applies in the guild: it has a DJ role, DJ mode is on, and one of the
// listeners, the members in the bot's voice channel, is a DJ.
func djModeApplies(settings dbsqlc.Guild, listeners []cacheclient.VoiceMember) bool {
	if settings.DjRoleID <= 0 || !settings.DjModeEnabled {
		return false
	}
	return slices.ContainsFunc(listeners, func(listener cacheclient.VoiceMember) bool {
		return !listener.Member.User.Bot && IsDJMember(settings.DjRoleID, listener.Member.RoleIDs, listener.Permissions)
	})
}

// voiceMemberCache is the part of the gateway cache that lists who is in a voice channel.
type voiceMemberCache interface {
	VoiceMembers(guildID snowflake.ID, channelID snowflake.ID) ([]cacheclient.VoiceMember, bool)
}

// listeners returns the members in the bot's voice channel in the guild, none when the bot isn't in one.
func (b *Bot) listeners(guildID snowflake.ID) []cacheclient.VoiceMember {
	voiceState, ok := b.Discord.Caches.VoiceState(guildID, b.Discord.ApplicationID)
	if !ok || voiceState.ChannelID == nil {
		return nil
	}
	listeners, _ := b.voiceMembers(guildID, *voiceState.ChannelID)
	return listeners
}

// voiceMembers returns the members in a voice channel, and whether the gateway could tell. The voice states are only in
// the gateway's cache, so Caches.VoiceStates is always empty here.
func (b *Bot) voiceMembers(guildID snowflake.ID, channelID snowflake.ID) ([]cacheclient.VoiceMember, bool) {
	members, ok := b.Discord.Caches.(voiceMemberCache)
	if !ok {
		return nil, false
	}
	return members.VoiceMembers(guildID, channelID)
}

// MayControl reports whether the member may change the guild's player right away. DJs always may, and so does
// everyone while DJ mode doesn't apply. Otherwise what they want to do becomes a proposal, see Propose.
func (b *Bot) MayControl(ctx context.Context, guildID snowflake.ID, roleIDs []snowflake.ID, permissions discord.Permissions) bool {
	settings, err := b.Database.GuildSettings(ctx, int64(guildID))
	if err != nil {
		slog.ErrorContext(ctx, "failed to load guild settings", slog.String("guild_id", guildID.String()), tint.Err(err))
		return true
	}
	if settings.DjRoleID <= 0 || !settings.DjModeEnabled || IsDJMember(settings.DjRoleID, roleIDs, permissions) {
		return true
	}
	return !djModeApplies(settings, b.listeners(guildID))
}

// MemberIsDJ reports whether the member is a DJ in the guild, which they need to decide on proposals and to turn
// DJ mode off and on.
func (b *Bot) MemberIsDJ(ctx context.Context, guildID snowflake.ID, roleIDs []snowflake.ID, permissions discord.Permissions) (bool, error) {
	settings, err := b.Database.GuildSettings(ctx, int64(guildID))
	if err != nil {
		return false, err
	}
	return IsDJMember(settings.DjRoleID, roleIDs, permissions), nil
}

// djSnapshot is the guild's DJ mode for the website, nil when the guild has no DJ role.
func (b *Bot) djSnapshot(ctx context.Context, guildID snowflake.ID, hasPlayer bool) *botwire.DJMode {
	settings, err := b.Database.GuildSettings(ctx, int64(guildID))
	if err != nil {
		slog.ErrorContext(ctx, "failed to load guild settings", slog.String("guild_id", guildID.String()), tint.Err(err))
		return nil
	}
	if settings.DjRoleID <= 0 {
		return nil
	}
	mode := &botwire.DJMode{
		Enabled:   settings.DjModeEnabled,
		Proposals: b.proposals.list(guildID, botwire.ProposalDJ, time.Now()),
		Muted:     b.proposals.muted(guildID, time.Now()),
	}
	if hasPlayer {
		mode.Active = djModeApplies(settings, b.listeners(guildID))
	}
	return mode
}

// SetDJMode turns the guild's DJ mode on or off and remembers it.
func (b *Bot) SetDJMode(ctx context.Context, guildID snowflake.ID, enabled bool) error {
	if err := b.Database.SetGuildColumn(ctx, int64(guildID), "dj_mode_enabled", enabled); err != nil {
		return err
	}
	b.DJModeChanged(guildID, enabled)
	return nil
}

// DJModeChanged drops the waiting proposals once DJ mode is off, since everyone may do what they proposed now.
func (b *Bot) DJModeChanged(guildID snowflake.ID, enabled bool) {
	if !enabled {
		for _, p := range b.proposals.dropKind(guildID, botwire.ProposalDJ) {
			b.closeProposal(p, "DJ mode was turned off, so everyone can control the music again")
		}
	}
	b.PlayerChanged(guildID)
}

// proposal is a botwire.Proposal with what the bot needs to run it later.
type proposal struct {
	botwire.Proposal
	GuildID snowflake.ID
	Command botwire.PlayerCommand
	// Track is the encoded track that played when it was proposed, for proposals about the playing song,
	// so approving a skip doesn't skip the song after it.
	Track string
	// Targets are the encoded queue tracks the proposal is about, so it finds them after the queue changed.
	Targets []string
	// ChannelID and MessageID are the Discord message asking the DJs, 0 when there is none.
	ChannelID snowflake.ID
	MessageID snowflake.ID
	// Token is the interaction whose reply asks the DJs, empty when a message of its own does. It works for
	// 15 minutes, longer than a proposal waits.
	Token string

	// key is the same for proposals that would do the same, so the DJs get asked once.
	key string
}

var errTooManyProposals = errors.New("too many proposals")

// proposalStore keeps the proposals waiting for a DJ, by guild. It is only in memory: a restart forgets them,
// which is fine for something that expires after minutes anyway.
type proposalStore struct {
	mu     sync.Mutex
	guilds map[snowflake.ID][]*proposal
	// proposers slow down who proposes a lot, or what DJs keep denying.
	proposers map[proposerKey]proposer
}

type proposerKey struct {
	guildID snowflake.ID
	userID  snowflake.ID
}

type proposer struct {
	// next is when they may propose again.
	next time.Time
	// denied counts their denials in a row.
	denied int
	// muted is set when a DJ muted them.
	muted bool
}

// wait returns a *botwire.Error to show the user while they can't propose anything yet.
func (s *proposalStore) wait(guildID snowflake.ID, userID snowflake.ID, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waitLocked(guildID, userID, now)
}

func (s *proposalStore) waitLocked(guildID snowflake.ID, userID snowflake.ID, now time.Time) error {
	from := s.proposers[proposerKey{guildID, userID}]
	if left := from.next.Sub(now); left > 0 {
		if from.muted {
			return playerError(botwire.ErrorForbidden, "A DJ muted your requests, you can ask again in %s", formatWait(left))
		}
		if from.denied > 0 {
			return playerError(botwire.ErrorForbidden, "A DJ said no, you can ask again in %s", formatWait(left))
		}
		return playerError(botwire.ErrorForbidden, "Slow down, you can ask again in %s", formatWait(left))
	}
	waiting := 0
	for _, p := range s.guilds[guildID] {
		if p.UserID == userID && now.Before(p.ExpiresAt) {
			waiting++
		}
	}
	if waiting >= maxUserProposals {
		return playerError(botwire.ErrorForbidden, "You asked for %d things already, wait until they are decided", waiting)
	}
	return nil
}

// decided remembers what a DJ said to the user: denials make them wait, longer each time in a row.
func (s *proposalStore) decided(guildID snowflake.ID, userID snowflake.ID, verdict Verdict, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := proposerKey{guildID, userID}
	if verdict == VerdictApprove {
		delete(s.proposers, key)
		return
	}
	from := s.proposers[key]
	if verdict == VerdictMute {
		s.setProposer(key, proposer{next: now.Add(mutePause), denied: from.denied + 1, muted: true})
		return
	}
	pause := maxDeniedPause
	// Past this many doublings it is at the maximum anyway.
	if from.denied < 5 {
		pause = min(deniedPause<<from.denied, maxDeniedPause)
	}
	from.denied++
	from.muted = false
	from.next = now.Add(pause)
	s.setProposer(key, from)
}

// unmute lets a muted user propose again. It returns false when they weren't muted (any more).
func (s *proposalStore) unmute(guildID snowflake.ID, userID snowflake.ID, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := proposerKey{guildID, userID}
	from := s.proposers[key]
	if !from.muted || !now.Before(from.next) {
		return false
	}
	delete(s.proposers, key)
	return true
}

// muted lists who is muted in the guild, whose mute ends first first.
func (s *proposalStore) muted(guildID snowflake.ID, now time.Time) []botwire.Mute {
	s.mu.Lock()
	defer s.mu.Unlock()
	var mutes []botwire.Mute
	for key, from := range s.proposers {
		if key.guildID == guildID && from.muted && now.Before(from.next) {
			mutes = append(mutes, botwire.Mute{UserID: key.userID, Until: from.next})
		}
	}
	slices.SortFunc(mutes, func(a, b botwire.Mute) int { return a.Until.Compare(b.Until) })
	return mutes
}

// mutesEnded lists the guilds where a mute ended after since.
func (s *proposalStore) mutesEnded(since time.Time, now time.Time) []snowflake.ID {
	s.mu.Lock()
	defer s.mu.Unlock()
	var guildIDs []snowflake.ID
	for key, from := range s.proposers {
		if from.muted && from.next.After(since) && !from.next.After(now) {
			guildIDs = append(guildIDs, key.guildID)
		}
	}
	return guildIDs
}

// setProposer stores who proposed. Callers hold mu.
func (s *proposalStore) setProposer(key proposerKey, from proposer) {
	if s.proposers == nil {
		s.proposers = map[proposerKey]proposer{}
	}
	s.proposers[key] = from
}

// formatWait says how long to wait, like "25 seconds" or "4 minutes", rounded up.
func formatWait(wait time.Duration) string {
	count, unit := int((wait+time.Second-1)/time.Second), "second"
	if count > 90 {
		count, unit = int((wait+time.Minute-1)/time.Minute), "minute"
	}
	if count != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", count, unit)
}

// add stores a proposal. If an identical one is waiting already, it returns that one and false instead.
// It fails for someone who has to wait first, see wait.
func (s *proposalStore) add(p proposal, now time.Time) (proposal, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.guilds == nil {
		s.guilds = map[snowflake.ID][]*proposal{}
	}
	if p.Kind == "" {
		p.Kind = botwire.ProposalDJ
	}
	waiting := 0
	for _, existing := range s.guilds[p.GuildID] {
		if !now.Before(existing.ExpiresAt) {
			// Expired, the sweep drops it soon.
			continue
		}
		if existing.key == p.key {
			return *existing, false, nil
		}
		waiting++
	}
	if err := s.waitLocked(p.GuildID, p.UserID, now); err != nil {
		return proposal{}, false, err
	}
	if waiting >= maxProposals {
		return proposal{}, false, errTooManyProposals
	}
	key := proposerKey{p.GuildID, p.UserID}
	s.setProposer(key, proposer{next: now.Add(proposalPause), denied: s.proposers[key].denied})
	p.ID = newProposalID()
	p.CreatedAt = now
	p.ExpiresAt = now.Add(proposalTTL)
	if p.Kind == botwire.ProposalVote {
		p.ExpiresAt = now.Add(voteTTL)
		p.Voters = []snowflake.ID{p.UserID}
	}
	s.guilds[p.GuildID] = append(s.guilds[p.GuildID], &p)
	return p, true, nil
}

// setMessage remembers the Discord message that asks the DJs about a proposal.
func (s *proposalStore) setMessage(guildID snowflake.ID, id string, channelID snowflake.ID, messageID snowflake.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.guilds[guildID] {
		if p.ID == id {
			p.ChannelID = channelID
			p.MessageID = messageID
		}
	}
}

// take removes a waiting proposal to decide on it. Expired ones are left to the sweep.
func (s *proposalStore) take(guildID snowflake.ID, id string, now time.Time) (proposal, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	proposals := s.guilds[guildID]
	for i, p := range proposals {
		if p.ID != id {
			continue
		}
		if !now.Before(p.ExpiresAt) {
			return proposal{}, false
		}
		s.setGuild(guildID, slices.Delete(proposals, i, i+1))
		return *p, true
	}
	return proposal{}, false
}

// list returns the guild's waiting proposals of a kind, oldest first.
func (s *proposalStore) list(guildID snowflake.ID, kind botwire.ProposalKind, now time.Time) []botwire.Proposal {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []botwire.Proposal{}
	for _, p := range s.guilds[guildID] {
		if p.Kind == kind && now.Before(p.ExpiresAt) {
			proposal := p.Proposal
			proposal.Voters = slices.Clone(p.Voters)
			list = append(list, proposal)
		}
	}
	return list
}

// get returns a copy of a waiting proposal.
func (s *proposalStore) get(guildID snowflake.ID, id string, now time.Time) (proposal, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.guilds[guildID] {
		if p.ID == id && now.Before(p.ExpiresAt) {
			found := *p
			found.Voters = slices.Clone(p.Voters)
			return found, true
		}
	}
	return proposal{}, false
}

// vote adds the user's vote to a waiting vote. It returns the vote with it, and false when they had voted already.
func (s *proposalStore) vote(guildID snowflake.ID, id string, userID snowflake.ID, now time.Time) (proposal, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.guilds[guildID] {
		if p.ID != id || p.Kind != botwire.ProposalVote || !now.Before(p.ExpiresAt) {
			continue
		}
		added := !slices.Contains(p.Voters, userID)
		if added {
			p.Voters = append(p.Voters, userID)
		}
		found := *p
		found.Voters = slices.Clone(p.Voters)
		return found, added, true
	}
	return proposal{}, false, false
}

// drop removes all of the guild's proposals and returns them.
func (s *proposalStore) drop(guildID snowflake.ID) []proposal {
	s.mu.Lock()
	defer s.mu.Unlock()
	var dropped []proposal
	for _, p := range s.guilds[guildID] {
		dropped = append(dropped, *p)
	}
	delete(s.guilds, guildID)
	return dropped
}

// dropKind removes the guild's proposals of a kind and returns them.
func (s *proposalStore) dropKind(guildID snowflake.ID, kind botwire.ProposalKind) []proposal {
	s.mu.Lock()
	defer s.mu.Unlock()
	var dropped []proposal
	s.setGuild(guildID, slices.DeleteFunc(s.guilds[guildID], func(p *proposal) bool {
		if p.Kind != kind {
			return false
		}
		dropped = append(dropped, *p)
		return true
	}))
	return dropped
}

// votingGuilds lists the guilds with votes running.
func (s *proposalStore) votingGuilds() []snowflake.ID {
	s.mu.Lock()
	defer s.mu.Unlock()
	var guildIDs []snowflake.ID
	for guildID, proposals := range s.guilds {
		if slices.ContainsFunc(proposals, func(p *proposal) bool { return p.Kind == botwire.ProposalVote }) {
			guildIDs = append(guildIDs, guildID)
		}
	}
	return guildIDs
}

// dropUser removes the user's proposals in the guild and returns them.
func (s *proposalStore) dropUser(guildID snowflake.ID, userID snowflake.ID) []proposal {
	s.mu.Lock()
	defer s.mu.Unlock()
	var dropped []proposal
	s.setGuild(guildID, slices.DeleteFunc(s.guilds[guildID], func(p *proposal) bool {
		if p.UserID != userID || p.Kind != botwire.ProposalDJ {
			return false
		}
		dropped = append(dropped, *p)
		return true
	}))
	return dropped
}

// sweep removes the proposals that expired, and those of guilds without a player, which alive tells.
func (s *proposalStore) sweep(now time.Time, alive func(guildID snowflake.ID) bool) (expired []proposal, orphaned []proposal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, from := range s.proposers {
		// Denials are forgotten once someone held back for a while.
		if now.Sub(from.next) > maxDeniedPause {
			delete(s.proposers, key)
		}
	}
	for guildID, proposals := range s.guilds {
		if !alive(guildID) {
			for _, p := range proposals {
				orphaned = append(orphaned, *p)
			}
			delete(s.guilds, guildID)
			continue
		}
		kept := proposals[:0]
		for _, p := range proposals {
			if now.Before(p.ExpiresAt) {
				kept = append(kept, p)
			} else {
				expired = append(expired, *p)
			}
		}
		s.setGuild(guildID, kept)
	}
	return expired, orphaned
}

// setGuild stores the guild's proposals, forgetting the guild when it has none left. Callers hold mu.
func (s *proposalStore) setGuild(guildID snowflake.ID, proposals []*proposal) {
	if len(proposals) == 0 {
		delete(s.guilds, guildID)
		return
	}
	s.guilds[guildID] = proposals
}

func newProposalID() string {
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	return hex.EncodeToString(id)
}

// Ask is where Discord shows the question to the DJs. The zero value leaves it to the website.
type Ask struct {
	// ChannelID is the channel to post the question in.
	ChannelID snowflake.ID
	// Token is an interaction to ask in the reply of instead. Whoever proposes replies to it with ProposalMessage.
	Token string
}

// Propose asks the DJs to approve what a non-DJ wants to do to the music. The question has buttons for the DJs and
// shows where ask says, and on the website's player either way. It returns the proposal, and false when the same one
// was waiting already.
func (b *Bot) Propose(ctx context.Context, command botwire.PlayerCommand, ask Ask) (botwire.Proposal, bool, error) {
	return b.propose(ctx, command, ask, "", botwire.ProposalDJ)
}

// propose is Propose with a description for commands that don't say it themselves, like adding songs, and the kind of
// proposal to make.
func (b *Bot) propose(ctx context.Context, command botwire.PlayerCommand, ask Ask, description string, kind botwire.ProposalKind) (botwire.Proposal, bool, error) {
	player := b.Lavalink.ExistingPlayer(command.GuildID)
	if player == nil || player.Node == nil {
		return botwire.Proposal{}, false, playerError(botwire.ErrorNoPlayer, "No player found")
	}
	p, err := b.newProposal(ctx, player, command, description)
	if err != nil {
		return botwire.Proposal{}, false, err
	}
	p.Kind = kind
	p.key = string(kind) + "|" + p.key
	p.Token = ask.Token
	p, created, err := b.proposals.add(p, time.Now())
	if errors.Is(err, errTooManyProposals) {
		return botwire.Proposal{}, false, playerError(botwire.ErrorForbidden, "Too many things are waiting to be decided already, try again later")
	}
	if err != nil || !created {
		return p.Proposal, false, err
	}
	b.proposalSweep.Do(func() { go b.sweepProposals() })

	if ask.Token == "" && ask.ChannelID != 0 {
		message := ProposalMessage(p.Proposal, b.WebPlayerURL(p.GuildID))
		if kind == botwire.ProposalVote {
			message = b.voteMessage(p)
		}
		if posted, err := b.Discord.Rest.CreateMessage(ask.ChannelID, message, rest.WithCtx(ctx)); err != nil {
			// The DJs can still decide on the website.
			slog.ErrorContext(ctx, "failed to post proposal", slog.String("guild_id", command.GuildID.String()), tint.Err(err))
		} else {
			b.proposals.setMessage(p.GuildID, p.ID, ask.ChannelID, posted.ID)
		}
	}
	b.PlayerChanged(command.GuildID)
	return p.Proposal, true, nil
}

// CheckProposer returns a *botwire.Error to show the user while they asked the DJs too much to propose anything else.
func (b *Bot) CheckProposer(guildID snowflake.ID, userID snowflake.ID) error {
	return b.proposals.wait(guildID, userID, time.Now())
}

// ProposeTracks asks the DJs to approve adding tracks to the queue for the user, see Propose. source describes where
// the tracks came from, e.g. " from album `x`".
func (b *Bot) ProposeTracks(ctx context.Context, guildID snowflake.ID, userID snowflake.ID, ask Ask, tracks []lavalink.Track, source string) (botwire.Proposal, bool, error) {
	command := botwire.PlayerCommand{GuildID: guildID, UserID: userID, Action: botwire.ActionPlay}
	for _, track := range tracks {
		command.Encoded = append(command.Encoded, track.Encoded)
	}
	return b.propose(ctx, command, ask, describeTracks(tracks, source), botwire.ProposalDJ)
}

// describeTracks says what adding the tracks does, to follow "wants to".
func describeTracks(tracks []lavalink.Track, source string) string {
	if len(tracks) == 1 {
		return "add " + tracks[0].Info.Title + " to the queue"
	}
	// The source is made for Discord's markdown, and the description shows on the website too.
	return fmt.Sprintf("add %d songs%s to the queue", len(tracks), strings.ReplaceAll(source, "`", ""))
}

// newProposal describes what the command would do, and remembers the songs it is about.
func (b *Bot) newProposal(ctx context.Context, player *disgolink.Player, command botwire.PlayerCommand, description string) (proposal, error) {
	p := proposal{
		Proposal: botwire.Proposal{UserID: command.UserID, Action: command.Action},
		GuildID:  command.GuildID,
		Command:  command,
	}
	playing := "the song"
	if player.Track != nil {
		playing = player.Track.Info.Title
	}
	// queueTrack returns the queue track at index, remembering it as a target. The queue is loaded once.
	var queue *lavaqueue.Queue
	queueTrack := func(index int) (lavalink.Track, error) {
		if queue == nil {
			loaded, err := lavaqueue.GetQueue(ctx, player.Node, command.GuildID)
			if err != nil {
				return lavalink.Track{}, err
			}
			queue = loaded
		}
		if index < 0 || index >= len(queue.Tracks) {
			return lavalink.Track{}, playerError(botwire.ErrorNotFound, "That song isn't in the queue anymore")
		}
		p.Targets = append(p.Targets, queue.Tracks[index].Encoded)
		return queue.Tracks[index], nil
	}

	switch command.Action {
	case botwire.ActionPlay:
		p.Description = description
	case botwire.ActionPause:
		p.Description = "pause the music"
	case botwire.ActionResume:
		p.Description = "resume the music"
	case botwire.ActionStop:
		p.Description = "stop the music"
	case botwire.ActionTimeout:
		p.Description = "keep the music playing when everyone leaves"
		if command.Enabled {
			p.Description = "stop the music when everyone leaves"
		}
	case botwire.ActionAutoplay:
		p.Description = "turn autoplay off"
		if command.Enabled {
			p.Description = "turn autoplay on"
		}
	case botwire.ActionNext:
		p.Description = "skip " + playing
		if player.Track != nil {
			p.Track = player.Track.Encoded
		}
	case botwire.ActionPrevious:
		p.Description = "go back to the previous song"
	case botwire.ActionSeek:
		if player.Track == nil {
			return proposal{}, playerError(botwire.ErrorNoPlayer, "Nothing is playing right now")
		}
		p.Description = fmt.Sprintf("seek to %s in %s", ui.FormatDuration(lavalink.Duration(max(command.Position, 0))), playing)
		p.Track = player.Track.Encoded
	case botwire.ActionVolume:
		p.Description = fmt.Sprintf("set the volume to %d%%", min(max(command.Volume, 0), 200))
	case botwire.ActionQueueRemove:
		if len(command.Indices) == 0 {
			track, err := queueTrack(command.Index)
			if err != nil {
				return proposal{}, err
			}
			p.Description = "remove " + track.Info.Title + " from the queue"
			break
		}
		indices := slices.Clone(command.Indices)
		slices.Sort(indices)
		indices = slices.Compact(indices)
		var title string
		for _, index := range indices {
			track, err := queueTrack(index)
			if err != nil {
				return proposal{}, err
			}
			title = track.Info.Title
		}
		p.Description = fmt.Sprintf("remove %d songs from the queue", len(indices))
		if len(indices) == 1 {
			p.Description = "remove " + title + " from the queue"
		}
	case botwire.ActionQueueMove:
		track, err := queueTrack(command.Index)
		if err != nil {
			return proposal{}, err
		}
		p.Description = fmt.Sprintf("move %s to position %d in the queue", track.Info.Title, command.To+1)
	case botwire.ActionQueueSwap:
		track, err := queueTrack(command.Index)
		if err != nil {
			return proposal{}, err
		}
		other, err := queueTrack(command.To)
		if err != nil {
			return proposal{}, err
		}
		p.Description = fmt.Sprintf("swap %s and %s in the queue", track.Info.Title, other.Info.Title)
	case botwire.ActionQueueDedupe:
		p.Description = "remove the songs that are in the queue more than once"
	case botwire.ActionQueueJump:
		track, err := queueTrack(command.Index)
		if err != nil {
			return proposal{}, err
		}
		p.Description = "play " + track.Info.Title + " now"
	case botwire.ActionQueueShuffle:
		p.Description = "shuffle the queue"
	case botwire.ActionQueueClear:
		p.Description = "clear the queue"
	case botwire.ActionQueueType:
		switch lavaqueue.QueueType(command.QueueType) {
		case lavaqueue.QueueTypeNormal:
			p.Description = "turn repeat off"
		case lavaqueue.QueueTypeRepeatTrack:
			p.Description = "repeat the song"
		case lavaqueue.QueueTypeRepeatQueue:
			p.Description = "repeat the queue"
		default:
			return proposal{}, playerError(botwire.ErrorBadRequest, "Unknown queue type %s", command.QueueType)
		}
	case botwire.ActionHistoryClear:
		p.Description = "clear the history"
	case botwire.ActionFilters:
		if command.Filters == nil {
			return proposal{}, playerError(botwire.ErrorBadRequest, "Tell me which filters to set")
		}
		p.Description = "turn the filters off"
		if name := filters.Name(*command.Filters); name != "" {
			p.Description = "set the filters to " + name
		}
	default:
		return proposal{}, playerError(botwire.ErrorBadRequest, "That can't be proposed")
	}
	// The key tells whether two proposals want the same, so the filters have to come out in the same order.
	wanted, _ := json.Marshal(command.Filters, json.Deterministic(true))
	p.key = fmt.Sprintf("%s|%d|%d|%d|%s|%s|%s|%s|%s", command.Action, command.Position, command.Volume, command.To, command.QueueType, p.Track, strings.Join(p.Targets, ","), strings.Join(command.Encoded, ","), wanted)
	return p, nil
}

// Decision is what became of a proposal a DJ decided on.
type Decision struct {
	Proposal botwire.Proposal
	// Message says what the approved command did, like "Playing Never Gonna Give You Up".
	Message string
	// Update is the proposal's Discord message, showing the outcome without the buttons.
	Update discord.MessageUpdate
}

// DecideProposal decides on a proposal for the DJ djID. An approved one runs right away, and muting who made it denies
// the others they have waiting too. The Discord message
// asking about it is edited unless editMessage is false, for a click on its buttons that updates it itself.
// A command that fails after the approval returns its error with the decision.
func (b *Bot) DecideProposal(ctx context.Context, guildID snowflake.ID, id string, djID snowflake.ID, verdict Verdict, editMessage bool) (Decision, error) {
	p, ok := b.proposals.take(guildID, id, time.Now())
	if !ok {
		return Decision{}, playerError(botwire.ErrorNotFound, "That proposal was decided on already, or it expired")
	}
	b.proposals.decided(guildID, p.UserID, verdict, time.Now())
	defer b.PlayerChanged(guildID)

	decision := Decision{Proposal: p.Proposal}
	var err error
	outcome := "Denied by " + discord.UserMention(djID)
	var buttons []discord.ActionRowSubComponent
	if verdict == VerdictMute {
		outcome += ", who muted their requests for " + formatWait(mutePause)
		buttons = append(buttons, discord.NewSecondaryButton("Unmute", "/dj/unmute/"+p.UserID.String()))
		for _, other := range b.proposals.dropUser(guildID, p.UserID) {
			b.closeProposal(other, outcome)
		}
	}
	if verdict == VerdictApprove {
		var command botwire.PlayerCommand
		if command, err = b.retarget(ctx, p); err == nil {
			decision.Message, err = b.RunPlayerCommand(ctx, command)
		}
		outcome = "Approved by " + discord.UserMention(djID)
		if err != nil {
			var wireErr *botwire.Error
			if !errors.As(err, &wireErr) {
				slog.ErrorContext(ctx, "failed to run proposal", slog.String("action", string(p.Action)), slog.String("guild_id", guildID.String()), tint.Err(err))
				err = playerError(botwire.ErrorFailed, "Something went wrong, please try again")
			}
			outcome += ", but it didn't work: " + err.Error()
		} else if decision.Message != "" {
			outcome += " · " + decision.Message
		}
	}
	decision.Update = ui.UpdateComponents(proposalOutcome(p, outcome, buttons...)...)
	decision.Update.AllowedMentions = &discord.AllowedMentions{}
	if editMessage {
		b.closeProposal(p, outcome, buttons...)
	}
	return decision, err
}

// retarget points the proposal's command at the songs it was about, which may have moved in the queue since.
func (b *Bot) retarget(ctx context.Context, p proposal) (botwire.PlayerCommand, error) {
	command := p.Command
	player := b.Lavalink.ExistingPlayer(p.GuildID)
	if player == nil || player.Node == nil {
		return command, playerError(botwire.ErrorNoPlayer, "No player found")
	}
	if p.Track != "" && (player.Track == nil || player.Track.Encoded != p.Track) {
		return command, playerError(botwire.ErrorNotFound, "That song isn't playing anymore")
	}
	if len(p.Targets) == 0 {
		return command, nil
	}
	queue, err := lavaqueue.GetQueue(ctx, player.Node, p.GuildID)
	if err != nil {
		return command, err
	}
	encoded := make([]string, len(queue.Tracks))
	for i, track := range queue.Tracks {
		encoded[i] = track.Encoded
	}
	gone := playerError(botwire.ErrorNotFound, "That song isn't in the queue anymore")
	if command.Action == botwire.ActionQueueRemove && len(command.Indices) > 0 {
		indices := slices.Clone(command.Indices)
		slices.Sort(indices)
		indices = slices.Compact(indices)
		command.Indices = nil
		for i, target := range p.Targets {
			hint := -1
			if i < len(indices) {
				hint = indices[i]
			}
			if index := relocate(encoded, hint, target); index >= 0 && !slices.Contains(command.Indices, index) {
				command.Indices = append(command.Indices, index)
			}
		}
		if len(command.Indices) == 0 {
			return command, playerError(botwire.ErrorNotFound, "Those songs aren't in the queue anymore")
		}
		return command, nil
	}
	command.Index = relocate(encoded, command.Index, p.Targets[0])
	if command.Index < 0 {
		return command, gone
	}
	if command.Action == botwire.ActionQueueMove {
		command.To = min(max(command.To, 0), len(encoded)-1)
	}
	if command.Action == botwire.ActionQueueSwap && len(p.Targets) > 1 {
		command.To = relocate(encoded, command.To, p.Targets[1])
		if command.To < 0 {
			return command, gone
		}
	}
	return command, nil
}

// relocate finds the target track in the queue: at index if it is still there, else where it moved to.
// It returns -1 when the track left the queue.
func relocate(queue []string, index int, target string) int {
	if index >= 0 && index < len(queue) && queue[index] == target {
		return index
	}
	return slices.Index(queue, target)
}

// sweepProposals drops expired proposals, and those of players that are gone, until the bot stops.
func (b *Bot) sweepProposals() {
	ticker := time.NewTicker(proposalSweepInterval)
	defer ticker.Stop()
	last := time.Now()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-ticker.C:
		}
		now := time.Now()
		for _, guildID := range b.proposals.mutesEnded(last, now) {
			b.PlayerChanged(guildID)
		}
		last = now
		expired, orphaned := b.proposals.sweep(time.Now(), func(guildID snowflake.ID) bool {
			return b.Lavalink.ExistingPlayer(guildID) != nil
		})
		for _, p := range expired {
			if p.Kind == botwire.ProposalVote {
				b.closeProposal(p, "Not enough votes in time")
			} else {
				b.closeProposal(p, "Expired, no DJ answered in time")
			}
			b.PlayerChanged(p.GuildID)
		}
		// Listeners who leave count no more, so what is left of a vote may be enough now.
		for _, guildID := range b.proposals.votingGuilds() {
			b.tallyVotes(guildID)
		}
		for _, p := range orphaned {
			b.closeProposal(p, "The music stopped")
		}
	}
}

// closeProposal shows the outcome on the proposal's Discord message, if it has one.
func (b *Bot) closeProposal(p proposal, outcome string, buttons ...discord.ActionRowSubComponent) {
	if p.Token == "" && p.MessageID == 0 {
		return
	}
	update := ui.UpdateComponents(proposalOutcome(p, outcome, buttons...)...)
	update.AllowedMentions = &discord.AllowedMentions{}
	var err error
	if p.Token != "" {
		_, err = b.Discord.Rest.UpdateInteractionResponse(b.Discord.ApplicationID, p.Token, update)
	} else {
		_, err = b.Discord.Rest.UpdateMessage(p.ChannelID, p.MessageID, update)
	}
	if err != nil {
		slog.Error("failed to update proposal message", slog.String("guild_id", p.GuildID.String()), tint.Err(err))
	}
}

// ProposalCustomID is the custom id of one of a proposal's buttons.
func ProposalCustomID(id string, verdict Verdict) string {
	return "/dj/proposal/" + id + "/" + string(verdict)
}

// ProposalMessage asks the DJs about a proposal. It mentions who made it without pinging them. webPlayer is the link to
// the web player, where they can decide too, or empty.
func ProposalMessage(p botwire.Proposal, webPlayer string) discord.MessageCreate {
	message := ui.CreateComponents(proposalComponents(p, webPlayer)...)
	message.AllowedMentions = &discord.AllowedMentions{}
	return message
}

// proposalComponents ask the DJs about a proposal, with buttons to approve or deny it.
func proposalComponents(p botwire.Proposal, webPlayer string) []discord.LayoutComponent {
	buttons := []discord.ActionRowSubComponent{
		discord.NewSuccessButton("Approve", ProposalCustomID(p.ID, VerdictApprove)),
		discord.NewDangerButton("Deny", ProposalCustomID(p.ID, VerdictDeny)),
		discord.NewSecondaryButton("Mute for "+formatWait(mutePause), ProposalCustomID(p.ID, VerdictMute)),
	}
	if webPlayer != "" {
		buttons = append(buttons, ui.WebPlayerButton(webPlayer))
	}
	return []discord.LayoutComponent{ui.Container(ui.PrimaryColor,
		discord.NewTextDisplay(fmt.Sprintf("### DJ approval needed\n%s wants to %s\n-# Only DJs can decide. Expires %s",
			discord.UserMention(p.UserID), p.Description, discord.FormattedTimestampMention(p.ExpiresAt.Unix(), discord.TimestampStyleRelative))),
		discord.NewActionRow(buttons...),
	)}
}

// proposalOutcome shows what became of a proposal. buttons replace the ones to decide on it, if there are any.
func proposalOutcome(p proposal, outcome string, buttons ...discord.ActionRowSubComponent) []discord.LayoutComponent {
	components := []discord.ContainerSubComponent{
		discord.NewTextDisplay(fmt.Sprintf("%s wanted to %s\n-# %s", discord.UserMention(p.UserID), p.Description, outcome)),
	}
	if len(buttons) > 0 {
		components = append(components, discord.NewActionRow(buttons...))
	}
	return []discord.LayoutComponent{ui.Container(ui.PrimaryColor, components...)}
}

// Unmute lets a user a DJ muted propose again. It returns false when they weren't muted (any more).
func (b *Bot) Unmute(guildID snowflake.ID, userID snowflake.ID) bool {
	if !b.proposals.unmute(guildID, userID, time.Now()) {
		return false
	}
	b.PlayerChanged(guildID)
	return true
}

// Muted lists the users DJs muted in the guild, whose mute ends first first.
func (b *Bot) Muted(guildID snowflake.ID) []botwire.Mute {
	return b.proposals.muted(guildID, time.Now())
}

// PlayerStopped drops the guild's proposals once its player is gone, since there is nothing left to change.
func (b *Bot) PlayerStopped(guildID snowflake.ID) {
	for _, p := range b.proposals.drop(guildID) {
		b.closeProposal(p, "The music stopped")
	}
}
