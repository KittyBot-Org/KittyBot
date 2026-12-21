package bot

import (
	"fmt"
	"strings"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/db"
	"github.com/kittybot-org/kittybot/internal/log"
	"github.com/kittybot-org/kittybot/internal/otel"
	"github.com/kittybot-org/kittybot/internal/shards"
	"github.com/kittybot-org/kittybot/internal/votelinks"
)

type Config struct {
	Log      log.Config  `toml:"log"`
	Otel     otel.Config `toml:"otel"`
	Bot      BotConfig   `toml:"bot"`
	Database db.Config   `toml:"database"`
	Links    LinksConfig `toml:"links"`
	// BotLists are the API tokens of the bot lists the bot posts its server count and commands to.
	BotLists BotListsConfig `toml:"bot_lists"`
	// LavalinkNodes play the music.
	LavalinkNodes Nodes `toml:"lavalink_nodes"`
}

func (c Config) String() string {
	return fmt.Sprintf("\n Log: %v\n Otel: %s\n Bot: %s\n Database: %s\n Links: %s\n BotLists: %s\n LavalinkNodes: %s\n",
		c.Log,
		c.Otel,
		c.Bot,
		c.Database,
		c.Links,
		c.BotLists,
		c.LavalinkNodes,
	)
}

type BotConfig struct {
	// Shards are the shards this bot handles, like "0-3, 7", all of them by default. ShardCount is how many there are
	// in total, which has to be the gateway's. It is only needed when the bot doesn't handle all of them.
	Shards       shards.Set     `toml:"shards"`
	ShardCount   int            `toml:"shard_count"`
	SyncCommands bool           `toml:"sync_commands"`
	GuildIDs     []snowflake.ID `toml:"guild_ids"`
	RestURL      string         `toml:"rest_url"`
	Token        string         `toml:"token"`
	NATSURL      string         `toml:"nats_url"`
	CacheURL     string         `toml:"cache_url"`
}

func (c BotConfig) String() string {
	return fmt.Sprintf("\n  Shards: %s\n  ShardCount: %d\n  SyncCommands: %t\n  GuildIDs: %v\n  RestURL: %s\n  Token: %s\n  NATSURL: %s\n  CacheURL: %s\n",
		c.Shards,
		c.ShardCount,
		c.SyncCommands,
		c.GuildIDs,
		c.RestURL,
		strings.Repeat("*", len(c.Token)),
		c.NATSURL,
		c.CacheURL,
	)
}

// LinksConfig holds the links the commands send.
type LinksConfig struct {
	// WebsiteURL is where the website runs, which /about links to.
	WebsiteURL    string `toml:"website_url"`
	SupportInvite string `toml:"support_invite"`
	PrivacyURL    string `toml:"privacy_url"`
	// VoteURLs are the bot lists' vote pages, /about shows a button for each.
	VoteURLs []string `toml:"vote_urls"`
	// GobinURL is the gobin server /hastebin uploads to, https://xgob.in when empty.
	GobinURL string `toml:"gobin_url"`
}

func (c LinksConfig) String() string {
	return fmt.Sprintf("\n  WebsiteURL: %s\n  SupportInvite: %s\n  PrivacyURL: %s\n  VoteURLs: %v\n  GobinURL: %s\n",
		c.WebsiteURL,
		c.SupportInvite,
		c.PrivacyURL,
		c.Votes(),
		c.GobinURL,
	)
}

// BotListsConfig holds the API tokens of the bot lists. The bot with the first shard posts the server count to each bot
// list with a token, and uploads the commands when it registers them with Discord, so the bot's page there shows them.
type BotListsConfig struct {
	// TopGG is the project's API token from Integrations & API on top.gg.
	TopGG string `toml:"top_gg"`
	// DiscordBotListCom is the bot's API token on discordbotlist.com.
	DiscordBotListCom string `toml:"discord_bot_list_com"`
}

func (c BotListsConfig) String() string {
	return fmt.Sprintf("\n  TopGG: %s\n  DiscordBotListCom: %s\n",
		strings.Repeat("*", len(c.TopGG)),
		strings.Repeat("*", len(c.DiscordBotListCom)),
	)
}

// Votes are the vote pages, named after their bot list.
func (c LinksConfig) Votes() []votelinks.Link {
	return votelinks.Parse(c.VoteURLs)
}

type NodeConfig struct {
	Name     string `toml:"name"`
	Address  string `toml:"address"`
	Password string `toml:"password"`
	Secure   bool   `toml:"secure"`
}

func (n NodeConfig) String() string {
	return fmt.Sprintf("\n  Name: %s\n  Address: %s\n  Password: %s\n  Secure: %t\n",
		n.Name,
		n.Address,
		strings.Repeat("*", len(n.Password)),
		n.Secure,
	)
}

func (n NodeConfig) ToLavalink(sessionID string) disgolink.NodeConfig {
	return disgolink.NodeConfig{
		Name:      n.Name,
		Address:   n.Address,
		Password:  n.Password,
		Secure:    n.Secure,
		SessionID: sessionID,
	}
}

type Nodes []NodeConfig

func (n Nodes) String() string {
	var s string
	for _, node := range n {
		s += node.String()
	}
	return s
}
