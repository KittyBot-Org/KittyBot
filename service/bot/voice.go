package bot

import (
	"context"
	"log/slog"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

// CheckVoice makes sure the user is in the bot's voice channel, which they need to be to change the music. It returns
// a *botwire.Error to show them otherwise. While the bot is in no channel nobody's music is affected, so everyone may.
func (b *Bot) CheckVoice(guildID snowflake.ID, userID snowflake.ID) error {
	return checkVoice(b.voiceChannel(guildID, b.Discord.ApplicationID), b.voiceChannel(guildID, userID))
}

// PlayChannel returns the voice channel to play in for the user: theirs, which has to be the bot's if it is in one.
// It returns a *botwire.Error to show them otherwise.
func (b *Bot) PlayChannel(guildID snowflake.ID, userID snowflake.ID) (snowflake.ID, error) {
	return playChannel(b.voiceChannel(guildID, b.Discord.ApplicationID), b.voiceChannel(guildID, userID))
}

// InVoice is whether the bot is in a voice channel of the guild, with or without a player.
func (b *Bot) InVoice(guildID snowflake.ID) bool {
	return b.voiceChannel(guildID, b.Discord.ApplicationID) != nil
}

// voiceChannel is the voice channel the user is in, nil when they are in none.
func (b *Bot) voiceChannel(guildID snowflake.ID, userID snowflake.ID) *snowflake.ID {
	voiceState, ok := b.Discord.Caches.VoiceState(guildID, userID)
	if !ok {
		return nil
	}
	return voiceState.ChannelID
}

func checkVoice(botChannel *snowflake.ID, userChannel *snowflake.ID) error {
	if botChannel == nil || (userChannel != nil && *userChannel == *botChannel) {
		return nil
	}
	return playerError(botwire.ErrorNotInVoice, "Join my voice channel first, then you can control the music")
}

func playChannel(botChannel *snowflake.ID, userChannel *snowflake.ID) (snowflake.ID, error) {
	if err := checkVoice(botChannel, userChannel); err != nil {
		return 0, err
	}
	if userChannel == nil {
		return 0, playerError(botwire.ErrorNotInVoice, "Join a voice channel first, then I can play there")
	}
	return *userChannel, nil
}

// voiceRecoveryDelay leaves the gateway time to store a guild it just told the bot about.
const voiceRecoveryDelay = time.Second

// lastChannel is the voice channel the player plays in. The player forgets it when the voice connection closes, so the
// bot remembers it too.
func (b *Bot) lastChannel(player *disgolink.Player) (snowflake.ID, bool) {
	if player.Voice.ChannelID != 0 {
		return player.Voice.ChannelID, true
	}
	if channelID, ok := b.channels.Load(player.GuildID); ok {
		return channelID.(snowflake.ID), true
	}
	return 0, false
}

// onOwnVoiceState passes on that the bot joined, moved to or left a voice channel.
func (b *Bot) onOwnVoiceState(ctx context.Context, guildID snowflake.ID, channelID *snowflake.ID, sessionID string) {
	if channelID != nil {
		b.leaving.Delete(guildID)
		b.channels.Store(guildID, *channelID)
		b.Lavalink.OnVoiceStateUpdate(ctx, guildID, channelID, sessionID)
		return
	}
	if _, leaving := b.leaving.LoadAndDelete(guildID); leaving {
		// The bot comes right back, see ConnectVoice, and disgolink would end the player.
		return
	}
	player := b.Lavalink.ExistingPlayer(guildID)
	if player == nil {
		return
	}
	if err := b.DestroyPlayer(ctx, player); err != nil {
		slog.ErrorContext(ctx, "failed to end the player after leaving its voice channel", slog.String("guild_id", guildID.String()), tint.Err(err))
		b.forgetPlayer(guildID)
	}
}

// onVoiceClosed gets a player its voice connection back after Lavalink lost it.
func (b *Bot) onVoiceClosed(guildID snowflake.ID, code int) {
	switch code {
	case voiceSessionInvalid, voiceSessionTimeout:
		// Discord still shows the bot in the channel, but nobody hears it.
		b.rejoinVoice(guildID)
	default:
		b.recoverVoice(guildID)
	}
}

// Why Discord closes a voice connection that needs a new one. See Discord's voice close event codes.
const (
	voiceSessionInvalid = 4006
	voiceSessionTimeout = 4009
)

// recoverVoice rejoins the voice channel of a player the bot isn't in anymore. A restart of the gateway ends its Discord
// session, and Discord removes the bot from every voice channel with it, while Lavalink keeps the players. It runs for
// every guild the gateway reports when it starts, and for the players the bot restores when it starts itself.
func (b *Bot) recoverVoice(guildID snowflake.ID) {
	b.reconnectVoice(guildID, false)
}

// rejoinVoice leaves and joins the player's voice channel for a new voice connection.
func (b *Bot) rejoinVoice(guildID snowflake.ID) {
	b.reconnectVoice(guildID, true)
}

// reconnectVoice connects the player to its voice channel again if the bot isn't in it. With rejoin, it also does when
// the bot still is, unless the player has a connection.
func (b *Bot) reconnectVoice(guildID snowflake.ID, rejoin bool) {
	if b.Lavalink.ExistingPlayer(guildID) == nil {
		return
	}
	if _, running := b.recovering.LoadOrStore(guildID, true); running {
		return
	}
	defer b.recovering.Delete(guildID)
	time.Sleep(b.recoveryDelay)

	player := b.Lavalink.ExistingPlayer(guildID)
	if player == nil || b.failover.isHeld(guildID) {
		return
	}
	channelID, known := b.lastChannel(player)
	if !known {
		return
	}
	if b.voiceChannel(guildID, b.Discord.ApplicationID) != nil && (!rejoin || player.Voice.SessionID != "") {
		return
	}
	if _, known := b.Discord.Caches.Guild(guildID); !known {
		// The gateway is still starting and reports the guild soon.
		return
	}
	logger := slog.With(slog.String("guild_id", guildID.String()), slog.String("channel_id", channelID.String()))
	if player.Track == nil {
		// Nothing plays, so there is no need to come back. The next play joins again.
		player.Voice = lavalink.VoiceState{}
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, voiceConnectTimeout+5*time.Second)
	defer cancel()
	if err := b.ConnectVoice(ctx, guildID, channelID); err != nil {
		logger.ErrorContext(ctx, "failed to rejoin the voice channel", tint.Err(err))
		if rejoin {
			// It would play on with nobody hearing it.
			b.dropPlayer(guildID)
		}
		return
	}
	logger.InfoContext(ctx, "rejoined the voice channel")
	// Everyone may have left meanwhile.
	b.checkAlone(guildID)
	b.PlayerChanged(guildID)
}
