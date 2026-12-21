package bot

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/cacheclient"
)

// aloneLeaveAfter is how long the bot stays in a voice channel with nobody to listen before it leaves.
const aloneLeaveAfter = 5 * time.Minute

// aloneWatcher pauses the music while the bot is left alone in its voice channel, and leaves the channel when nobody
// comes back for a while. Live streams keep playing, since pausing them would skip what happens meanwhile. It leaves
// players with their timeout off alone, see TimeoutOff.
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
	b.watchAlone(guildID, false)
}

// checkAloneEverywhere looks at every voice channel the bot is in when it starts. The people may have left while it was
// gone, and the bot it was before has forgotten since when it was alone.
func (b *Bot) checkAloneEverywhere() {
	caches, ok := b.Discord.Caches.(*cacheclient.Client)
	if !ok {
		return
	}
	// The players come back from Lavalink at the same time.
	time.Sleep(2 * b.recoveryDelay)
	b.dropOldTimeouts()
	b.dropOldAutoplay()
	for _, state := range caches.UserVoiceStates(b.Discord.ApplicationID) {
		if state.ChannelID != nil && b.handles(state.GuildID) {
			b.watchAlone(state.GuildID, true)
		}
	}
}

// watchAlone starts or stops the watch over a guild. started is set when the bot just started: music that is paused
// then was most likely paused because the bot was alone already, so it goes on when someone comes back.
func (b *Bot) watchAlone(guildID snowflake.ID, started bool) {
	botState, inVoice := b.Discord.Caches.VoiceState(guildID, b.Discord.ApplicationID)
	alone := !b.TimeoutOff(guildID) && inVoice && botState.ChannelID != nil && b.isAlone(guildID, *botState.ChannelID)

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
	if player := b.Lavalink.ExistingPlayer(guildID); player != nil && player.Track != nil && !player.Track.Info.IsStream && (started || !player.Paused) {
		state.paused = true
		go b.setAlonePaused(guildID, true)
	}
	state.leave = time.AfterFunc(b.aloneLeaveAfter, func() { b.leaveAlone(guildID, state) })
	if w.guilds == nil {
		w.guilds = make(map[snowflake.ID]*aloneGuild)
	}
	w.guilds[guildID] = state
}

// isAlone reports whether nobody but bots is in the channel with the bot. The gateway knows who is in the channel; when
// it can't tell, the bot isn't alone, so it rather stays than leaves someone.
func (b *Bot) isAlone(guildID snowflake.ID, channelID snowflake.ID) bool {
	members, ok := b.voiceMembers(guildID, channelID)
	if !ok {
		return false
	}
	return !slices.ContainsFunc(members, func(member cacheclient.VoiceMember) bool { return !member.Member.User.Bot })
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

	// Look again before leaving, in case someone's return was missed.
	if botState, ok := b.Discord.Caches.VoiceState(guildID, b.Discord.ApplicationID); !ok || botState.ChannelID == nil || !b.isAlone(guildID, *botState.ChannelID) {
		if state.paused {
			b.setAlonePaused(guildID, false)
		}
		return
	}

	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	if player := b.Lavalink.ExistingPlayer(guildID); player != nil {
		if err := b.DestroyPlayer(ctx, player); err != nil {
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
