package gateway

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/logwebhook"
)

// offlineColor marks a shard that went offline.
const offlineColor = 0xd43535

// eventLog posts the shards' ups and downs and the guilds KittyBot joins and leaves to the log webhook.
type eventLog struct {
	log interface{ Log(logwebhook.Event) }
	// close posts what is left when the gateway stops.
	close func(ctx context.Context)
	// mu guards loading.
	mu sync.Mutex
	// loading are the guilds each shard's READY listed. Their GUILD_CREATE is the shard loading them, not a join.
	loading map[int]map[snowflake.ID]struct{}
}

// logEvent looks at an event before the cache has it, which tells a join from a guild coming back.
func (g *Gateway) logEvent(shardID int, event gateway.EventData) {
	l := g.eventLog
	if l == nil || l.log == nil {
		return
	}
	switch e := event.(type) {
	case gateway.EventReady:
		guilds := make(map[snowflake.ID]struct{}, len(e.Guilds))
		for _, guild := range e.Guilds {
			guilds[guild.ID] = struct{}{}
		}
		l.mu.Lock()
		l.loading[shardID] = guilds
		l.mu.Unlock()
		l.log.Log(logwebhook.Event{
			Title:       "Shard ready",
			Description: fmt.Sprintf("Shard `%d` is ready with `%d` guilds", shardID, len(e.Guilds)),
		})

	case gateway.EventGuildCreate:
		l.mu.Lock()
		_, loading := l.loading[shardID][e.ID]
		delete(l.loading[shardID], e.ID)
		l.mu.Unlock()
		if _, known := g.cache.Guild(e.ID); loading || known {
			return
		}
		guild := e.GatewayGuild
		// The cache doesn't have the new guild yet.
		count := g.cache.GuildsLen() + 1
		go g.logGuildJoin(guild, count)

	case gateway.EventGuildDelete:
		// An unavailable guild is an outage, KittyBot is still in it.
		if e.Unavailable {
			return
		}
		name := "unknown"
		if guild, ok := g.cache.Guild(e.ID); ok {
			name = guild.Name
		}
		count := max(g.cache.GuildsLen()-1, 0)
		l.log.Log(logwebhook.Event{
			Title:       "Guild leave",
			Description: fmt.Sprintf("Left **%s** (`%s`)", logwebhook.Escape(name), e.ID),
			Fields:      []discord.EmbedField{g.guildCountField(count)},
			Color:       offlineColor,
		})
	}
}

func (g *Gateway) logGuildJoin(guild discord.GatewayGuild, count int) {
	owner := fmt.Sprintf("<@%s> (`%s`)", guild.OwnerID, guild.OwnerID)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Tests have no rest client.
	if g.rest != nil {
		if user, err := g.rest.GetUser(guild.OwnerID, rest.WithCtx(ctx)); err == nil {
			owner = fmt.Sprintf("**%s** (`%s`)", logwebhook.Escape(user.Username), guild.OwnerID)
		}
	}
	var icon string
	if url := guild.IconURL(); url != nil {
		icon = *url
	}
	inline := true
	g.eventLog.log.Log(logwebhook.Event{
		Title:       "Guild join",
		Description: fmt.Sprintf("Joined **%s** (`%s`)", logwebhook.Escape(guild.Name), guild.ID),
		Fields: []discord.EmbedField{
			{Name: "Owner", Value: owner},
			{Name: "Members", Value: strconv.Itoa(guild.MemberCount), Inline: &inline},
			g.guildCountField(count),
		},
		Thumbnail: icon,
	})
}

// guildCountField says how many guilds KittyBot is in, or with several gateways how many this one has.
func (g *Gateway) guildCountField(count int) discord.EmbedField {
	inline := true
	name := "Guilds"
	if !g.Config.Gateway.Shards.All() {
		name = "Guilds on these shards"
	}
	return discord.EmbedField{Name: name, Value: strconv.Itoa(count), Inline: &inline}
}

// logShardClosed posts that a shard gave up reconnecting.
func (g *Gateway) logShardClosed(shardID int, err error) {
	if g.eventLog == nil {
		return
	}
	description := fmt.Sprintf("Shard `%d` closed and can't reconnect", shardID)
	if err != nil {
		description += fmt.Sprintf(":\n```\n%s\n```", err)
	}
	g.eventLog.log.Log(logwebhook.Event{
		Title:       "Shard offline",
		Description: description,
		Color:       offlineColor,
	})
}
