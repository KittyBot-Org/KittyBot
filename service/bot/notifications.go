package bot

import (
	"context"
	"log/slog"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybotgo/service/bot/db/dbsqlc"
	"github.com/kittybot-org/kittybotgo/service/bot/ui"
)

func (b *Bot) scheduleNotifications() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-ticker.C:
			b.sendDueNotifications()
		}
	}
}

func (b *Bot) sendDueNotifications() {
	notifications, err := b.Database.DueNotifications(b.ctx, pgtype.Timestamp{Time: time.Now(), Valid: true})
	if err != nil {
		slog.Error("failed to load notifications", tint.Err(err))
		return
	}
	for _, notification := range notifications {
		userID := snowflake.ID(notification.UserID)
		create := ui.CreateComponents(ui.Container(ui.PrimaryColor,
			discord.NewTextDisplayf(ui.Icon(ui.IconBell)+" **Notification** for %s\n%s", discord.UserMention(userID), notification.Content),
		))
		// Only ping the user the notification is for, not anyone mentioned in its content.
		create.AllowedMentions = &discord.AllowedMentions{Users: []snowflake.ID{userID}}
		_, err := b.Discord.Rest.CreateMessage(snowflake.ID(notification.ChannelID), create)
		if err != nil {
			slog.Error("failed to send notification", tint.Err(err))
		}
		if err := b.Database.DeleteNotification(context.Background(), dbsqlc.DeleteNotificationParams{
			ID:     notification.ID,
			UserID: notification.UserID,
		}); err != nil {
			slog.Error("failed to delete notification", tint.Err(err))
		}
	}
}
