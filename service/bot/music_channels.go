package bot

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

// Admins can keep the music to some channels: music commands only work in the text channels they list, and the bot only
// joins the voice channels they list. An empty list allows every channel.

// channelAllowed reports whether the channel, or the channel a thread is in, is in the list. An empty list allows all.
func channelAllowed(allowed []int64, channelID snowflake.ID, parentID snowflake.ID) bool {
	return len(allowed) == 0 || slices.Contains(allowed, int64(channelID)) || (parentID != 0 && slices.Contains(allowed, int64(parentID)))
}

// MentionChannels lists the channels as mentions, like "#a, #b or #c".
func MentionChannels(ids []int64) string {
	mentions := make([]string, len(ids))
	for i, id := range ids {
		mentions[i] = discord.ChannelMention(snowflake.ID(id))
	}
	if len(mentions) < 2 {
		return strings.Join(mentions, "")
	}
	return strings.Join(mentions[:len(mentions)-1], ", ") + " or " + mentions[len(mentions)-1]
}

// CheckMusicTextChannel says where music commands work when the channel isn't one of the guild's music text channels.
// Members who may change the settings can use them anywhere.
func (b *Bot) CheckMusicTextChannel(ctx context.Context, guildID snowflake.ID, channelID snowflake.ID, permissions discord.Permissions) error {
	if permissions.Has(discord.PermissionAdministrator) || permissions.Has(discord.PermissionManageGuild) {
		return nil
	}
	settings, err := b.Database.GuildSettings(ctx, int64(guildID))
	if err != nil {
		// The music shouldn't stop working because the settings don't load.
		slog.ErrorContext(ctx, "failed to load guild settings", slog.String("guild_id", guildID.String()), tint.Err(err))
		return nil
	}
	var parentID snowflake.ID
	if channel, ok := b.Discord.Caches.Channel(channelID); ok {
		if thread, ok := channel.(discord.GuildThread); ok && thread.ParentID() != nil {
			parentID = *thread.ParentID()
		}
	}
	if channelAllowed(settings.MusicTextChannelIds, channelID, parentID) {
		return nil
	}
	return playerError(botwire.ErrorForbidden, "Music commands only work in %s", MentionChannels(settings.MusicTextChannelIds))
}

// CheckMusicVoice says where the bot plays when it would join a voice channel that isn't one of the guild's music voice
// channels. It applies to everyone, so the list is where the music is. A channel the bot is in already is fine, so
// changing the list doesn't cut off the music that plays.
func (b *Bot) CheckMusicVoice(ctx context.Context, guildID snowflake.ID, channelID snowflake.ID) error {
	if current := b.voiceChannel(guildID, b.Discord.ApplicationID); current != nil && *current == channelID {
		return nil
	}
	settings, err := b.Database.GuildSettings(ctx, int64(guildID))
	if err != nil {
		slog.ErrorContext(ctx, "failed to load guild settings", slog.String("guild_id", guildID.String()), tint.Err(err))
		return nil
	}
	if channelAllowed(settings.MusicVoiceChannelIds, channelID, 0) {
		return nil
	}
	return playerError(botwire.ErrorForbidden, "I only play music in %s", MentionChannels(settings.MusicVoiceChannelIds))
}
