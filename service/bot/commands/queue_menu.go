package commands

import (
	"context"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// The queue and history menus. Like every list menu, their custom ids hold the page they were drawn on, so a click
// loads the queue again and redraws that page; the bot keeps nothing between clicks.

func (c *commands) OnQueueShow(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	list, err := c.queueList(e.Ctx, *e.GuildID(), 0, "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	return e.CreateMessage(ui.CreateList(list))
}

// queueList draws a page of the queue, with notice under the title, like what the last click did.
func (c *commands) queueList(ctx context.Context, guildID snowflake.ID, page int, notice string) (ui.List, error) {
	queue, err := lavaqueue.GetQueue(ctx, c.Lavalink.ExistingPlayer(guildID).Node, guildID)
	if err != nil {
		return ui.List{}, err
	}
	page, pages, start, end := ui.Paginate(len(queue.Tracks), page)
	list := ui.List{
		Title:  fmt.Sprintf("Queue · %d %s", len(queue.Tracks), songs(len(queue.Tracks))),
		Notice: notice,
		Empty:  "The queue is empty. Add songs with " + ui.Command("play") + ".",
		Page:   page,
		Pages:  pages,
		PageID: func(page int) string { return fmt.Sprintf("/queue/page/%d", page) },
	}
	var options []discord.StringSelectMenuOption
	for i := start; i < end; i++ {
		track := queue.Tracks[i]
		list.Lines = append(list.Lines, fmt.Sprintf("`%d.` %s", i+1, ui.FormatTrack(track, 0)))
		options = append(options, ui.Option(fmt.Sprintf("%d. %s", i+1, track.Info.Title), trackRef(i, track), track.Info.Author))
	}
	list.Selects = []ui.ListSelect{
		{CustomID: fmt.Sprintf("/queue/jump/%d", page), Placeholder: "Skip to a song", Options: options},
		{CustomID: fmt.Sprintf("/queue/move/%d", page), Placeholder: "Move or swap a song", Options: options},
		{CustomID: fmt.Sprintf("/queue/remove/%d", page), Placeholder: "Remove a song", Options: options},
	}
	list.Buttons = []discord.ActionRowSubComponent{
		discord.NewSecondaryButton("Shuffle", fmt.Sprintf("/queue/shuffle/%d", page)).
			WithEmoji(ui.Emoji(ui.IconShuffle)).
			WithDisabled(len(queue.Tracks) < 2),
		discord.NewSecondaryButton("Repeat: "+repeatLabel(queue.Mode), fmt.Sprintf("/queue/repeat/%d", page)).
			WithEmoji(ui.Emoji(ui.IconRepeat)),
		discord.NewSecondaryButton("Autoplay: "+onOff(c.Autoplay(ctx, guildID)), fmt.Sprintf("/queue/autoplay/%d", page)).
			WithEmoji(ui.Emoji(ui.IconNext)),
	}
	list.More = []discord.MenuActionItemComponent{
		discord.NewDefaultMenuActionItem("Remove duplicates", fmt.Sprintf("/queue/dedupe/%d", page)).
			WithDescription("Removes the songs that are in the queue twice, keeping the first").
			WithEmoji(ui.Emoji(ui.IconClear)).
			WithDisabled(len(bot.DuplicateIndices(queue.Tracks)) == 0),
		discord.NewDangerMenuActionItem("Clear", fmt.Sprintf("/queue/clear-ask/%d", page)).
			WithDescription("Removes every song from the queue").
			WithEmoji(ui.Emoji(ui.IconClear)).
			WithDisabled(len(queue.Tracks) == 0),
	}
	return c.withWebPlayer(&guildID, list), nil
}

// updateQueueList redraws the queue menu the click came from.
func (c *commands) updateQueueList(e *handler.ComponentEvent, notice string) error {
	list, err := c.queueList(e.Ctx, *e.GuildID(), pageVar(e.Vars), notice)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

func (c *commands) OnQueuePage(e *handler.ComponentEvent) error {
	return c.updateQueueList(e, "")
}

func (c *commands) OnQueueRemoveSelect(e *handler.ComponentEvent) error {
	guildID := *e.GuildID()
	node := c.Lavalink.ExistingPlayer(guildID).Node
	queue, err := lavaqueue.GetQueue(e.Ctx, node, guildID)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	index := findTrackRef(queue.Tracks, selected(e))
	if index < 0 {
		return c.updateQueueList(e, "That song isn't in the queue any more")
	}
	if err = bot.RemoveQueueTrack(e.Ctx, node, guildID, index); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to remove song", err))
	}
	return c.updateQueueList(e, "Removed "+queue.Tracks[index].Info.Title)
}

// OnQueueJump plays a song from the queue right away, skipping the songs before it. While DJ mode applies,
// non-DJs propose it instead, like /player skip.
func (c *commands) OnQueueJump(e *handler.ComponentEvent) error {
	guildID := *e.GuildID()
	node := c.Lavalink.ExistingPlayer(guildID).Node
	queue, err := lavaqueue.GetQueue(e.Ctx, node, guildID)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	index := findTrackRef(queue.Tracks, selected(e))
	if index < 0 {
		return c.updateQueueList(e, "That song isn't in the queue any more")
	}
	track, err := lavaqueue.QueueNextTrack(e.Ctx, node, guildID, index+1)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to play that song", err))
	}
	return c.updateQueueList(e, "Now playing "+track.Info.Title)
}

func (c *commands) OnQueueShuffleButton(e *handler.ComponentEvent) error {
	if err := lavaqueue.ShuffleQueue(e.Ctx, c.Lavalink.ExistingPlayer(*e.GuildID()).Node, *e.GuildID()); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to shuffle queue", err))
	}
	return c.updateQueueList(e, "Shuffled the queue")
}

// OnQueueRepeatButton steps through the repeat modes: off, the song, the queue.
func (c *commands) OnQueueRepeatButton(e *handler.ComponentEvent) error {
	guildID := *e.GuildID()
	node := c.Lavalink.ExistingPlayer(guildID).Node
	queue, err := lavaqueue.GetQueue(e.Ctx, node, guildID)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	next := nextRepeat(queue.Mode)
	if _, err = lavaqueue.UpdateQueue(e.Ctx, node, guildID, lavaqueue.QueueUpdate{Mode: &next}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to update player", err))
	}
	return c.updateQueueList(e, "Repeat: "+repeatLabel(next))
}

// OnQueueAutoplayButton turns on or off that similar songs are queued once the queue runs out.
func (c *commands) OnQueueAutoplayButton(e *handler.ComponentEvent) error {
	enabled := !c.Autoplay(e.Ctx, *e.GuildID())
	if err := c.SetAutoplay(e.Ctx, *e.GuildID(), enabled); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to change autoplay", err))
	}
	return c.updateQueueList(e, "Autoplay: "+onOff(enabled))
}

// OnQueueClearAsk asks before clearing, since a long queue is a lot to lose to a misclick.
func (c *commands) OnQueueClearAsk(e *handler.ComponentEvent) error {
	list, err := c.queueList(e.Ctx, *e.GuildID(), pageVar(e.Vars), "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	list.Notice = "Clear the whole queue?"
	list.Selects = nil
	list.More = nil
	list.Buttons = []discord.ActionRowSubComponent{
		discord.NewDangerButton("Yes, clear it", "/queue/clear-yes"),
		discord.NewSecondaryButton("Cancel", fmt.Sprintf("/queue/page/%d", list.Page)),
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

func (c *commands) OnQueueClearYes(e *handler.ComponentEvent) error {
	if err := lavaqueue.ClearQueue(e.Ctx, c.Lavalink.ExistingPlayer(*e.GuildID()).Node, *e.GuildID()); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to clear queue", err))
	}
	return c.updateQueueList(e, "Cleared the queue")
}

func (c *commands) OnHistoryShow(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	list, err := c.historyList(e.Ctx, *e.GuildID(), 0, "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get history", err))
	}
	return e.CreateMessage(ui.CreateList(list))
}

// historyList draws a page of the songs played before, newest first, as lavaqueue keeps them.
func (c *commands) historyList(ctx context.Context, guildID snowflake.ID, page int, notice string) (ui.List, error) {
	tracks, err := lavaqueue.GetHistory(ctx, c.Lavalink.ExistingPlayer(guildID).Node, guildID)
	if err != nil {
		return ui.List{}, err
	}
	page, pages, start, end := ui.Paginate(len(tracks), page)
	list := ui.List{
		Title:  fmt.Sprintf("History · %d %s", len(tracks), songs(len(tracks))),
		Notice: notice,
		Empty:  "Nothing played yet.",
		Page:   page,
		Pages:  pages,
		PageID: func(page int) string { return fmt.Sprintf("/queue/history/%d", page) },
	}
	var options []discord.StringSelectMenuOption
	for i := start; i < end; i++ {
		track := tracks[i]
		list.Lines = append(list.Lines, fmt.Sprintf("`%d.` %s", i+1, ui.FormatTrack(track, 0)))
		options = append(options, ui.Option(fmt.Sprintf("%d. %s", i+1, track.Info.Title), trackRef(i, track), track.Info.Author))
	}
	list.Selects = []ui.ListSelect{{CustomID: fmt.Sprintf("/queue/replay/%d", page), Placeholder: "Play a song again", Options: options}}
	if len(tracks) > 0 {
		list.Buttons = []discord.ActionRowSubComponent{
			discord.NewSecondaryButton("Clear history", fmt.Sprintf("/queue/history-clear/%d", page)).WithEmoji(ui.Emoji(ui.IconClear)),
		}
	}
	return c.withWebPlayer(&guildID, list), nil
}

func (c *commands) updateHistoryList(e *handler.ComponentEvent, notice string) error {
	list, err := c.historyList(e.Ctx, *e.GuildID(), pageVar(e.Vars), notice)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get history", err))
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

func (c *commands) OnHistoryPage(e *handler.ComponentEvent) error {
	return c.updateHistoryList(e, "")
}

// OnHistoryReplay queues a song from the history again.
func (c *commands) OnHistoryReplay(e *handler.ComponentEvent) error {
	guildID := *e.GuildID()
	// OnDJMode leaves adding songs to the commands that do it, so check here.
	if err := c.CheckVoice(guildID, e.User().ID); err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	tracks, err := lavaqueue.GetHistory(e.Ctx, c.Lavalink.ExistingPlayer(guildID).Node, guildID)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get history", err))
	}
	index := findTrackRef(tracks, selected(e))
	if index < 0 {
		return c.updateHistoryList(e, "That song isn't in the history any more")
	}
	if !c.mayControl(e.Ctx, guildID, e.Member()) {
		return e.CreateMessage(c.proposeTracks(e.Ctx, e.ComponentInteraction, []lavalink.Track{tracks[index]}, ""))
	}
	if _, err = c.QueueTracks(e.Ctx, guildID, e.User().ID, []lavalink.Track{tracks[index]}); err != nil {
		return e.CreateMessage(ui.CreateErr("An error occurred playing the song", err))
	}
	return c.updateHistoryList(e, "Queued "+tracks[index].Info.Title)
}

func (c *commands) OnHistoryClearButton(e *handler.ComponentEvent) error {
	if err := lavaqueue.ClearHistory(e.Ctx, c.Lavalink.ExistingPlayer(*e.GuildID()).Node, *e.GuildID()); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to clear history", err))
	}
	return c.updateHistoryList(e, "Cleared the history")
}

// nextRepeat is the repeat mode after queueType: off, the song, the queue, then off again.
func nextRepeat(queueType lavaqueue.QueueType) lavaqueue.QueueType {
	next := map[lavaqueue.QueueType]lavaqueue.QueueType{
		lavaqueue.QueueTypeNormal:      lavaqueue.QueueTypeRepeatTrack,
		lavaqueue.QueueTypeRepeatTrack: lavaqueue.QueueTypeRepeatQueue,
		lavaqueue.QueueTypeRepeatQueue: lavaqueue.QueueTypeNormal,
	}[queueType]
	if next == "" {
		return lavaqueue.QueueTypeNormal
	}
	return next
}

func repeatLabel(queueType lavaqueue.QueueType) string {
	switch queueType {
	case lavaqueue.QueueTypeRepeatTrack:
		return "song"
	case lavaqueue.QueueTypeRepeatQueue:
		return "queue"
	}
	return "off"
}

// trackRef names a track in a select menu by its position and identifier, so a click still finds it, or knows it's
// gone, after the list changed since the menu was drawn.
func trackRef(index int, track lavalink.Track) string {
	return strconv.Itoa(index) + ":" + ui.Trim(track.Info.Identifier, 90)
}

// findTrackRef returns the position of the track a trackRef names, or -1 when it's not in tracks any more.
func findTrackRef(tracks []lavalink.Track, ref string) int {
	indexText, identifier, _ := strings.Cut(ref, ":")
	matches := func(track lavalink.Track) bool { return ui.Trim(track.Info.Identifier, 90) == identifier }
	if index, err := strconv.Atoi(indexText); err == nil && index >= 0 && index < len(tracks) && matches(tracks[index]) {
		return index
	}
	for i, track := range tracks {
		if matches(track) {
			return i
		}
	}
	return -1
}

// pageVar reads the page a list menu's custom id carries, 0 when it has none.
func pageVar(vars map[string]string) int {
	page, _ := strconv.Atoi(vars["page"])
	return page
}

// selected returns the first value picked in a select menu.
func selected(e *handler.ComponentEvent) string {
	if data, ok := e.Data.(discord.StringSelectMenuInteractionData); ok && len(data.Values) > 0 {
		return data.Values[0]
	}
	return ""
}

// moveRef names a queue track in the custom id of the modal that moves it. Unlike trackRef it has no slashes, which
// the modal's route can't take, and stays short: the position and a hash of the song.
func moveRef(index int, track lavalink.Track) string {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(track.Info.SourceName + ":" + track.Info.Identifier))
	return fmt.Sprintf("%d-%08x", index, hash.Sum32())
}

// findMoveRef returns the position of the track a moveRef names, or -1 when it's not in tracks any more.
func findMoveRef(tracks []lavalink.Track, ref string) int {
	indexText, _, _ := strings.Cut(ref, "-")
	if index, err := strconv.Atoi(indexText); err == nil && index >= 0 && index < len(tracks) && moveRef(index, tracks[index]) == ref {
		return index
	}
	_, hash, _ := strings.Cut(ref, "-")
	for i, track := range tracks {
		if _, trackHash, _ := strings.Cut(moveRef(i, track), "-"); trackHash == hash {
			return i
		}
	}
	return -1
}

// OnQueueMoveSelect asks where to move the song picked in the queue menu, or which song to swap it with.
func (c *commands) OnQueueMoveSelect(e *handler.ComponentEvent) error {
	guildID := *e.GuildID()
	queue, err := lavaqueue.GetQueue(e.Ctx, c.Lavalink.ExistingPlayer(guildID).Node, guildID)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	index := findTrackRef(queue.Tracks, selected(e))
	if index < 0 {
		return c.updateQueueList(e, "That song isn't in the queue any more")
	}
	track := queue.Tracks[index]
	return e.Modal(discord.NewModalCreate(fmt.Sprintf("/queue/move-to/%s/%d", moveRef(index, track), pageVar(e.Vars)), "Move "+ui.Trim(track.Info.Title, 40),
		discord.NewLabel("Position", discord.NewShortTextInput("position").
			WithPlaceholder(fmt.Sprintf("1 to %d, it is at %d now", len(queue.Tracks), index+1)).
			WithMaxLength(6)),
		discord.NewLabel("Move or swap", discord.NewRadioGroup("mode",
			discord.NewRadioGroupOption("move", "Move it there").WithDescription("The songs in between shift by one").WithDefault(true),
			discord.NewRadioGroupOption("swap", "Swap it with the song there"),
		)),
	))
}

// moveCommand is the move or swap the modal of OnQueueMoveSelect asks for.
func (c *commands) moveCommand(ctx context.Context, guildID snowflake.ID, userID snowflake.ID, data discord.ModalSubmitInteractionData, ref string) (botwire.PlayerCommand, error) {
	command := botwire.PlayerCommand{GuildID: guildID, UserID: userID, Action: botwire.ActionQueueMove}
	queue, err := lavaqueue.GetQueue(ctx, c.Lavalink.ExistingPlayer(guildID).Node, guildID)
	if err != nil {
		return command, err
	}
	command.Index = findMoveRef(queue.Tracks, ref)
	if command.Index < 0 {
		return command, &botwire.Error{Code: botwire.ErrorNotFound, Message: "That song isn't in the queue any more"}
	}
	position, err := strconv.Atoi(strings.TrimSpace(data.Text("position")))
	if err != nil || position < 1 {
		return command, &botwire.Error{Code: botwire.ErrorBadRequest, Message: fmt.Sprintf("Type a position from 1 to %d", len(queue.Tracks))}
	}
	command.To = min(position, len(queue.Tracks)) - 1
	if mode, _ := data.OptRadioGroupValue("mode"); mode == "swap" {
		command.Action = botwire.ActionQueueSwap
	}
	return command, nil
}

// OnQueueMoveModal moves or swaps a song of the queue, from the modal of OnQueueMoveSelect.
func (c *commands) OnQueueMoveModal(e *handler.ModalEvent) error {
	command, err := c.moveCommand(e.Ctx, *e.GuildID(), e.User().ID, e.Data, e.Vars["ref"])
	if err != nil {
		return e.CreateMessage(proposalError(err))
	}
	notice := "That song is there already"
	if command.Index != command.To {
		if _, err = c.RunPlayerCommand(e.Ctx, command); err != nil {
			return e.CreateMessage(proposalError(err))
		}
		notice = fmt.Sprintf("Moved the song to %d", command.To+1)
		if command.Action == botwire.ActionQueueSwap {
			notice = fmt.Sprintf("Swapped the songs at %d and %d", command.Index+1, command.To+1)
		}
	}
	list, err := c.queueList(e.Ctx, *e.GuildID(), pageVar(e.Vars), notice)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

// OnQueueDedupe removes the songs that are in the queue twice, keeping the first.
func (c *commands) OnQueueDedupe(e *handler.ComponentEvent) error {
	notice, err := c.RunPlayerCommand(e.Ctx, botwire.PlayerCommand{GuildID: *e.GuildID(), UserID: e.User().ID, Action: botwire.ActionQueueDedupe})
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to remove the duplicates", err))
	}
	return c.updateQueueList(e, notice)
}
