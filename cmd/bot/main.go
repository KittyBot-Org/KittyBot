package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/commandinfo"
	"github.com/kittybot-org/kittybot/internal/config"
	"github.com/kittybot-org/kittybot/internal/log"
	"github.com/kittybot-org/kittybot/internal/otel"
	"github.com/kittybot-org/kittybot/internal/version"
	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/commands"
)

func main() {
	cfgPath := flag.String("config", "config.toml", "path to config file")
	flag.Parse()

	slog.Info("Bot is starting...", slog.String("config", *cfgPath))

	var cfg bot.Config
	if err := config.Load(*cfgPath, &cfg); err != nil {
		slog.Error("failed to load config", tint.Err(err))
		return
	}

	slog.Info("Config loaded", slog.String("config", cfg.String()))
	log.Setup(cfg.Log)

	shutdown, err := otel.Setup("kittybot-bot", version.Version, cfg.Otel)
	if err != nil {
		slog.Error("failed to setup otel", tint.Err(err))
		return
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := shutdown(ctx); err != nil {
			slog.Error("failed to shutdown otel", tint.Err(err))
		}
	}()

	b, err := bot.New(cfg, version.Version, version.Commit)
	if err != nil {
		slog.Error("failed to create bot", tint.Err(err))
		return
	}
	defer b.Close()

	b.Discord.AddEventListeners(commands.New(b))

	if err = b.Start(commandinfo.Commands); err != nil {
		slog.Error("failed to start bot", tint.Err(err))
		return
	}

	slog.Info("Bot is running. Press CTRL-C to exit.")
	s := make(chan os.Signal, 1)
	signal.Notify(s, syscall.SIGINT, syscall.SIGTERM)
	<-s
}
