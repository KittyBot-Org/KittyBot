package gateway

import (
	"fmt"
	"strings"

	"github.com/kittybot-org/kittybot/internal/log"
	"github.com/kittybot-org/kittybot/internal/logwebhook"
	"github.com/kittybot-org/kittybot/internal/otel"
	"github.com/kittybot-org/kittybot/internal/shards"
)

type Config struct {
	Log     log.Config    `toml:"log"`
	Otel    otel.Config   `toml:"otel"`
	Gateway GatewayConfig `toml:"gateway"`
	// LogWebhook gets a message when a shard is ready or offline and when KittyBot joins or leaves a guild.
	LogWebhook logwebhook.Config `toml:"log_webhook"`
}

func (c Config) String() string {
	return fmt.Sprintf("\n Log: %v\n Otel: %s\n Gateway: %s\n LogWebhook: %s\n",
		c.Log,
		c.Otel,
		c.Gateway,
		c.LogWebhook,
	)
}

type GatewayConfig struct {
	GatewayURL string `toml:"gateway_url"`
	RestURL    string `toml:"rest_url"`
	Token      string `toml:"token"`
	NATSURL    string `toml:"nats_url"`
	Host       string `toml:"host"`
	Port       int    `toml:"port"`
	// Shards are the shards this gateway opens. With several gateways, every shard needs exactly one.
	Shards shards.Set `toml:"shards"`
	// ShardCount is how many shards to split the guilds into. 0 is what Discord recommends, which grows with the bot, so
	// set it when several gateways or bots share the shards.
	ShardCount int `toml:"shard_count"`
	// PrivilegedIntents requests the Server Members intent, which must be enabled in the Developer Portal.
	PrivilegedIntents bool `toml:"privileged_intents"`
}

func (c GatewayConfig) String() string {
	return fmt.Sprintf("\n  GatewayURL: %s\n  RestURL: %s\n  Token: %s\n  NATSURL: %s\n  Host: %s\n  Port: %d\n  Shards: %s\n  ShardCount: %d\n  PrivilegedIntents: %t\n",
		c.GatewayURL,
		c.RestURL,
		strings.Repeat("*", len(c.Token)),
		c.NATSURL,
		c.Host,
		c.Port,
		c.Shards,
		c.ShardCount,
		c.PrivilegedIntents,
	)
}

func (c GatewayConfig) Address() string {
	host := c.Host
	if host == "" {
		host = "0.0.0.0"
	}
	port := c.Port
	if port == 0 {
		port = 8081
	}
	return fmt.Sprintf("%s:%d", host, port)
}
