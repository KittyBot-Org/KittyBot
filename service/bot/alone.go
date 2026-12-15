package bot

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"
)

// aloneLeaveAfter is how long the bot stays in a voice channel with nobody to listen before it leaves.
const aloneLeaveAfter = 5 * time.Minute

// aloneWatcher pauses the music while the bot is left alone in its voice channel, and leaves the channel when nobody
// comes back for a while. Live streams keep playing, since pausing them would skip what happens meanwhile.
type aloneWatcher struct {
	mu sync.Mutex
	// guilds are the guilds where the bot is alone right now.
	guilds map[snowflake.ID]*aloneGuild
}

type aloneGuild struct {
	// leave fires when the bot has been alone for aloneLeaveAfter.
	leave *time.Timer
	// paused is set when the watcher paused the music, so it resumes it, but not music someone else paused.
	paused bool
}

// checkAlone looks at who is in the bot's voice channel after a voice state in the guild changed. It runs for
// everyone's voice updates, since someone leaving or joining the bot's channel changes whether it is alone.
func (b *Bot) checkAlone(guildID snowflake.ID) {
	botState, inVoice := b.Discord.Caches.VoiceState(guildID, b.Discord.ApplicationID)
	alone := inVoice && botState.ChannelID != nil && b.isAlone(guildID, *botState.ChannelID)

	w := &b.alone
	w.mu.Lock()
	defer w.mu.Unlock()
	state := w.guilds[guildID]

	if !alone {
		if state == nil {
			return
		}
		state.leave.Stop()
		delete(w.guilds, guildID)
		// Only resume when someone is back; after the bot left there is nothing to resume.
		if state.paused && inVoice {
			go b.setAlonePaused(guildID, false)
		}
		return
	}
	if state != nil {
		// Still alone; the timer keeps running from when it started.
		return
	}

	state = &aloneGuild{}
	if player := b.Lavalink.ExistingPlayer(guildID); player != nil && player.Track != nil && !player.Track.Info.IsStream && !player.Paused {
		state.paused = true
		go b.setAlonePaused(guildID, true)
	}
	state.leave = time.AfterFunc(aloneLeaveAfter, func() { b.leaveAlone(guildID, state) })
	if w.guilds == nil {
		w.guilds = make(map[snowflake.ID]*aloneGuild)
	}
	w.guilds[guildID] = state
}

// isAlone reports whether nobody but bots is in the channel with the bot. Members missing from the cache count as
// people, so the bot rather stays than leaves someone.
func (b *Bot) isAlone(guildID snowflake.ID, channelID snowflake.ID) bool {
	for voiceState := range b.Discord.Caches.VoiceStates(guildID) {
		if voiceState.UserID == b.Discord.ApplicationID || voiceState.ChannelID == nil || *voiceState.ChannelID != channelID {
			continue
		}
		if member, ok := b.Discord.Caches.Member(guildID, voiceState.UserID); ok && member.User.Bot {
			continue
		}
		return false
	}
	return true
}

func (b *Bot) setAlonePaused(guildID snowflake.ID, paused bool) {
	player := b.Lavalink.ExistingPlayer(guildID)
	if player == nil || player.Paused == paused {
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	if err := player.Update(ctx, disgolink.WithPaused(paused)); err != nil {
		slog.ErrorContext(ctx, "failed to pause the player while alone", slog.String("guild_id", guildID.String()), slog.Bool("paused", paused), tint.Err(err))
		return
	}
	slog.InfoContext(ctx, "changed the pause while alone", slog.String("guild_id", guildID.String()), slog.Bool("paused", paused))
	b.PlayerChanged(guildID)
}

// leaveAlone stops the music and leaves the voice channel, if the bot is still alone since state began.
func (b *Bot) leaveAlone(guildID snowflake.ID, state *aloneGuild) {
	w := &b.alone
	w.mu.Lock()
	if w.guilds[guildID] != state {
		w.mu.Unlock()
		return
	}
	delete(w.guilds, guildID)
	w.mu.Unlock()

	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	if player := b.Lavalink.ExistingPlayer(guildID); player != nil {
		if err := player.Destroy(ctx); err != nil {
			slog.ErrorContext(ctx, "failed to stop the player after being alone", slog.String("guild_id", guildID.String()), tint.Err(err))
		}
	}
	if err := b.Discord.UpdateVoiceState(ctx, guildID, nil, false, false); err != nil {
		slog.ErrorContext(ctx, "failed to leave the voice channel after being alone", slog.String("guild_id", guildID.String()), tint.Err(err))
		return
	}
	slog.InfoContext(ctx, "left the voice channel after being alone", slog.String("guild_id", guildID.String()))
	b.PlayerChanged(guildID)
}
