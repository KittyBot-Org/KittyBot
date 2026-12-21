package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/otel"
)

// commandUpload is how one bot list takes the bot's commands, which it shows on the bot's page.
type commandUpload struct {
	name   string
	method string
	url    func(applicationID snowflake.ID) string
	// auth is the Authorization header for the bot list's API token.
	auth  func(token string) string
	token func(c BotListsConfig) string
}

var commandUploads = []commandUpload{
	{
		// https://docs.top.gg/api/v1/projects: a project token only works with @me.
		name:   "top_gg",
		method: http.MethodPut,
		url:    func(snowflake.ID) string { return "https://top.gg/api/v1/projects/@me/commands" },
		auth:   func(token string) string { return "Bearer " + token },
		token:  func(c BotListsConfig) string { return c.TopGG },
	},
	{
		// https://docs.discordbotlist.com/commands-list
		name:   "discord_bot_list_com",
		method: http.MethodPost,
		url: func(applicationID snowflake.ID) string {
			return "https://discordbotlist.com/api/v1/bots/" + applicationID.String() + "/commands"
		},
		auth:  func(token string) string { return "Bot " + token },
		token: func(c BotListsConfig) string { return c.DiscordBotListCom },
	},
}

// uploadCommands sends the commands to the bot lists that have an API token in the config, so their pages list them.
// A bot list that refuses them only gets logged.
func uploadCommands(ctx context.Context, client *http.Client, cfg BotListsConfig, applicationID snowflake.ID, commands []discord.ApplicationCommandCreate) {
	body, err := json.Marshal(commands)
	if err != nil {
		slog.ErrorContext(ctx, "failed to encode commands for the bot lists", tint.Err(err))
		return
	}
	for _, upload := range commandUploads {
		token := upload.token(cfg)
		if token == "" {
			continue
		}
		if err = upload.send(ctx, client, upload.url(applicationID), token, body); err != nil {
			slog.ErrorContext(ctx, "failed to upload commands to a bot list", slog.String("botlist", upload.name), tint.Err(err))
			continue
		}
		slog.InfoContext(ctx, "uploaded commands to a bot list", slog.String("botlist", upload.name), slog.Int("commands", len(commands)))
	}
}

func (u commandUpload) send(ctx context.Context, client *http.Client, url string, token string, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, u.method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", u.auth(token))
	r.Header.Set("Content-Type", "application/json")
	rs, err := client.Do(r)
	if err != nil {
		return err
	}
	defer rs.Body.Close()
	if rs.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(rs.Body, 1024))
		return fmt.Errorf("%s: %s", rs.Status, bytes.TrimSpace(message))
	}
	return nil
}

// uploadCommandsToBotLists sends the commands to the bot lists in the background, see uploadCommands.
func (b *Bot) uploadCommandsToBotLists(commands []discord.ApplicationCommandCreate) {
	client := &http.Client{Transport: otel.Transport(nil)}
	go uploadCommands(b.ctx, client, b.Config.BotLists, b.Discord.ApplicationID, commands)
}
