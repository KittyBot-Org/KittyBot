package bot

import (
	"context"
	"log/slog"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/topi314/tint"
)

func (b *Bot) OnDiscordEvent(event bot.Event) {
	switch e := event.(type) {
	case *events.VoiceServerUpdate:
		slog.Debug("received voice server update")
		if e.Endpoint == nil {
			return
		}
		b.Lavalink.OnVoiceServerUpdate(context.Background(), e.GuildID, e.Token, *e.Endpoint)
	case *events.GuildVoiceStateUpdate:
		if e.VoiceState.UserID != b.Discord.ApplicationID {
			return
		}
		slog.Debug("received voice state update")
		b.Lavalink.OnVoiceStateUpdate(context.Background(), e.VoiceState.GuildID, e.VoiceState.ChannelID, e.VoiceState.SessionID)
	case *events.GuildMemberJoin:
		b.onMemberJoin(e)
	case *events.GuildMemberLeave:
		b.onMemberLeave(e)
	case *events.GuildMemberUpdate:
		b.onMemberUpdate(e)
	}
}

func (b *Bot) OnLavalinkEvent(event disgolink.Event) {
	switch e := event.(type) {
	case *disgolink.ReadyEvent:
		// Not in a goroutine: disgolink reads the node's next message only after this returns,
		// so the players are back before their resumed events arrive, which disgolink drops for unknown players.
		b.onLavalinkReady(e)

	case lavaqueue.QueueEndEvent:
		slog.Info("queue end", slog.String("guild", e.GuildID().String()))

	case *disgolink.PlayerTrackExceptionEvent:
		slog.Error("track exception", tint.Err(e.Exception))

	case *disgolink.PlayerTrackStartEvent, *disgolink.PlayerTrackStuckEvent:
	}
}
