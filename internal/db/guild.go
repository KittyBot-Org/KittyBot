package db

import (
	"context"
	"fmt"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

// GuildSettings returns the guild's settings, storing the defaults first for a guild that never saved any.
func (d *DB) GuildSettings(ctx context.Context, guildID int64) (dbsqlc.Guild, error) {
	if err := d.EnsureGuild(ctx, guildID); err != nil {
		return dbsqlc.Guild{}, err
	}
	return d.GetGuild(ctx, guildID)
}

func (d *DB) SetGuildColumn(ctx context.Context, guildID int64, column string, value any) error {
	if err := d.EnsureGuild(ctx, guildID); err != nil {
		return err
	}
	settings, err := d.GetGuild(ctx, guildID)
	if err != nil {
		return err
	}
	switch column {
	case "announcement_channel_id":
		settings.AnnouncementChannelID, err = int64Value(value)
	case "join_message":
		settings.JoinMessage, err = stringValue(value)
	case "join_messages_enabled":
		settings.JoinMessagesEnabled, err = boolValue(value)
	case "leave_message":
		settings.LeaveMessage, err = stringValue(value)
	case "leave_messages_enabled":
		settings.LeaveMessagesEnabled, err = boolValue(value)
	case "dj_role_id":
		settings.DjRoleID, err = int64Value(value)
	case "role_saver_enabled":
		settings.RoleSaverEnabled, err = boolValue(value)
	case "moderation_log_channel_id":
		settings.ModerationLogChannelID, err = int64Value(value)
	case "dj_mode_enabled":
		settings.DjModeEnabled, err = boolValue(value)
	case "voice_status_enabled":
		settings.VoiceStatusEnabled, err = boolValue(value)
	case "autoplay_enabled":
		settings.AutoplayEnabled, err = boolValue(value)
	case "votes_enabled":
		settings.VotesEnabled, err = boolValue(value)
	case "music_text_channel_ids":
		settings.MusicTextChannelIds, err = sliceValue[int64](value)
	case "music_voice_channel_ids":
		settings.MusicVoiceChannelIds, err = sliceValue[int64](value)
	case "sponsorblock_categories":
		settings.SponsorblockCategories, err = sliceValue[string](value)
	default:
		return fmt.Errorf("unknown guild column %s", column)
	}
	if err != nil {
		return err
	}
	return d.UpdateGuild(ctx, dbsqlc.UpdateGuildParams{
		ID:                     settings.ID,
		AnnouncementChannelID:  settings.AnnouncementChannelID,
		JoinMessage:            settings.JoinMessage,
		JoinMessagesEnabled:    settings.JoinMessagesEnabled,
		LeaveMessage:           settings.LeaveMessage,
		LeaveMessagesEnabled:   settings.LeaveMessagesEnabled,
		DjRoleID:               settings.DjRoleID,
		RoleSaverEnabled:       settings.RoleSaverEnabled,
		ModerationLogChannelID: settings.ModerationLogChannelID,
		DjModeEnabled:          settings.DjModeEnabled,
		VoiceStatusEnabled:     settings.VoiceStatusEnabled,
		AutoplayEnabled:        settings.AutoplayEnabled,
		VotesEnabled:           settings.VotesEnabled,
		MusicTextChannelIds:    settings.MusicTextChannelIds,
		MusicVoiceChannelIds:   settings.MusicVoiceChannelIds,
		SponsorblockCategories: settings.SponsorblockCategories,
	})
}

func (d *DB) ReplaceMemberRoles(ctx context.Context, guildID int64, userID int64, roleIDs []int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := d.WithTx(tx)
	if err = q.DeleteMemberRoles(ctx, dbsqlc.DeleteMemberRolesParams{GuildID: guildID, UserID: userID}); err != nil {
		return err
	}
	for _, roleID := range roleIDs {
		if err = q.InsertMemberRole(ctx, dbsqlc.InsertMemberRoleParams{
			GuildID: guildID,
			UserID:  userID,
			RoleID:  roleID,
		}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func int64Value(value any) (int64, error) {
	number, ok := value.(int64)
	if !ok {
		return 0, fmt.Errorf("expected int64, got %T", value)
	}
	return number, nil
}

func stringValue(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("expected string, got %T", value)
	}
	return text, nil
}

// sliceValue is a list setting. A nil list is stored as an empty one, since the columns are NOT NULL.
func sliceValue[T any](value any) ([]T, error) {
	list, ok := value.([]T)
	if !ok {
		return nil, fmt.Errorf("expected %T, got %T", list, value)
	}
	if list == nil {
		list = []T{}
	}
	return list, nil
}

func boolValue(value any) (bool, error) {
	enabled, ok := value.(bool)
	if !ok {
		return false, fmt.Errorf("expected bool, got %T", value)
	}
	return enabled, nil
}
