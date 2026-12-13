package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybotgo/service/bot"
	"github.com/kittybot-org/kittybotgo/service/bot/ui"
)

// isNotFound reports whether err is a Lavalink 404, which lavaqueue returns for an empty queue or history.
// lavaqueue returns lavalink.Error as a value, so errors.As needs a value target.
func isNotFound(err error) bool {
	var lavalinkErr lavalink.Error
	return errors.As(err, &lavalinkErr) && lavalinkErr.Status == http.StatusNotFound
}

// voiceConnectTimeout is how long to wait for Discord to hand the voice connection to Lavalink.
const voiceConnectTimeout = 10 * time.Second

// connectVoice makes sure Lavalink has a voice connection for the guild before anything is queued.
// After a bot restart the bot can still sit in a channel while Lavalink has no voice connection for it,
// so in that case it leaves and rejoins to get a fresh voice session from Discord.
func (c *commands) connectVoice(e *handler.CommandEvent, channelID snowflake.ID) error {
	guildID := *e.GuildID()
	player := c.Lavalink.Player(guildID)
	if player.Voice.Endpoint != "" && player.Voice.SessionID != "" {
		return nil
	}

	if _, inVoice := c.Discord.Caches.VoiceState(guildID, e.ApplicationID()); inVoice {
		if err := c.Discord.UpdateVoiceState(e.Ctx, guildID, nil, false, false); err != nil {
			return fmt.Errorf("leave voice channel: %w", err)
		}
	}
	if err := c.Discord.UpdateVoiceState(e.Ctx, guildID, &channelID, false, false); err != nil {
		return fmt.Errorf("join voice channel: %w", err)
	}

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.After(voiceConnectTimeout)
	for {
		select {
		case <-ticker.C:
			if player = c.Lavalink.Player(guildID); player.Voice.Endpoint != "" && player.Voice.SessionID != "" {
				return nil
			}
		case <-timeout:
			return errors.New("timed out waiting for the voice connection")
		case <-e.Ctx.Done():
			return e.Ctx.Err()
		}
	}
}

// playing builds the player message for a track that just started playing.
func playing(track lavalink.Track) ui.Player {
	return nowPlaying(track, false)
}

// nowPlaying builds the player message for the playing track, labeled as paused when paused is set.
func nowPlaying(track lavalink.Track, paused bool) ui.Player {
	return ui.Player{
		Content: ui.NowPlaying{Track: track, Paused: paused, Requester: requester(track)}.String(),
		Artwork: ui.TrackArtwork(track),
		Paused:  paused,
		Like:    true,
	}
}

// requester returns the user who queued the track, or 0 if it isn't known.
func requester(track lavalink.Track) snowflake.ID {
	var userData bot.UserData
	if len(track.UserData) == 0 || json.Unmarshal([]byte(track.UserData), &userData) != nil {
		return 0
	}
	return userData.Requester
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
