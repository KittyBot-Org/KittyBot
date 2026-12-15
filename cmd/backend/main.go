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

	"github.com/kittybot-org/kittybot/internal/config"
	"github.com/kittybot-org/kittybot/internal/log"
	"github.com/kittybot-org/kittybot/internal/otel"
	"github.com/kittybot-org/kittybot/internal/version"
	"github.com/kittybot-org/kittybot/service/backend"
)

func main() {
	cfgPath := flag.String("config", "config.backend.toml", "path to config file")
	flag.Parse()

	slog.Info("Backend is starting...", slog.String("config", *cfgPath))

	var cfg backend.Config
	if err := config.Load(*cfgPath, &cfg); err != nil {
		slog.Error("failed to load config", tint.Err(err))
		return
	}

	slog.Info("Config loaded", slog.String("config", cfg.String()))
	log.Setup(cfg.Log)

	shutdown, err := otel.Setup("kittybot-backend", version.Version, cfg.Otel)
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

	s, err := backend.New(cfg, version.Version, version.Commit)
	if err != nil {
		slog.Error("failed to create backend", tint.Err(err))
		return
	}
	defer s.Close()

	if err = s.Start(); err != nil {
		slog.Error("failed to start backend", tint.Err(err))
		return
	}

	slog.Info("Backend is running. Press CTRL-C to exit.")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
}
