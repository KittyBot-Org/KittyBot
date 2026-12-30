package bot

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// The bot shows the playing song as the status of its voice channel, if the guild has that on. Every status it sets starts
// with one of the application's emojis, which tells it from one a person set. Those stay as they are. Older versions
// started the status of a song that is about to play with oldStatusWaiting, and had oldEmojiPrefix in the emojis' names.
const (
	oldStatusWaiting = "⏳"
	oldEmojiPrefix   = "kb_i_"
)

const (
	// voiceStatusDelay collects the changes of one action, like skipping several songs, into one status.
	voiceStatusDelay = time.Second
	// voiceStatusTimeout is how long setting a status may take, and voiceStatusGoodbye how long leaving waits for it.
	voiceStatusTimeout = 10 * time.Second
	voiceStatusGoodbye = 2 * time.Second
	// voiceStatusPause is how long the bot doesn't try again in a channel where it may not set the status.
	voiceStatusPause = 10 * time.Minute
	// maxVoiceStatus is the longest status Discord takes. The client only shows the start anyway.
	maxVoiceStatus = 500
)

type voiceStatuses struct {
	mu     sync.Mutex
	guilds map[snowflake.ID]*voiceStatus
	// foreign are the channels with a status someone else set, by channel.
	foreign map[snowflake.ID]bool
	// refused is until when not to try a channel again, by channel.
	refused map[snowflake.ID]time.Time
}

// voiceStatus is what the bot shows in one guild.
type voiceStatus struct {
	// sending is held while the bot talks to Discord about it, so the statuses arrive in order.
	sending sync.Mutex
	// pending and force belong to voiceStatuses.mu. They say that an update is about to run, and that it has to look at the
	// settings even if the song is the same.
	pending bool
	force   bool

	// channel and text are what is set right now, and wanted what the bot last looked at. They belong to sending.
	channel snowflake.ID
	text    string
	wanted  string
}

func (s *voiceStatuses) get(guildID snowflake.ID) *voiceStatus {
	if s.guilds == nil {
		s.guilds = map[snowflake.ID]*voiceStatus{}
	}
	status := s.guilds[guildID]
	if status == nil {
		status = &voiceStatus{}
		s.guilds[guildID] = status
	}
	return status
}

// blocked is whether to leave the channel's status alone right now.
func (s *voiceStatuses) blocked(channelID snowflake.ID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.foreign[channelID] || time.Now().Before(s.refused[channelID])
}

// refuse stops trying to set the channel's status for a while.
func (s *voiceStatuses) refuse(channelID snowflake.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refused == nil {
		s.refused = map[snowflake.ID]time.Time{}
	}
	now := time.Now()
	for id, until := range s.refused {
		if now.After(until) {
			delete(s.refused, id)
		}
	}
	s.refused[channelID] = now.Add(voiceStatusPause)
}

// isOwnStatus is whether the bot set the status.
func isOwnStatus(status string) bool {
	return ui.StartsWithIcon(status) || strings.HasPrefix(status, oldStatusWaiting) || strings.HasPrefix(strings.TrimPrefix(status, "<"), ":"+oldEmojiPrefix)
}

// songStatus is the status for a song.
func songStatus(track *lavalink.Track, paused bool, waiting bool) string {
	if track == nil {
		return ""
	}
	icon := ui.Icon(ui.IconMusic)
	switch {
	case waiting:
		icon = ui.Icon(ui.IconHourglass)
	case paused:
		icon = ui.Icon(ui.IconPause)
	}
	text := track.Info.Title
	// Many videos have the artist in their title already.
	if author := track.Info.Author; author != "" && author != "Unknown Author" && !strings.Contains(strings.ToLower(text), strings.ToLower(author)) {
		text += " · " + author
	}
	return ui.Trim(icon+" "+text, maxVoiceStatus)
}

// VoiceStatusChanged shows or clears the status after the guild's setting changed.
func (b *Bot) VoiceStatusChanged(guildID snowflake.ID) {
	if b.Lavalink.ExistingPlayer(guildID) != nil {
		b.updateVoiceStatus(guildID, true)
	}
}

// updateVoiceStatus shows soon what the guild's player does. With force it also looks at the settings when the song is
// still the same.
func (b *Bot) updateVoiceStatus(guildID snowflake.ID, force bool) {
	s := &b.voiceStatuses
	s.mu.Lock()
	status := s.get(guildID)
	status.force = status.force || force
	if status.pending {
		s.mu.Unlock()
		return
	}
	status.pending = true
	s.mu.Unlock()

	time.AfterFunc(voiceStatusDelay, func() {
		status.sending.Lock()
		defer status.sending.Unlock()
		s.mu.Lock()
		status.pending = false
		force := status.force
		status.force = false
		current := s.guilds[guildID] == status
		s.mu.Unlock()
		if current {
			b.syncVoiceStatus(guildID, status, force)
		}
	})
}

// syncVoiceStatus sets the status to what the player does. The caller holds status.sending.
func (b *Bot) syncVoiceStatus(guildID snowflake.ID, status *voiceStatus, force bool) {
	player := b.Lavalink.ExistingPlayer(guildID)
	channelID := b.voiceChannel(guildID, b.Discord.ApplicationID)
	if player == nil || channelID == nil {
		return
	}
	wanted := songStatus(player.Track, player.Paused, b.Waiting(guildID))
	if !force && wanted == status.wanted && *channelID == status.channel {
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, voiceStatusTimeout)
	defer cancel()

	if status.channel != 0 && status.channel != *channelID && status.text != "" {
		// The bot was moved. It may not be allowed to change the old channel from outside.
		_ = b.sendVoiceStatus(ctx, status.channel, "")
		status.text = ""
	}
	status.channel, status.wanted = *channelID, wanted

	text := wanted
	if text != "" {
		enabled, err := b.voiceStatusEnabled(ctx, guildID)
		if err != nil {
			slog.ErrorContext(ctx, "failed to load settings for the voice status", slog.String("guild_id", guildID.String()), tint.Err(err))
			return
		}
		if !enabled {
			text = ""
		}
	}
	if text == status.text || b.voiceStatuses.blocked(*channelID) {
		return
	}
	if err := b.sendVoiceStatus(ctx, *channelID, text); err != nil {
		if isForbidden(err) {
			b.voiceStatuses.refuse(*channelID)
			slog.DebugContext(ctx, "may not set the voice status", slog.String("channel_id", channelID.String()))
			return
		}
		slog.WarnContext(ctx, "failed to set the voice status", slog.String("channel_id", channelID.String()), tint.Err(err))
		return
	}
	status.text = text
}

// voiceStatusEnabled is the guild's setting.
func (b *Bot) voiceStatusEnabled(ctx context.Context, guildID snowflake.ID) (bool, error) {
	if b.showsStatus != nil {
		return b.showsStatus(), nil
	}
	if b.Database == nil {
		return false, nil
	}
	settings, err := b.Database.GuildSettings(ctx, int64(guildID))
	return settings.VoiceStatusEnabled, err
}

// clearVoiceStatus removes the bot's status when the player ends. While the bot is still in the channel it waits a
// moment for that, since it needs more permissions once it left.
func (b *Bot) clearVoiceStatus(guildID snowflake.ID) {
	s := &b.voiceStatuses
	s.mu.Lock()
	status := s.guilds[guildID]
	delete(s.guilds, guildID)
	s.mu.Unlock()
	if status == nil {
		return
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		status.sending.Lock()
		defer status.sending.Unlock()
		if status.text == "" || s.blocked(status.channel) {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), voiceStatusTimeout)
		defer cancel()
		if err := b.sendVoiceStatus(ctx, status.channel, ""); err != nil && !isForbidden(err) {
			slog.WarnContext(ctx, "failed to clear the voice status", slog.String("channel_id", status.channel.String()), tint.Err(err))
		}
	}()
	if b.voiceChannel(guildID, b.Discord.ApplicationID) == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(voiceStatusGoodbye):
	}
}

// onVoiceStatus notices when someone sets a status themselves, and when they clear it again.
func (b *Bot) onVoiceStatus(guildID snowflake.ID, channelID snowflake.ID, text string) {
	s := &b.voiceStatuses
	foreign := text != "" && !isOwnStatus(text)
	s.mu.Lock()
	was := s.foreign[channelID]
	if foreign {
		if s.foreign == nil {
			s.foreign = map[snowflake.ID]bool{}
		}
		s.foreign[channelID] = true
	} else {
		delete(s.foreign, channelID)
	}
	status := s.guilds[guildID]
	s.mu.Unlock()

	if status == nil || foreign == was {
		return
	}
	go func() {
		status.sending.Lock()
		ours := status.channel == channelID
		if ours {
			// Whatever the bot showed there is gone.
			status.text = ""
		}
		status.sending.Unlock()
		if ours && !foreign {
			b.updateVoiceStatus(guildID, true)
		}
	}()
}

func (b *Bot) sendVoiceStatus(ctx context.Context, channelID snowflake.ID, text string) error {
	return b.Discord.Rest.SetVoiceChannelStatus(channelID, discord.VoiceChannelStatusUpdate{Status: text}, rest.WithCtx(ctx))
}

func isForbidden(err error) bool {
	var restErr *rest.Error
	return errors.As(err, &restErr) && restErr.Response != nil && restErr.Response.StatusCode == http.StatusForbidden
}
