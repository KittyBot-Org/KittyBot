package commands

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// createPlayer builds a player message with a link to the guild's web player.
func (c *commands) createPlayer(guildID snowflake.ID, player ui.Player) discord.MessageCreate {
	player.WebPlayer = c.WebPlayerURL(guildID)
	return ui.CreatePlayer(player)
}

// updatePlayer replaces a message with a player message with a link to the guild's web player.
func (c *commands) updatePlayer(guildID snowflake.ID, player ui.Player) discord.MessageUpdate {
	player.WebPlayer = c.WebPlayerURL(guildID)
	return ui.UpdatePlayer(player)
}

// withWebPlayer adds a link to the guild's web player to a list's buttons.
func (c *commands) withWebPlayer(guildID *snowflake.ID, list ui.List) ui.List {
	if guildID == nil {
		return list
	}
	if url := c.WebPlayerURL(*guildID); url != "" {
		list.More = append(list.More, ui.WebPlayerItem(url))
	}
	return list
}

// playing builds the player message for a track that just started playing.
func playing(track lavalink.Track) ui.Player {
	return nowPlaying(track, false)
}

// nowPlaying builds the player message for the playing track, labeled as paused when paused is set.
func nowPlaying(track lavalink.Track, paused bool) ui.Player {
	return ui.Player{
		Content: ui.NowPlaying{Track: track, Paused: paused, Requester: bot.Requester(track)}.String(),
		Artwork: ui.TrackArtwork(track),
		Paused:  paused,
		Like:    true,
		Lyrics:  true,
	}
}

// queued builds the player message after adding tracks to the queue.
// started is the track that started playing because of it, if any. source describes where the tracks came from, e.g. " from album `x`".
func queued(started *lavalink.Track, tracks []lavalink.Track, source string) ui.Player {
	added := len(tracks)
	var player ui.Player
	if started != nil {
		player = playing(*started)
		added--
	}

	var line string
	switch {
	case started != nil && added <= 0:
		if source != "" {
			line = "-# Playing" + source
		}
	case started != nil:
		line = fmt.Sprintf("-# "+ui.Icon(ui.IconAdd)+" Added %d more %s to the queue%s", added, songs(added), source)
	case added == 1:
		line = fmt.Sprintf(ui.Icon(ui.IconAdd)+" Added %s to the queue%s", ui.FormatTrack(tracks[0], 0), source)
		player.Artwork = ui.TrackArtwork(tracks[0])
	default:
		line = fmt.Sprintf(ui.Icon(ui.IconAdd)+" Added %d songs to the queue%s", added, source)
	}
	if line != "" {
		if player.Content != "" {
			player.Content += "\n"
		}
		player.Content += line
	}
	return player
}

func songs(n int) string {
	if n == 1 {
		return "song"
	}
	return "songs"
}

// maxChapterOptions is how many options a select menu takes.
const maxChapterOptions = 25

// chapterLine says which chapter plays.
func chapterLine(chapters []botwire.Chapter, current int) string {
	if current < 0 {
		return fmt.Sprintf("-# %d chapters", len(chapters))
	}
	return fmt.Sprintf("-# Chapter %d of %d · **%s**", current+1, len(chapters), ui.Trim(chapters[current].Name, 100))
}

// segmentLine says what SponsorBlock skips of the playing song.
func segmentLine(segments []botwire.Segment) string {
	var labels []string
	var skipped int64
	// The segments are sorted by start, and can overlap.
	var end int64
	for _, segment := range segments {
		if !slices.Contains(labels, segment.Label) {
			labels = append(labels, segment.Label)
		}
		skipped += max(segment.End-max(segment.Start, end), 0)
		end = max(end, segment.End)
	}
	return fmt.Sprintf("-# SponsorBlock skips %s · %s", ui.FormatDuration(lavalink.Duration(skipped)*lavalink.Millisecond), strings.Join(labels, ", "))
}

// chapterMenu jumps to a chapter of the playing song. With more chapters than a menu takes, it shows the ones around
// the playing one.
func chapterMenu(chapters []botwire.Chapter, current int) discord.ActionRowComponent {
	from := 0
	if len(chapters) > maxChapterOptions {
		from = min(max(current-maxChapterOptions/2, 0), len(chapters)-maxChapterOptions)
	}
	to := min(from+maxChapterOptions, len(chapters))
	options := make([]discord.StringSelectMenuOption, 0, to-from)
	for i := from; i < to; i++ {
		chapter := chapters[i]
		name := chapter.Name
		if strings.TrimSpace(name) == "" {
			name = fmt.Sprintf("Chapter %d", i+1)
		}
		options = append(options, discord.NewStringSelectMenuOption(ui.Trim(name, 100), strconv.FormatInt(chapter.Start, 10)).
			WithDescription(fmt.Sprintf("%d · %s", i+1, ui.FormatDuration(lavalink.Duration(chapter.Start)*lavalink.Millisecond))).
			WithDefault(i == current))
	}
	return discord.NewActionRow(discord.NewStringSelectMenu("/player/chapter", "Jump to a chapter", options...))
}

// chapterStart is where the chapter picked in the menu starts.
func chapterStart(data discord.StringSelectMenuInteractionData) (lavalink.Duration, error) {
	if len(data.Values) == 0 {
		return 0, errors.New("no chapter picked")
	}
	ms, err := strconv.ParseInt(data.Values[0], 10, 64)
	if err != nil || ms < 0 {
		return 0, errors.New("invalid chapter")
	}
	return lavalink.Duration(ms) * lavalink.Millisecond, nil
}
