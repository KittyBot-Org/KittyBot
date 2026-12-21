package backend

import (
	"fmt"
	"strings"

	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/db"
	"github.com/kittybot-org/kittybot/internal/log"
	"github.com/kittybot-org/kittybot/internal/logwebhook"
	"github.com/kittybot-org/kittybot/internal/otel"
	"github.com/kittybot-org/kittybot/internal/votelinks"
)

type Config struct {
	Log      log.Config    `toml:"log"`
	Otel     otel.Config   `toml:"otel"`
	Backend  BackendConfig `toml:"backend"`
	Discord  DiscordConfig `toml:"discord"`
	Database db.Config     `toml:"database"`
	Links    LinksConfig   `toml:"links"`
	Votes    VotesConfig   `toml:"votes"`
	// LogWebhook gets a message for every vote.
	LogWebhook logwebhook.Config `toml:"log_webhook"`
}

func (c Config) String() string {
	return fmt.Sprintf("\n Log: %v\n Otel: %s\n Backend: %s\n Discord: %s\n Database: %s\n Links: %s\n Votes: %s\n LogWebhook: %s\n",
		c.Log,
		c.Otel,
		c.Backend,
		c.Discord,
		c.Database,
		c.Links,
		c.Votes,
		c.LogWebhook,
	)
}

type BackendConfig struct {
	Host string `toml:"host"`
	Port int    `toml:"port"`
	// PublicURL is where users reach the website, like https://kittybot.de. Discord sends logins back to it.
	PublicURL string         `toml:"public_url"`
	DevIDs    []snowflake.ID `toml:"dev_ids"`
	NATSURL   string         `toml:"nats_url"`
	CacheURL  string         `toml:"cache_url"`
}

func (c BackendConfig) String() string {
	return fmt.Sprintf("\n  Host: %s\n  Port: %d\n  PublicURL: %s\n  DevIDs: %v\n  NATSURL: %s\n  CacheURL: %s\n",
		c.Host,
		c.Port,
		c.PublicURL,
		c.DevIDs,
		c.NATSURL,
		c.CacheURL,
	)
}

func (c BackendConfig) Address() string {
	host := c.Host
	if host == "" {
		host = "0.0.0.0"
	}
	port := c.Port
	if port == 0 {
		port = 8080
	}
	return fmt.Sprintf("%s:%d", host, port)
}

type DiscordConfig struct {
	// RestURL is an optional Discord REST proxy, like for the bot and the gateway.
	RestURL string `toml:"rest_url"`
	// Token is the bot token, which the backend reads guilds and posts report messages with.
	Token string `toml:"token"`
	// Secret is the application's OAuth2 client secret, for logging in with Discord.
	Secret string `toml:"secret"`
}

func (c DiscordConfig) String() string {
	return fmt.Sprintf("\n  RestURL: %s\n  Token: %s\n  Secret: %s\n",
		c.RestURL,
		strings.Repeat("*", len(c.Token)),
		strings.Repeat("*", len(c.Secret)),
	)
}

// LinksConfig holds the links the website shows.
type LinksConfig struct {
	SupportInvite string `toml:"support_invite"`
	// BotInviteURL overrides the invite link the backend builds from the application id.
	BotInviteURL string `toml:"bot_invite_url"`
	// VoteURLs are the bot lists' vote pages, the website shows a button for each.
	VoteURLs  []string `toml:"vote_urls"`
	SourceURL string   `toml:"source_url"`
}

func (c LinksConfig) String() string {
	return fmt.Sprintf("\n  SupportInvite: %s\n  BotInviteURL: %s\n  VoteURLs: %v\n  SourceURL: %s\n",
		c.SupportInvite,
		c.BotInviteURL,
		c.Votes(),
		c.SourceURL,
	)
}

// Votes are the vote pages, named after their bot list.
func (c LinksConfig) Votes() []votelinks.Link {
	return votelinks.Parse(c.VoteURLs)
}

type VotesConfig struct {
	// Tokens holds the secret of each bot list's vote webhook, by bot list name like top_gg. top.gg signs its webhooks
	// with it, discordbotlist.com sends it in the Authorization header. Bot lists without one are refused.
	Tokens map[string]string `toml:"tokens"`
}

func (c VotesConfig) String() string {
	names := make([]string, 0, len(c.Tokens))
	for name := range c.Tokens {
		names = append(names, name)
	}
	return fmt.Sprintf("\n  Tokens: %v\n", names)
}
