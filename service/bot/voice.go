package bot

import (
	"github.com/disgoorg/snowflake/v2"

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
