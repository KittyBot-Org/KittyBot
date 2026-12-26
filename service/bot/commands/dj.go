package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// gate is what DJ mode does to an interaction.
type gate int

const (
	// gateNone lets everyone use it, like showing the queue. Adding songs asks a DJ by itself, once it
	// knows the songs, see proposeTracks.
	gateNone gate = iota
	// gatePropose makes it a proposal for non-DJs while DJ mode applies.
	gatePropose
)

// proposableCommands are the slash commands, by path, that become a proposal for non-DJs while DJ mode applies.
var proposableCommands = []string{
	"/play",
	"/playlists/play",
	"/player/pause",
	"/player/resume",
	"/player/stop",
	"/player/skip",
	"/player/previous",
	"/player/volume",
	"/player/seek",
	"/player/forward",
	"/player/rewind",
	"/player/timeout",
	"/player/autoplay",
}

// controlOf tells what DJ mode does to an interaction of the /player, /filter and /queue routes, and for proposals
// the player command it stands for.
func (c *commands) controlOf(e *handler.InteractionEvent) (botwire.PlayerCommand, gate, error) {
	guildID := *e.GuildID()
	command := botwire.PlayerCommand{GuildID: guildID, UserID: e.User().ID}
	player := c.Lavalink.ExistingPlayer(guildID)

	// queueIndex finds the song picked in a queue menu.
	queueIndex := func(ref string) (int, error) {
		queue, err := lavaqueue.GetQueue(e.Ctx, player.Node, guildID)
		if err != nil {
			return 0, err
		}
		index := findTrackRef(queue.Tracks, ref)
		if index < 0 {
			return 0, &botwire.Error{Code: botwire.ErrorNotFound, Message: "That song isn't in the queue any more"}
		}
		return index, nil
	}

	switch i := e.Interaction.(type) {
	case discord.ApplicationCommandInteraction:
		data, ok := i.Data.(discord.SlashCommandInteractionData)
		if !ok {
			return command, gateNone, nil
		}
		path := data.CommandPath()
		switch path {
		case "/player/pause":
			command.Action = botwire.ActionPause
		case "/player/resume":
			command.Action = botwire.ActionResume
		case "/player/stop":
			command.Action = botwire.ActionStop
		case "/player/skip":
			command.Action = botwire.ActionNext
		case "/player/previous":
			command.Action = botwire.ActionPrevious
		case "/player/volume":
			command.Action = botwire.ActionVolume
			command.Volume = data.Int("volume")
		case "/player/seek":
			command.Action = botwire.ActionSeek
			command.Position = seekPosition(data).Milliseconds()
		case "/player/forward", "/player/rewind":
			seconds := lavalink.Duration(data.Int("seconds")) * lavalink.Second
			if path == "/player/rewind" {
				seconds = -seconds
			}
			command.Action = botwire.ActionSeek
			command.Position = max(c.SongPosition(player)+seconds, 0).Milliseconds()
		case "/player/timeout":
			command.Action = botwire.ActionTimeout
			command.Enabled = data.Bool("enabled")
		case "/player/autoplay":
			command.Action = botwire.ActionAutoplay
			command.Enabled = data.Bool("enabled")
		default:
			return command, gateNone, nil
		}
		return command, gatePropose, nil

	case discord.ComponentInteraction:
		customID := i.Data.CustomID()
		switch {
		case customID == "/player/previous":
			command.Action = botwire.ActionPrevious
		case customID == "/player/pause_play":
			command.Action = botwire.ActionPause
			if player.Paused {
				command.Action = botwire.ActionResume
			}
		case customID == "/player/next":
			command.Action = botwire.ActionNext
		case customID == "/player/stop":
			command.Action = botwire.ActionStop
		case customID == "/player/shuffle":
			command.Action = botwire.ActionQueueShuffle
		case customID == "/player/chapter":
			data, _ := i.Data.(discord.StringSelectMenuInteractionData)
			start, err := chapterStart(data)
			if err != nil {
				return command, gateNone, nil
			}
			command.Action = botwire.ActionSeek
			command.Position = start.Milliseconds()
		case strings.HasPrefix(customID, "/queue/autoplay/"):
			command.Action = botwire.ActionAutoplay
			command.Enabled = !c.Autoplay(e.Ctx, guildID)
		case customID == "/player/repeat":
			queue, err := lavaqueue.GetQueue(e.Ctx, player.Node, guildID)
			if err != nil {
				return command, gatePropose, err
			}
			command.Action = botwire.ActionQueueType
			command.QueueType = string(nextRepeat(queue.Mode))
		case strings.HasPrefix(customID, "/queue/jump/"), strings.HasPrefix(customID, "/queue/remove/"):
			command.Action = botwire.ActionQueueJump
			if strings.HasPrefix(customID, "/queue/remove/") {
				command.Action = botwire.ActionQueueRemove
			}
			var ref string
			if data, ok := i.Data.(discord.StringSelectMenuInteractionData); ok && len(data.Values) > 0 {
				ref = data.Values[0]
			}
			index, err := queueIndex(ref)
			if err != nil {
				return command, gatePropose, err
			}
			command.Index = index
		case strings.HasPrefix(customID, "/queue/shuffle/"):
			command.Action = botwire.ActionQueueShuffle
		case strings.HasPrefix(customID, "/queue/dedupe/"):
			command.Action = botwire.ActionQueueDedupe
		case strings.HasPrefix(customID, "/queue/repeat/"):
			queue, err := lavaqueue.GetQueue(e.Ctx, player.Node, guildID)
			if err != nil {
				return command, gatePropose, err
			}
			command.Action = botwire.ActionQueueType
			command.QueueType = string(nextRepeat(queue.Mode))
		case customID == "/queue/clear-yes":
			command.Action = botwire.ActionQueueClear
		case strings.HasPrefix(customID, "/filter/"):
			edited, err := c.editFilters(e.Ctx, player.Filters, i.Data)
			if err != nil {
				return command, gatePropose, err
			}
			command.Action = botwire.ActionFilters
			command.Filters = &edited
		case strings.HasPrefix(customID, "/queue/history-clear/"):
			command.Action = botwire.ActionHistoryClear
		default:
			return command, gateNone, nil
		}
		return command, gatePropose, nil

	case discord.ModalSubmitInteraction:
		customID := i.Data.CustomID
		if !strings.HasPrefix(customID, "/queue/move-to/") {
			return command, gateNone, nil
		}
		ref, _, _ := strings.Cut(strings.TrimPrefix(customID, "/queue/move-to/"), "/")
		moved, err := c.moveCommand(e.Ctx, guildID, e.User().ID, i.Data, ref)
		if err != nil {
			// The modal's handler tells what is wrong.
			return command, gateNone, nil
		}
		return moved, gatePropose, nil
	}
	return command, gateNone, nil
}

// OnDJMode lets DJs, and everyone while DJ mode doesn't apply, control the music right away. While it applies,
// what non-DJs do becomes a proposal, which the reply asks a DJ to approve or deny. While it doesn't, what throws away
// songs others queued becomes a vote of the listeners, see bot.VoteNeeded.
// Either way only people in the bot's voice channel may change the music, DJs included.
func (c *commands) OnDJMode(next handler.Handler) handler.Handler {
	return func(e *handler.InteractionEvent) error {
		if e.Type() != discord.InteractionTypeApplicationCommand && e.Type() != discord.InteractionTypeComponent && e.Type() != discord.InteractionTypeModalSubmit {
			return next(e)
		}
		command, gate, err := c.controlOf(e)
		if gate == gateNone {
			return next(e)
		}
		if voiceErr := c.CheckVoice(*e.GuildID(), e.User().ID); voiceErr != nil {
			return e.Respond(discord.InteractionResponseTypeCreateMessage, ui.CreateError(voiceErr.Error()))
		}
		roleIDs, permissions := memberOf(e.Member())
		if c.MayControl(e.Ctx, *e.GuildID(), roleIDs, permissions) {
			if err != nil {
				return next(e)
			}
			needed, voteErr := c.VoteNeeded(e.Ctx, command, func() ([]snowflake.ID, discord.Permissions, error) {
				return roleIDs, permissions, nil
			})
			if voteErr != nil || !needed {
				return next(e)
			}
			result, created, err := c.StartVote(e.Ctx, command, bot.Ask{Token: e.Token()})
			return e.Respond(discord.InteractionResponseTypeCreateMessage, voteReply(result, created, err, c.WebPlayerURL(*e.GuildID())))
		}
		if err != nil {
			return e.Respond(discord.InteractionResponseTypeCreateMessage, proposalError(err))
		}

		proposal, created, err := c.Propose(e.Ctx, command, bot.Ask{Token: e.Token()})
		return e.Respond(discord.InteractionResponseTypeCreateMessage, proposalReply(proposal, created, err, c.WebPlayerURL(*e.GuildID())))
	}
}

// proposalReply is the reply to an interaction that proposed something: the question to the DJs itself, or, for the
// user alone, that they were asked already.
func proposalReply(proposal botwire.Proposal, created bool, err error, webPlayer string) discord.MessageCreate {
	if err != nil {
		return proposalError(err)
	}
	if created {
		return bot.ProposalMessage(proposal, webPlayer)
	}
	message := ui.Create(ui.Icon(ui.IconBell) + " Someone asked a DJ to " + proposal.Description + " already.")
	message.Flags = message.Flags.Add(discord.MessageFlagEphemeral)
	return message
}

// voteReply is the reply to an interaction that started a vote: the vote itself, or, for the user alone, what their
// vote did for the same vote running already.
func voteReply(result bot.VoteResult, created bool, err error, webPlayer string) discord.MessageCreate {
	if err != nil && result.Proposal.ID == "" {
		return proposalError(err)
	}
	if created {
		return bot.VoteMessage(result.Proposal, webPlayer)
	}
	return bot.VotedMessage(result)
}

// OnVote votes for a vote from the button of its message. Only listeners may, and the vote of a DJ or admin passes it.
func (c *commands) OnVote(e *handler.ComponentEvent) error {
	guildID := *e.GuildID()
	if err := c.CheckVoice(guildID, e.User().ID); err != nil {
		return e.CreateMessage(onlyYou(ui.CreateError(err.Error())))
	}
	roleIDs, permissions := memberOf(e.Member())
	result, err := c.CastVote(e.Ctx, guildID, e.Vars["id"], e.User().ID, c.BypassesVotes(e.Ctx, guildID, roleIDs, permissions), false)
	if result.Proposal.ID == "" {
		return e.CreateMessage(onlyYou(proposalError(err)))
	}
	if !result.Voted {
		return e.CreateMessage(bot.VotedMessage(result))
	}
	// A failed command shows on the message, so it isn't an error here.
	return e.UpdateMessage(result.Update)
}

// mayControl reports whether the member may change the music right away, see bot.Bot.MayControl.
func (c *commands) mayControl(ctx context.Context, guildID snowflake.ID, member *discord.ResolvedMember) bool {
	roleIDs, permissions := memberOf(member)
	return c.MayControl(ctx, guildID, roleIDs, permissions)
}

// proposeTracks asks a DJ whether the interaction's user may add tracks, for when mayControl says they can't
// themselves. It returns the reply to the interaction. source describes where the tracks came from.
func (c *commands) proposeTracks(ctx context.Context, interaction discord.Interaction, tracks []lavalink.Track, source string) discord.MessageCreate {
	proposal, created, err := c.ProposeTracks(ctx, *interaction.GuildID(), interaction.User().ID, bot.Ask{Token: interaction.Token()}, tracks, source)
	return proposalReply(proposal, created, err, c.WebPlayerURL(*interaction.GuildID()))
}

// replyDeferred shows a reply in place of a deferred one. The deferred one can't turn ephemeral, so an ephemeral reply
// replaces it.
func replyDeferred(e *handler.CommandEvent, message discord.MessageCreate) error {
	if message.Flags.Has(discord.MessageFlagEphemeral) {
		_ = e.DeleteInteractionResponse()
		_, err := e.CreateFollowupMessage(message)
		return err
	}
	update := ui.UpdateComponents(message.Components...)
	update.AllowedMentions = message.AllowedMentions
	_, err := e.UpdateInteractionResponse(update)
	return err
}

// proposalError is the reply for a proposal that couldn't be made.
func proposalError(err error) discord.MessageCreate {
	var wireErr *botwire.Error
	if errors.As(err, &wireErr) {
		return ui.CreateError(wireErr.Message)
	}
	return ui.CreateErr("Failed to ask a DJ", err)
}

// OnProposalDecision approves or denies a proposal from the buttons of its message. Only DJs in the bot's voice
// channel may.
func (c *commands) OnProposalDecision(e *handler.ComponentEvent) error {
	roleIDs, permissions := memberOf(e.Member())
	isDJ, err := c.MemberIsDJ(e.Ctx, *e.GuildID(), roleIDs, permissions)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to load settings", err))
	}
	if !isDJ {
		return e.CreateMessage(ui.CreateError("Only DJs can approve or deny this"))
	}
	if err = c.CheckVoice(*e.GuildID(), e.User().ID); err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	decision, err := c.DecideProposal(e.Ctx, *e.GuildID(), e.Vars["id"], e.User().ID, bot.Verdict(e.Vars["decision"]), false)
	if decision.Proposal.ID == "" {
		// Nothing was decided, like for a proposal that expired.
		return e.CreateMessage(proposalError(err))
	}
	// A failed command shows on the message, so it isn't an error here.
	return e.UpdateMessage(decision.Update)
}

// OnUnmute lets someone a DJ muted propose again, from the button on the message that muted them. Only DJs may.
func (c *commands) OnUnmute(e *handler.ComponentEvent) error {
	userID, err := snowflake.Parse(e.Vars["user"])
	if err != nil {
		return err
	}
	if refusal := c.refuseNonDJ(e.Ctx, *e.GuildID(), e.Member(), "Only DJs can unmute people"); refusal != nil {
		return e.CreateMessage(*refusal)
	}
	note := "The mute is over already"
	if c.Unmute(*e.GuildID(), userID) {
		note = "Unmuted by " + discord.UserMention(e.User().ID)
	}
	update := ui.UpdateComponents(withNote(e.Message.Components, note)...)
	update.AllowedMentions = &discord.AllowedMentions{}
	return e.UpdateMessage(update)
}

// refuseNonDJ is the reply for members who aren't DJs, nil for DJs.
func (c *commands) refuseNonDJ(ctx context.Context, guildID snowflake.ID, member *discord.ResolvedMember, message string) *discord.MessageCreate {
	roleIDs, permissions := memberOf(member)
	isDJ, err := c.MemberIsDJ(ctx, guildID, roleIDs, permissions)
	if err != nil {
		reply := ui.CreateErr("Failed to load settings", err)
		return &reply
	}
	if !isDJ {
		reply := ui.CreateError(message)
		return &reply
	}
	return nil
}

// mutedList is a page of who DJs muted, with a menu to unmute them.
func (c *commands) mutedList(ctx context.Context, guildID snowflake.ID, page int, notice string) ui.List {
	mutes := c.Muted(guildID)
	page, pages, start, end := ui.Paginate(len(mutes), page)
	list := ui.List{
		Title:  "Muted people",
		Notice: notice,
		Empty:  "Nobody is muted.",
		Page:   page,
		Pages:  pages,
		PageID: func(page int) string { return fmt.Sprintf("/player/muted/%d", page) },
	}
	var options []discord.StringSelectMenuOption
	for _, mute := range mutes[start:end] {
		list.Lines = append(list.Lines, fmt.Sprintf("%s · ends %s", discord.UserMention(mute.UserID),
			discord.FormattedTimestampMention(mute.Until.Unix(), discord.TimestampStyleRelative)))
		// Menus can't show mentions, so they need the name.
		name := mute.UserID.String()
		if user, err := c.Discord.Rest.GetUser(mute.UserID, rest.WithCtx(ctx)); err == nil {
			name = user.EffectiveName()
		}
		options = append(options, ui.Option(name, mute.UserID.String(), ""))
	}
	list.Selects = []ui.ListSelect{{CustomID: fmt.Sprintf("/player/unmute/%d", page), Placeholder: "Unmute someone", Options: options}}
	return list
}

// OnPlayerMuted shows who DJs muted. Only DJs may see it.
func (c *commands) OnPlayerMuted(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if refusal := c.refuseNonDJ(e.Ctx, *e.GuildID(), e.Member(), "Only DJs can see who is muted"); refusal != nil {
		return e.CreateMessage(*refusal)
	}
	return e.CreateMessage(ui.CreateList(c.mutedList(e.Ctx, *e.GuildID(), 0, "")))
}

func (c *commands) OnMutedPage(e *handler.ComponentEvent) error {
	if refusal := c.refuseNonDJ(e.Ctx, *e.GuildID(), e.Member(), "Only DJs can see who is muted"); refusal != nil {
		return e.CreateMessage(*refusal)
	}
	return e.UpdateMessage(ui.UpdateList(c.mutedList(e.Ctx, *e.GuildID(), pageVar(e.Vars), "")))
}

// OnUnmuteSelect unmutes who is picked in the menu of the muted list.
func (c *commands) OnUnmuteSelect(e *handler.ComponentEvent) error {
	if refusal := c.refuseNonDJ(e.Ctx, *e.GuildID(), e.Member(), "Only DJs can unmute people"); refusal != nil {
		return e.CreateMessage(*refusal)
	}
	userID, err := snowflake.Parse(selected(e))
	if err != nil {
		return err
	}
	notice := "They weren't muted anymore"
	if c.Unmute(*e.GuildID(), userID) {
		notice = "Unmuted " + discord.UserMention(userID)
	}
	return e.UpdateMessage(ui.UpdateList(c.mutedList(e.Ctx, *e.GuildID(), pageVar(e.Vars), notice)))
}

// withNote returns a message's containers without their buttons and with a small note below.
func withNote(components []discord.LayoutComponent, note string) []discord.LayoutComponent {
	var noted []discord.LayoutComponent
	for _, component := range components {
		container, ok := component.(discord.ContainerComponent)
		if !ok {
			continue
		}
		var subs []discord.ContainerSubComponent
		for _, sub := range container.Components {
			if _, ok := sub.(discord.ActionRowComponent); !ok {
				subs = append(subs, sub)
			}
		}
		container.Components = append(subs, discord.NewTextDisplay("-# "+note))
		noted = append(noted, container)
	}
	return noted
}

// OnPlayerDJMode turns DJ mode on or off. Only DJs may.
func (c *commands) OnPlayerDJMode(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	settings, err := c.Database.GuildSettings(e.Ctx, int64(*e.GuildID()))
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to load settings", err))
	}
	if settings.DjRoleID <= 0 {
		return e.CreateMessage(ui.CreateError("This server has no DJ role. Set one with " + ui.Command("settings") + " first"))
	}
	roleIDs, permissions := memberOf(e.Member())
	isDJ, err := c.MemberIsDJ(e.Ctx, *e.GuildID(), roleIDs, permissions)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to load settings", err))
	}
	if !isDJ {
		return e.CreateMessage(ui.CreateError("Only DJs can turn DJ mode on or off"))
	}
	enabled := data.Bool("enabled")
	if err = c.SetDJMode(e.Ctx, *e.GuildID(), enabled); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to update settings", err))
	}
	if enabled {
		return e.CreateMessage(ui.Create("Turned DJ mode on. While a DJ is in the voice channel, others propose what they want to do to the music, and a DJ approves it."))
	}
	return e.CreateMessage(ui.Create("Turned DJ mode off. Everyone can control the music."))
}

// memberOf returns the roles and permissions of the member behind an interaction.
func memberOf(member *discord.ResolvedMember) ([]snowflake.ID, discord.Permissions) {
	if member != nil {
		return member.RoleIDs, member.Permissions
	}
	return nil, 0
}
