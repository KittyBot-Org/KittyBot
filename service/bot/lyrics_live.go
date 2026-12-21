package bot

import (
	"context"
	"log/slog"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

// Live lyrics keep a lyrics reply in Discord on the line being sung, like the website's player does. The reply is
// edited through its interaction, which Discord allows for 15 minutes after the command.

// liveLyricsAge is how long a reply follows the song, a minute short of when Discord stops allowing edits, so there's
// time left to show the full lyrics again.
const liveLyricsAge = 14 * time.Minute

// liveLyricsEvery is the least time between two edits of a reply. Discord limits how often a reply can be edited.
const liveLyricsEvery = 2 * time.Second

// liveLyricsTick is how often the player's position is looked at.
const liveLyricsTick = 250 * time.Millisecond

// liveLyricsLead shows a line a little before it is sung: the edit takes a moment to reach Discord, and reading
// along is easier a little ahead.
const liveLyricsLead = 500 * time.Millisecond

// liveLyricsKey is whose reply follows which guild's song. Everyone follows one reply per guild.
type liveLyricsKey struct {
	guildID snowflake.ID
	userID  snowflake.ID
}

type liveLyrics struct {
	stop context.CancelFunc
}

// LyricsLine is the index of the line of lines sung at position, in milliseconds: the last one that started, -1
// before the first.
func LyricsLine(lines []botwire.LyricsLine, position int64) int {
	index := -1
	for i, line := range lines {
		if line.Start > position {
			break
		}
		index = i
	}
	return index
}

// LiveLyricsLine is the line of lines being sung now, false when the guild's player isn't playing the encoded song.
func (b *Bot) LiveLyricsLine(guildID snowflake.ID, encoded string, lines []botwire.LyricsLine) (int, bool) {
	player := b.Lavalink.ExistingPlayer(guildID)
	if player == nil || player.Track == nil || player.Track.Encoded != encoded || len(lines) == 0 {
		return 0, false
	}
	return LyricsLine(lines, player.Position().Milliseconds()+liveLyricsLead.Milliseconds()), true
}

// FollowLyrics keeps the reply of the interaction with token on the line being sung of the guild's playing song, the
// encoded one. shown is the line the reply shows already; live shows another. When the song or the player ends, or
// Discord is about to stop allowing edits, the reply shows still, the full lyrics, instead.
// A newer reply of the same user in the guild stops the older one.
func (b *Bot) FollowLyrics(guildID, userID snowflake.ID, token string, encoded string, lines []botwire.LyricsLine, shown int, live func(line int) discord.MessageUpdate, still discord.MessageUpdate) {
	ctx, cancel := context.WithTimeout(b.ctx, liveLyricsAge)
	key := liveLyricsKey{guildID: guildID, userID: userID}
	entry := &liveLyrics{stop: cancel}
	if old, loaded := b.liveLyrics.Swap(key, entry); loaded {
		old.(*liveLyrics).stop()
	}

	go func() {
		defer cancel()
		defer b.liveLyrics.CompareAndDelete(key, entry)

		edited := time.Now()
		ticker := time.NewTicker(liveLyricsTick)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				b.stillLyrics(guildID, token, still)
				return
			case <-ticker.C:
			}
			line, ok := b.LiveLyricsLine(guildID, encoded, lines)
			if !ok {
				b.stillLyrics(guildID, token, still)
				return
			}
			if line == shown || time.Since(edited) < liveLyricsEvery {
				continue
			}
			if _, err := b.Discord.Rest.UpdateInteractionResponse(b.Discord.ApplicationID, token, live(line), rest.WithCtx(ctx)); err != nil {
				// Stopped while editing, by a newer reply or the time running out.
				if ctx.Err() != nil {
					b.stillLyrics(guildID, token, still)
					return
				}
				// The reply was deleted, or dismissed when only its user could see it.
				if !rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownMessage, rest.JSONErrorCodeUnknownWebhook, rest.JSONErrorCodeInvalidWebhookToken) {
					slog.WarnContext(ctx, "failed to update live lyrics", slog.String("guild_id", guildID.String()), tint.Err(err))
				}
				return
			}
			shown, edited = line, time.Now()
		}
	}()
}

// stillLyrics stops a reply following the song, showing the full lyrics again.
func (b *Bot) stillLyrics(guildID snowflake.ID, token string, still discord.MessageUpdate) {
	// Following ended, maybe with the bot shutting down, so this has a time of its own.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := b.Discord.Rest.UpdateInteractionResponse(b.Discord.ApplicationID, token, still, rest.WithCtx(ctx)); err != nil &&
		!rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownMessage, rest.JSONErrorCodeUnknownWebhook, rest.JSONErrorCodeInvalidWebhookToken) {
		slog.WarnContext(ctx, "failed to show the full lyrics again", slog.String("guild_id", guildID.String()), tint.Err(err))
	}
}
