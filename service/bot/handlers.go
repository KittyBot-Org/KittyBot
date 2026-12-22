package bot

import (
	"context"
	"log/slog"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/sponsorblock-plugin"
	"github.com/topi314/tint"
)

func (b *Bot) OnDiscordEvent(event bot.Event) {
	b.onMemberChange(event)
	switch e := event.(type) {
	case *events.VoiceServerUpdate:
		slog.Debug("received voice server update")
		if e.Endpoint == nil {
			return
		}
		b.Lavalink.OnVoiceServerUpdate(context.Background(), e.GuildID, e.Token, *e.Endpoint)
	case *events.GuildVoiceStateUpdate:
		// Anyone joining or leaving can leave the bot alone, or keep it company again.
		b.checkAlone(e.VoiceState.GuildID)
		if e.VoiceState.UserID != b.Discord.ApplicationID {
			// The website's player shows whether its user is in the right voice channel, also before anything plays. A
			// DJ joining or leaving can turn DJ mode on or off too.
			b.PlayerChanged(e.VoiceState.GuildID)
			return
		}
		slog.Debug("received voice state update")
		b.onOwnVoiceState(context.Background(), e.VoiceState.GuildID, e.VoiceState.ChannelID, e.VoiceState.SessionID)
		b.PlayerChanged(e.VoiceState.GuildID)
	case *events.GuildVoiceChannelStatusUpdate:
		status := ""
		if e.Status != nil {
			status = *e.Status
		}
		b.onVoiceStatus(e.EventVoiceChannelStatusUpdate.GuildID, e.ID, status)
	case *events.GuildReady:
		go b.recoverVoice(e.GuildID)
	case *events.GuildAvailable:
		go b.recoverVoice(e.GuildID)
	case *events.GuildJoin:
		go b.recoverVoice(e.GuildID)
	case *events.GuildMemberJoin:
		b.onMemberJoin(e)
	case *events.GuildMemberLeave:
		b.onMemberLeave(e)
	case *events.GuildMemberUpdate:
		b.onMemberUpdate(e)
	case *events.AutoModerationActionExecution:
		go b.onAutoModeration(e)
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
		b.chapters.Delete(e.GuildID())
		b.segments.Delete(e.GuildID())
		b.PlayerChanged(e.GuildID())
		go b.runAutoplay(e.GuildID())

	case *disgolink.PlayerTrackExceptionEvent:
		slog.Error("track exception", tint.Err(e.Exception))
		b.PlayerChanged(e.GuildID)

	case *disgolink.PlayerTrackStartEvent:
		// The state is still the last song's.
		b.moved(e.Player, b.playheads.started(e.GuildID))
		// The same song can play again with other categories. Its segments only load after this.
		b.segments.Delete(e.GuildID)
		b.PlayerChanged(e.GuildID)

	case *disgolink.PlayerTrackEndEvent:
		b.PlayerChanged(e.GuildID)

	case *disgolink.PlayerTrackStuckEvent:
		b.PlayerChanged(e.GuildID)

	case *sponsorblock.ChaptersLoadedEvent:
		b.onChaptersLoaded(e.Player, e.GuildID, e.Chapters)
		b.PlayerChanged(e.GuildID)

	case *sponsorblock.ChaptersLoadFailedEvent:
		b.onChaptersLoadFailed(e.Player, e.GuildID, e.Message)
		b.PlayerChanged(e.GuildID)

	case *sponsorblock.SegmentsLoadedEvent:
		b.onSegmentsLoaded(e.Player, e.GuildID, e.Segments)
		b.PlayerChanged(e.GuildID)

	case *sponsorblock.SegmentSkippedEvent:
		b.onSegmentSkipped(e.Player, e.Segment)
		b.PlayerChanged(e.GuildID)

	case *disgolink.PlayerWebSocketClosedEvent:
		go b.onVoiceClosed(e.GuildID, int(e.Code))
		b.PlayerChanged(e.GuildID)
	}
}
