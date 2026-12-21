package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/cacheclient"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// Votes: while DJ mode doesn't apply, what throws away songs others queued, like skipping or clearing the queue,
// becomes a vote once enough people listen. It passes once more than half of the listeners voted for it, who
// proposed it first. DJs, admins and members who manage the server don't need a vote, and their vote passes one.
// Neither does throwing away your own songs. Admins can turn votes off. Votes live in the proposal store, next to
// the proposals of DJ mode, so the same limits keep anyone from flooding the channel with them.

const (
	// voteTTL is how long a vote waits for enough votes.
	voteTTL = 2 * time.Minute
	// minVoteListeners is how many people have to listen for a vote to be needed. With fewer, anyone decides.
	minVoteListeners = 3
)

// votableActions are the player actions that throw away songs, which take a vote.
var votableActions = []botwire.PlayerAction{
	botwire.ActionNext,
	botwire.ActionStop,
	botwire.ActionQueueJump,
	botwire.ActionQueueRemove,
	botwire.ActionQueueClear,
	botwire.ActionQueueDedupe,
	botwire.ActionHistoryClear,
}

// votesNeeded is how many votes pass a vote among this many listeners: more than half of them.
func votesNeeded(listeners int) int {
	return listeners/2 + 1
}

// humans returns the ids of the listeners that aren't bots.
func humans(listeners []cacheclient.VoiceMember) []snowflake.ID {
	var ids []snowflake.ID
	for _, listener := range listeners {
		if !listener.Member.User.Bot {
			ids = append(ids, listener.Member.User.ID)
		}
	}
	return ids
}

// countVotes counts the voters that still listen.
func countVotes(voters []snowflake.ID, listening []snowflake.ID) int {
	votes := 0
	for _, voter := range voters {
		if slices.Contains(listening, voter) {
			votes++
		}
	}
	return votes
}

// bypassesVotes reports whether the member decides alone: DJs, admins and members who manage the server do.
func bypassesVotes(settings dbsqlc.Guild, roleIDs []snowflake.ID, permissions discord.Permissions) bool {
	return permissions.Has(discord.PermissionAdministrator) || permissions.Has(discord.PermissionManageGuild) ||
		IsDJMember(settings.DjRoleID, roleIDs, permissions)
}

// BypassesVotes reports whether the member's vote passes a vote right away, see bypassesVotes.
func (b *Bot) BypassesVotes(ctx context.Context, guildID snowflake.ID, roleIDs []snowflake.ID, permissions discord.Permissions) bool {
	settings, err := b.Database.GuildSettings(ctx, int64(guildID))
	if err != nil {
		slog.ErrorContext(ctx, "failed to load guild settings", slog.String("guild_id", guildID.String()), tint.Err(err))
		return false
	}
	return bypassesVotes(settings, roleIDs, permissions)
}

// MemberLookup returns the roles and permissions of the member who wants to do something, when it matters who they are.
type MemberLookup func() ([]snowflake.ID, discord.Permissions, error)

// VoteNeeded reports whether the command has to become a vote, see StartVote. It is for those who may control the
// player: while DJ mode applies, DJs decide instead.
func (b *Bot) VoteNeeded(ctx context.Context, command botwire.PlayerCommand, member MemberLookup) (bool, error) {
	if !slices.Contains(votableActions, command.Action) {
		return false, nil
	}
	settings, err := b.Database.GuildSettings(ctx, int64(command.GuildID))
	if err != nil {
		slog.ErrorContext(ctx, "failed to load guild settings", slog.String("guild_id", command.GuildID.String()), tint.Err(err))
		return false, nil
	}
	if !settings.VotesEnabled {
		return false, nil
	}
	listeners := b.listeners(command.GuildID)
	if djModeApplies(settings, listeners) || len(humans(listeners)) < minVoteListeners {
		return false, nil
	}
	if own, err := b.onlyOwnSongs(ctx, command); err != nil || own {
		// Without the queue, the command fails by itself.
		return false, nil
	}
	roleIDs, permissions, err := member()
	if err != nil {
		return false, err
	}
	return !bypassesVotes(settings, roleIDs, permissions), nil
}

// onlyOwnSongs reports whether the command only throws away songs its user queued, or none at all.
func (b *Bot) onlyOwnSongs(ctx context.Context, command botwire.PlayerCommand) (bool, error) {
	player := b.Lavalink.ExistingPlayer(command.GuildID)
	if player == nil || player.Node == nil {
		return true, nil
	}
	own := func(tracks ...lavalink.Track) bool {
		return !slices.ContainsFunc(tracks, func(track lavalink.Track) bool { return Requester(track) != command.UserID })
	}
	var playing []lavalink.Track
	if player.Track != nil {
		playing = append(playing, *player.Track)
	}
	if command.Action == botwire.ActionNext {
		return own(playing...), nil
	}
	if command.Action == botwire.ActionHistoryClear {
		// The history is everyone's.
		return false, nil
	}

	var queued []lavalink.Track
	queue, err := lavaqueue.GetQueue(ctx, player.Node, command.GuildID)
	if err != nil && !IsNotFound(err) {
		return false, err
	}
	if queue != nil {
		queued = queue.Tracks
	}
	at := func(indices ...int) []lavalink.Track {
		var tracks []lavalink.Track
		for _, index := range indices {
			if index >= 0 && index < len(queued) {
				tracks = append(tracks, queued[index])
			}
		}
		return tracks
	}

	switch command.Action {
	case botwire.ActionStop:
		return own(append(playing, queued...)...), nil
	case botwire.ActionQueueClear:
		return own(queued...), nil
	case botwire.ActionQueueJump:
		skipped := queued[:min(max(command.Index, 0), len(queued))]
		return own(append(playing, skipped...)...), nil
	case botwire.ActionQueueRemove:
		if len(command.Indices) > 0 {
			return own(at(command.Indices...)...), nil
		}
		return own(at(command.Index)...), nil
	case botwire.ActionQueueDedupe:
		return own(at(DuplicateIndices(queued)...)...), nil
	}
	return true, nil
}

// VoteResult is what became of a vote someone voted for.
type VoteResult struct {
	// Proposal is the vote, with its votes counted.
	Proposal botwire.Proposal
	// Voted is false when the voter had voted already.
	Voted bool
	// Passed is whether the vote passed and ran.
	Passed bool
	// Message says what the command did once it passed, like "Playing Never Gonna Give You Up".
	Message string
	// Update is the vote's Discord message, with the new count, or the outcome once it passed.
	Update discord.MessageUpdate
}

// StartVote asks the listeners to vote on a command, see VoteNeeded. The question has a button to vote and shows where
// ask says, and on the website's player either way. When the same vote runs already, the user's vote counts for it
// instead, and it returns false.
func (b *Bot) StartVote(ctx context.Context, command botwire.PlayerCommand, ask Ask) (VoteResult, bool, error) {
	p, created, err := b.propose(ctx, command, ask, "", botwire.ProposalVote)
	if err != nil {
		return VoteResult{}, false, err
	}
	if !created {
		result, err := b.CastVote(ctx, command.GuildID, p.ID, command.UserID, false, true)
		return result, false, err
	}
	counted, _ := b.proposals.get(command.GuildID, p.ID, time.Now())
	return VoteResult{Proposal: b.countedVote(counted).Proposal, Voted: true}, true, nil
}

// CastVote adds the user's vote to a vote, and runs it once it has enough. A privileged voter, see BypassesVotes,
// passes it right away. The Discord message asking for votes is edited unless editMessage is false, for a click on its
// button that updates it itself. A command that fails after the vote passed returns its error with the result.
func (b *Bot) CastVote(ctx context.Context, guildID snowflake.ID, id string, userID snowflake.ID, privileged bool, editMessage bool) (VoteResult, error) {
	p, added, ok := b.proposals.vote(guildID, id, userID, time.Now())
	if !ok {
		return VoteResult{}, playerError(botwire.ErrorNotFound, "That vote is over already")
	}
	if !added && !privileged {
		return VoteResult{Proposal: b.countedVote(p).Proposal}, nil
	}
	var by snowflake.ID
	if privileged {
		by = userID
	}
	result, err := b.settleVote(ctx, p, by, editMessage)
	result.Voted = true
	b.PlayerChanged(guildID)
	return result, err
}

// tallyVotes runs the guild's votes that have enough votes now, since some listeners left.
func (b *Bot) tallyVotes(guildID snowflake.ID) {
	for _, vote := range b.proposals.list(guildID, botwire.ProposalVote, time.Now()) {
		p, ok := b.proposals.get(guildID, vote.ID, time.Now())
		if !ok || !b.countedVote(p).passes {
			continue
		}
		if _, err := b.settleVote(b.ctx, p, 0, true); err != nil {
			slog.Debug("failed to run vote", slog.String("guild_id", guildID.String()), tint.Err(err))
		}
		b.PlayerChanged(guildID)
	}
}

// countedVote is a vote with its votes counted among the listeners.
type countedVote struct {
	botwire.Proposal
	passes bool
	// fewer is set when fewer people listen than a vote needs.
	fewer bool
}

func (b *Bot) countedVote(p proposal) countedVote {
	listening := humans(b.listeners(p.GuildID))
	vote := p.Proposal
	vote.Voters = slices.Clone(p.Voters)
	vote.Votes = countVotes(p.Voters, listening)
	vote.Needed = votesNeeded(len(listening))
	fewer := len(listening) < minVoteListeners
	return countedVote{Proposal: vote, passes: fewer || vote.Votes >= vote.Needed, fewer: fewer}
}

// settleVote runs the vote when it has enough votes, or by voted for it with the right to decide alone. Otherwise it
// shows the new count.
func (b *Bot) settleVote(ctx context.Context, p proposal, by snowflake.ID, editMessage bool) (VoteResult, error) {
	counted := b.countedVote(p)
	if by == 0 && !counted.passes {
		result := VoteResult{Proposal: counted.Proposal, Update: voteUpdate(counted.Proposal, b.WebPlayerURL(p.GuildID))}
		if editMessage {
			b.editProposal(p, result.Update)
		}
		return result, nil
	}
	taken, ok := b.proposals.take(p.GuildID, p.ID, time.Now())
	if !ok {
		return VoteResult{Proposal: counted.Proposal}, playerError(botwire.ErrorNotFound, "That vote is over already")
	}

	result := VoteResult{Proposal: counted.Proposal, Passed: true}
	outcome := fmt.Sprintf("Passed with %d of %d votes", counted.Votes, counted.Needed)
	switch {
	case by != 0:
		outcome = "Passed by " + discord.UserMention(by)
	case counted.fewer:
		outcome = "Passed, since fewer people listen now"
	}
	command, err := b.retarget(ctx, taken)
	if err == nil {
		result.Message, err = b.RunPlayerCommand(ctx, command)
	}
	if err != nil {
		var wireErr *botwire.Error
		if !errors.As(err, &wireErr) {
			slog.ErrorContext(ctx, "failed to run vote", slog.String("action", string(taken.Action)), slog.String("guild_id", p.GuildID.String()), tint.Err(err))
			err = playerError(botwire.ErrorFailed, "Something went wrong, please try again")
		}
		outcome += ", but it didn't work: " + err.Error()
	} else if result.Message != "" {
		outcome += " · " + result.Message
	}
	result.Update = ui.UpdateComponents(proposalOutcome(taken, outcome)...)
	result.Update.AllowedMentions = &discord.AllowedMentions{}
	if editMessage {
		b.closeProposal(taken, outcome)
	}
	return result, err
}

// editProposal shows update on the proposal's Discord message, if it has one.
func (b *Bot) editProposal(p proposal, update discord.MessageUpdate) {
	if p.Token == "" && p.MessageID == 0 {
		return
	}
	var err error
	if p.Token != "" {
		_, err = b.Discord.Rest.UpdateInteractionResponse(b.Discord.ApplicationID, p.Token, update)
	} else {
		_, err = b.Discord.Rest.UpdateMessage(p.ChannelID, p.MessageID, update)
	}
	if err != nil {
		slog.Error("failed to update vote message", slog.String("guild_id", p.GuildID.String()), tint.Err(err))
	}
}

// voteSnapshot lists the guild's votes for the website, with their votes counted.
func (b *Bot) voteSnapshot(guildID snowflake.ID) []botwire.Proposal {
	votes := []botwire.Proposal{}
	for _, vote := range b.proposals.list(guildID, botwire.ProposalVote, time.Now()) {
		if p, ok := b.proposals.get(guildID, vote.ID, time.Now()); ok {
			votes = append(votes, b.countedVote(p).Proposal)
		}
	}
	return votes
}

// VotesChanged drops the running votes once votes are off, since everyone may do what they voted on now.
func (b *Bot) VotesChanged(guildID snowflake.ID, enabled bool) {
	if !enabled {
		for _, p := range b.proposals.dropKind(guildID, botwire.ProposalVote) {
			b.closeProposal(p, "Votes were turned off, so everyone can do this again")
		}
	}
	b.PlayerChanged(guildID)
}

// VoteCustomID is the custom id of a vote's button.
func VoteCustomID(id string) string {
	return "/vote/" + id
}

// voteMessage asks the listeners to vote on a vote that was just made.
func (b *Bot) voteMessage(p proposal) discord.MessageCreate {
	return VoteMessage(b.countedVote(p).Proposal, b.WebPlayerURL(p.GuildID))
}

// VoteMessage asks the listeners to vote, with the votes counted. It mentions who proposed it without pinging them.
// webPlayer is the link to the web player, where they can vote too, or empty.
func VoteMessage(vote botwire.Proposal, webPlayer string) discord.MessageCreate {
	message := ui.CreateComponents(voteComponents(vote, webPlayer)...)
	message.AllowedMentions = &discord.AllowedMentions{}
	return message
}

func voteUpdate(vote botwire.Proposal, webPlayer string) discord.MessageUpdate {
	update := ui.UpdateComponents(voteComponents(vote, webPlayer)...)
	update.AllowedMentions = &discord.AllowedMentions{}
	return update
}

// voteComponents ask the listeners to vote, with a button for it.
func voteComponents(vote botwire.Proposal, webPlayer string) []discord.LayoutComponent {
	buttons := []discord.ActionRowSubComponent{
		discord.NewSuccessButton(fmt.Sprintf("Vote yes · %d/%d", vote.Votes, vote.Needed), VoteCustomID(vote.ID)),
	}
	if webPlayer != "" {
		buttons = append(buttons, ui.WebPlayerButton(webPlayer))
	}
	return []discord.LayoutComponent{ui.Container(ui.PrimaryColor,
		discord.NewTextDisplay(fmt.Sprintf("### Vote to %s\n%s wants to %s. It needs %d of the people listening.\n-# Everyone in the voice channel can vote. Ends %s",
			vote.Description, discord.UserMention(vote.UserID), vote.Description, vote.Needed,
			discord.FormattedTimestampMention(vote.ExpiresAt.Unix(), discord.TimestampStyleRelative))),
		discord.NewActionRow(buttons...),
	)}
}

// VotedMessage says what the user's vote for a running vote did, for them alone.
func VotedMessage(result VoteResult) discord.MessageCreate {
	vote := result.Proposal
	text := fmt.Sprintf("Voted to %s · %d of %d votes", vote.Description, vote.Votes, vote.Needed)
	switch {
	case result.Passed && result.Message != "":
		text = "Your vote passed it · " + result.Message
	case result.Passed:
		text = "Your vote passed it"
	case !result.Voted:
		text = fmt.Sprintf("You voted to %s already · %d of %d votes", vote.Description, vote.Votes, vote.Needed)
	}
	message := ui.Create(ui.Icon(ui.IconBell) + " " + text)
	message.Flags = message.Flags.Add(discord.MessageFlagEphemeral)
	return message
}
