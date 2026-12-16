package bot

import (
	"context"
	"log/slog"
	"time"

	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"
)

// Once everyone left, the bot pauses and leaves after a while, see aloneWatcher. DJs can turn that timeout off for as long
// as the player exists, so the music goes on with nobody there. The next player starts with the timeout again.

// TimeoutOff is whether the guild's player goes on when everyone leaves.
func (b *Bot) TimeoutOff(guildID snowflake.ID) bool {
	_, off := b.timeoutOff.Load(guildID)
	return off
}

// SetTimeout turns the timeout of the guild's player on or off.
func (b *Bot) SetTimeout(ctx context.Context, guildID snowflake.ID, enabled bool) error {
	if enabled {
		if err := b.Database.ClearTimeoutOff(ctx, int64(guildID)); err != nil {
			return err
		}
		b.timeoutOff.Delete(guildID)
	} else {
		if err := b.Database.SetTimeoutOff(ctx, int64(guildID)); err != nil {
			return err
		}
		b.timeoutOff.Store(guildID, true)
	}
	// Everyone may have left meanwhile, like when a DJ takes a while to approve it.
	b.checkAlone(guildID)
	return nil
}

// loadTimeouts remembers the players that had their timeout off before the bot restarted.
func (b *Bot) loadTimeouts(ctx context.Context) {
	guildIDs, err := b.Database.ListTimeoutOff(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "failed to load the players without a timeout", tint.Err(err))
		return
	}
	for _, id := range guildIDs {
		if guildID := snowflake.ID(id); b.handles(guildID) {
			b.timeoutOff.Store(guildID, true)
		}
	}
}

// dropOldTimeouts forgets the players that ended while the bot was away, so the next ones start with the timeout.
func (b *Bot) dropOldTimeouts() {
	b.timeoutOff.Range(func(key, _ any) bool {
		if guildID := key.(snowflake.ID); b.Lavalink.ExistingPlayer(guildID) == nil {
			b.resetTimeout(guildID)
		}
		return true
	})
}

// resetTimeout turns the timeout back on when the guild's player ends.
func (b *Bot) resetTimeout(guildID snowflake.ID) {
	if _, off := b.timeoutOff.LoadAndDelete(guildID); !off || b.Database == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Database.ClearTimeoutOff(ctx, int64(guildID)); err != nil {
		slog.ErrorContext(ctx, "failed to turn the timeout back on", slog.String("guild_id", guildID.String()), tint.Err(err))
	}
}
