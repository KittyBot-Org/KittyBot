package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// playCommand is its own command, since playing a song is what members do most.
var playCommand = discord.SlashCommandCreate{
	Name:        "play",
	Description: "Plays a song",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionString{
			Name:         "query",
			Description:  "The song or search to play",
			Required:     true,
			Autocomplete: true,
		},
		discord.ApplicationCommandOptionString{
			Name:        "source",
			Description: "The source to search on",
			Choices:     searchSources,
		},
	},
}

// searchSources are where /play and adding songs to a playlist search, when the query isn't a link.
var searchSources = []discord.ApplicationCommandOptionChoiceString{
	{Name: "YouTube", Value: string(lavalink.SearchTypeYouTube)},
	{Name: "YouTube Music", Value: string(lavalink.SearchTypeYouTubeMusic)},
	{Name: "SoundCloud", Value: string(lavalink.SearchTypeSoundCloud)},
	{Name: "Spotify", Value: "spsearch"},
	{Name: "Apple Music", Value: "amsearch"},
	{Name: "Deezer", Value: "dzsearch"},
	{Name: "Deezer ISRC", Value: "dzisrc"},
}

var playerCommand = discord.SlashCommandCreate{
	Name:        "player",
	Description: "Controls the music player",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionSubCommand{
			Name:        "now-playing",
			Description: "Shows the playing song, how far along it is and the repeat mode.",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "pause",
			Description: "Pauses the player.",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "resume",
			Description: "Resumes the player.",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "skip",
			Description: "Skips to the next song in the queue",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "previous",
			Description: "Skips to the previous song in the history",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "queue",
			Description: "Shows the queue, where songs are shuffled, repeated, removed and cleared",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "history",
			Description: "Shows the songs played before, to play one again or clear them",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "stop",
			Description: "Stops the music and leaves the voice channel",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "volume",
			Description: "Sets the player volume.",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "volume",
					Description:  "The volume to set.",
					Required:     true,
					Autocomplete: true,
					MinValue:     new(0),
					MaxValue:     new(200),
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "seek",
			Description: "Seeks to a position in the current song.",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "position",
					Description:  "The position to seek to, like 90 or 1:30",
					Required:     true,
					Autocomplete: true,
				},
				discord.ApplicationCommandOptionInt{
					Name:        "unit",
					Description: "The unit of the position, seconds by default",
					Choices: []discord.ApplicationCommandOptionChoiceInt{
						{
							Name:  "Hours",
							Value: int(lavalink.Hour),
						},
						{
							Name:  "Minutes",
							Value: int(lavalink.Minute),
						},
						{
							Name:  "Seconds",
							Value: int(lavalink.Second),
						},
						{
							Name:  "Milliseconds",
							Value: int(lavalink.Millisecond),
						},
					},
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "dj-mode",
			Description: "Turns DJ mode on or off. While it's on and a DJ listens, others propose what to do",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionBool{
					Name:        "enabled",
					Description: "Whether DJ mode is on",
					Required:    true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "timeout",
			Description: "Turns pausing and leaving when everyone left on or off, until the music is stopped",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionBool{
					Name:        "enabled",
					Description: "Whether to pause when everyone left, and leave after 5 minutes",
					Required:    true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "autoplay",
			Description: "Turns queueing similar songs when the queue runs out on or off, until the music is stopped",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionBool{
					Name:        "enabled",
					Description: "Whether to queue similar songs when the queue runs out",
					Required:    true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "muted",
			Description: "Shows who DJs muted, so they can't ask for anything, and lets DJs unmute them",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "forward",
			Description: "Forwards the current song by the given number of seconds",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "seconds",
					Description:  "Seconds to forward",
					Required:     true,
					Autocomplete: true,
					MinValue:     new(1),
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "rewind",
			Description: "Rewinds the current song by the given number of seconds",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "seconds",
					Description:  "Seconds to rewind",
					Required:     true,
					Autocomplete: true,
					MinValue:     new(1),
				},
			},
		},
	},
}

// filterCommand opens the filter editor, where everything about how the music sounds is changed.
var filterCommand = discord.SlashCommandCreate{
	Name:        "filters",
	Description: "Changes how the music sounds, with presets and buttons for the filters",
}

func (c *commands) OnPlayerNowPlaying(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	view, err := c.nowPlayingView(e.Ctx, *e.GuildID())
	if errors.Is(err, errNothingPlaying) {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	return e.CreateMessage(c.createPlayer(*e.GuildID(), view))
}

// OnPlayerChapter jumps to the chapter picked in the menu of /player now-playing.
func (c *commands) OnPlayerChapter(e *handler.ComponentEvent) error {
	data, _ := e.Data.(discord.StringSelectMenuInteractionData)
	start, err := chapterStart(data)
	if err != nil {
		return e.CreateMessage(ui.CreateError("That chapter doesn't exist"))
	}
	if err = c.Seek(e.Ctx, c.Lavalink.Player(*e.GuildID()), start); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to jump to the chapter", err))
	}
	view, err := c.nowPlayingView(e.Ctx, *e.GuildID())
	if errors.Is(err, errNothingPlaying) {
		return e.UpdateMessage(ui.Update(err.Error()))
	}
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	return e.UpdateMessage(c.updatePlayer(*e.GuildID(), view))
}

// errNothingPlaying is what nowPlayingView says without a song.
var errNothingPlaying = errors.New("There is no song playing right now.")

// nowPlayingView shows the playing song with how far it is, its chapters, and how the player is set.
func (c *commands) nowPlayingView(ctx context.Context, guildID snowflake.ID) (ui.Player, error) {
	player := c.Lavalink.Player(guildID)
	queue, err := lavaqueue.GetQueue(ctx, player.Node, guildID)
	if err != nil {
		return ui.Player{}, err
	}

	track := player.Track
	if track == nil {
		return ui.Player{}, errNothingPlaying
	}

	view := nowPlaying(*track, player.Paused)
	content := view.Content

	if !track.Info.IsStream && track.Info.Length > 0 {
		bar := [10]string{"▬", "▬", "▬", "▬", "▬", "▬", "▬", "▬", "▬", "▬"}
		t1 := c.SongPosition(player)
		t2 := track.Info.Length
		p := min(max(int(float64(t1)/float64(t2)*10), 0), len(bar)-1)
		bar[p] = ui.Icon(ui.IconKnob)
		content += fmt.Sprintf("\n`%s` %s `%s`", ui.FormatDuration(t1), strings.Join(bar[:], ""), ui.FormatDuration(t2))
	}
	if chapters := c.Chapters(player); len(chapters) > 0 {
		current := bot.CurrentChapter(chapters, c.SongPosition(player))
		content += "\n" + chapterLine(chapters, current)
		view.Extra = append(view.Extra, chapterMenu(chapters, current))
	} else if c.ChaptersFailed(player) {
		content += "\n-# Couldn't load the chapters"
	}
	if segments := c.Segments(player); len(segments) > 0 {
		content += "\n" + segmentLine(segments)
	}

	loop := ""
	switch queue.Mode {
	case lavaqueue.QueueTypeRepeatTrack:
		loop = " · " + ui.Icon(ui.IconRepeatOne) + " Repeating the song"
	case lavaqueue.QueueTypeRepeatQueue:
		loop = " · " + ui.Icon(ui.IconRepeat) + " Repeating the queue"
	}
	timeout := ""
	if c.TimeoutOff(guildID) {
		timeout = " · Timeout off"
	}
	if c.Autoplay(ctx, guildID) {
		timeout += " · Autoplay on"
	}
	content += fmt.Sprintf("\n-# "+ui.Icon(ui.IconVolume)+" %d%% · %d songs in queue%s%s", player.Volume, len(queue.Tracks), loop, timeout)

	view.Content = content
	return view, nil
}

func (c *commands) OnPlayerPause(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	if err := player.Update(e.Ctx, disgolink.WithPaused(true)); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to pause the player", err))
	}
	return e.CreateMessage(c.createPlayer(*e.GuildID(), ui.Player{Content: ui.Icon(ui.IconPause) + " Paused the player.", Paused: true}))
}

func (c *commands) OnPlayerResume(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	if err := player.Update(e.Ctx, disgolink.WithPaused(false)); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to resume the player", err))
	}
	return e.CreateMessage(c.createPlayer(*e.GuildID(), ui.Player{Content: ui.Icon(ui.IconPlay) + " Resumed the player."}))
}

func (c *commands) OnPlayerStop(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	if err := c.DestroyPlayer(e.Ctx, player); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to stop the player", err))
	}

	c.PlayerStopped(*e.GuildID())
	if err := c.Discord.UpdateVoiceState(e.Ctx, *e.GuildID(), nil, false, false); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to disconnect from the voice channel", err))
	}

	return e.CreateMessage(ui.Create(ui.Icon(ui.IconStop) + " Stopped the music and left the voice channel."))
}

// OnPlayerTimeout turns on or off that the bot pauses and leaves once everyone else left, until the player ends.
func (c *commands) OnPlayerTimeout(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	enabled := data.Bool("enabled")
	if err := c.SetTimeout(e.Ctx, *e.GuildID(), enabled); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to change the timeout", err))
	}
	if enabled {
		return e.CreateMessage(ui.Create("Turned the timeout on. When everyone leaves, I pause the music and leave after 5 minutes."))
	}
	return e.CreateMessage(ui.Create("Turned the timeout off. The music keeps playing when everyone leaves, until someone stops it."))
}

// OnPlayerAutoplay turns on or off that similar songs are queued once the queue runs out, until the player ends.
func (c *commands) OnPlayerAutoplay(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	enabled := data.Bool("enabled")
	if err := c.SetAutoplay(e.Ctx, *e.GuildID(), enabled); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to change autoplay", err))
	}
	return e.CreateMessage(ui.Create(autoplayNotice(enabled)))
}

func autoplayNotice(enabled bool) string {
	if enabled {
		return "Turned autoplay on. When the queue runs out, I queue songs like the last one."
	}
	return "Turned autoplay off. The music stops when the queue runs out."
}

// skippedLast answers skipping a song with nothing queued after it.
var skippedLast = ui.Icon(ui.IconNext) + " Skipped the last song, the queue is empty."

func (c *commands) OnPlayerNext(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	track, err := bot.SkipTrack(e.Ctx, player)
	if err != nil {
		if bot.IsNotFound(err) {
			return e.CreateMessage(ui.CreateError("No more songs in queue"))
		}
		return e.CreateMessage(ui.CreateErr("Failed to skip to the next song", err))
	}

	if track == nil {
		return e.CreateMessage(ui.Create(skippedLast))
	}
	return e.CreateMessage(c.createPlayer(*e.GuildID(), playing(*track)))
}

func (c *commands) OnPlayerPrevious(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	track, err := lavaqueue.QueuePreviousTrack(e.Ctx, player.Node, *e.GuildID(), 1)
	if err != nil {
		if bot.IsNotFound(err) {
			return e.CreateMessage(ui.CreateError("No songs in history"))
		}
		return e.CreateMessage(ui.CreateErr("Failed to skip to the next song", err))
	}

	return e.CreateMessage(c.createPlayer(*e.GuildID(), playing(*track)))
}

func (c *commands) OnPlayerVolume(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	volume := data.Int("volume")

	if err := player.Update(e.Ctx, disgolink.WithVolume(volume)); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to set the volume", err))
	}
	return e.CreateMessage(c.createPlayer(*e.GuildID(), ui.Player{Content: fmt.Sprintf(ui.Icon(ui.IconVolume)+" Set the volume to %d%%.", volume), Paused: player.Paused}))
}

// seekPosition is where /player seek seeks to. The unit defaults to seconds.
func seekPosition(data discord.SlashCommandInteractionData) lavalink.Duration {
	position := data.Int("position")
	duration, ok := data.OptInt("unit")
	if !ok {
		duration = int(lavalink.Second)
	}
	return lavalink.Duration(position * duration)
}

func (c *commands) OnPlayerSeek(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	newPos := seekPosition(data)
	if err := c.Seek(e.Ctx, player, newPos); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to seek", err))
	}
	return e.CreateMessage(c.createPlayer(*e.GuildID(), ui.Player{Content: fmt.Sprintf(ui.Icon(ui.IconSeek)+" Seeked to %s.", ui.FormatDuration(newPos)), Paused: player.Paused}))
}

func (c *commands) OnPlayerNextButton(e *handler.ComponentEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	track, err := bot.SkipTrack(e.Ctx, player)
	if err != nil {
		if bot.IsNotFound(err) {
			return e.CreateMessage(ui.CreateError("No more songs in queue"))
		}
		return e.CreateMessage(ui.CreateErr("Failed to skip to the next song", err))
	}

	if track == nil {
		return e.UpdateMessage(ui.Update(skippedLast))
	}
	return e.UpdateMessage(c.updatePlayer(*e.GuildID(), playing(*track)))
}

func (c *commands) OnPlayerPreviousButton(e *handler.ComponentEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	track, err := lavaqueue.QueuePreviousTrack(e.Ctx, player.Node, *e.GuildID(), 1)
	if err != nil {
		if bot.IsNotFound(err) {
			return e.CreateMessage(ui.CreateError("No songs in history"))
		}
		return e.CreateMessage(ui.CreateErr("Failed to skip to the next song", err))
	}

	return e.UpdateMessage(c.updatePlayer(*e.GuildID(), playing(*track)))
}

func (c *commands) OnPlayerPlayPauseButton(e *handler.ComponentEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	paused := !player.Paused
	if err := player.Update(e.Ctx, disgolink.WithPaused(paused)); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to pause the player", err))
	}
	// Keep showing the song, only swap the state and the play/pause button.
	if track := player.Track; track != nil {
		return e.UpdateMessage(c.updatePlayer(*e.GuildID(), nowPlaying(*track, paused)))
	}
	if paused {
		return e.UpdateMessage(c.updatePlayer(*e.GuildID(), ui.Player{Content: ui.Icon(ui.IconPause) + " Paused the player.", Paused: true}))
	}
	return e.UpdateMessage(c.updatePlayer(*e.GuildID(), ui.Player{Content: ui.Icon(ui.IconPlay) + " Resumed the player."}))
}

func (c *commands) OnPlayerStopButton(e *handler.ComponentEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	if err := c.DestroyPlayer(e.Ctx, player); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to stop the player", err))
	}

	c.PlayerStopped(*e.GuildID())
	if err := c.Discord.UpdateVoiceState(e.Ctx, *e.GuildID(), nil, false, false); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to disconnect from the voice channel", err))
	}

	return e.UpdateMessage(ui.Update(ui.Icon(ui.IconStop) + " Stopped the music and left the voice channel."))
}

func (c *commands) OnPlayerShuffleButton(e *handler.ComponentEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	if err := lavaqueue.ShuffleQueue(e.Ctx, player.Node, *e.GuildID()); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to shuffle queue", err))
	}
	return e.UpdateMessage(c.updatePlayer(*e.GuildID(), withNotice(player, ui.Icon(ui.IconShuffle)+" Shuffled the queue")))
}

// OnPlayerRepeatButton steps through the repeat modes like the queue menu's button: off, the song, the queue.
func (c *commands) OnPlayerRepeatButton(e *handler.ComponentEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	queue, err := lavaqueue.GetQueue(e.Ctx, player.Node, *e.GuildID())
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	next := nextRepeat(queue.Mode)
	if _, err = lavaqueue.UpdateQueue(e.Ctx, player.Node, *e.GuildID(), lavaqueue.QueueUpdate{Mode: &next}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to update player", err))
	}
	return e.UpdateMessage(c.updatePlayer(*e.GuildID(), withNotice(player, ui.Icon(ui.IconRepeat)+" Repeat: "+repeatLabel(next))))
}

// OnPlayerQueueButton shows the queue menu to whoever clicked, so the channel isn't filled with queues.
func (c *commands) OnPlayerQueueButton(e *handler.ComponentEvent) error {
	list, err := c.queueList(e.Ctx, *e.GuildID(), 0, "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get queue", err))
	}
	return e.CreateMessage(onlyYou(ui.CreateList(list)))
}

// OnPlayerFiltersButton opens the filter editor for whoever clicked.
func (c *commands) OnPlayerFiltersButton(e *handler.ComponentEvent) error {
	editor := filterEditor(c.Lavalink.Player(*e.GuildID()).Filters, c.savedFilters(e.Ctx, e.User().ID), c.WebPlayerURL(*e.GuildID()))
	return e.CreateMessage(onlyYou(ui.CreateComponents(editor...)))
}

// withNotice keeps the player showing the playing song, with notice under it, like what a click in its menu did.
func withNotice(player *disgolink.Player, notice string) ui.Player {
	if track := player.Track; track != nil {
		p := nowPlaying(*track, player.Paused)
		p.Content += "\n-# " + notice
		return p
	}
	return ui.Player{Content: notice, Paused: player.Paused}
}

// onlyYou makes a reply ephemeral.
func onlyYou(message discord.MessageCreate) discord.MessageCreate {
	message.Flags = message.Flags.Add(discord.MessageFlagEphemeral)
	return message
}
