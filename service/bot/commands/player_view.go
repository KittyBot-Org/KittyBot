package commands

import (
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"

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
