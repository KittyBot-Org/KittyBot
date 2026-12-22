package gateway

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/disgoorg/disgo/cache"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/snowflake/v2"
)

// Cache is the gateway's memory of the Discord objects the bots read.
type Cache struct {
	cache.Caches
}

func NewCache() *Cache {
	return &Cache{
		Caches: cache.New(cache.WithCaches(
			cache.FlagGuilds,
			cache.FlagChannels,
			cache.FlagRoles,
			cache.FlagMembers,
			cache.FlagVoiceStates,
		)),
	}
}

// decodeEvent decodes the events that Handle and logEvent look at. It returns nil for all others, which are only passed on.
func decodeEvent(eventType gateway.EventType, data jsontext.Value) (gateway.EventData, error) {
	switch eventType {
	case gateway.EventTypeReady:
		return decode[gateway.EventReady](data)
	case gateway.EventTypeGuildCreate:
		return decode[gateway.EventGuildCreate](data)
	case gateway.EventTypeGuildUpdate:
		return decode[gateway.EventGuildUpdate](data)
	case gateway.EventTypeGuildDelete:
		return decode[gateway.EventGuildDelete](data)
	case gateway.EventTypeChannelCreate:
		return decode[gateway.EventChannelCreate](data)
	case gateway.EventTypeChannelUpdate:
		return decode[gateway.EventChannelUpdate](data)
	case gateway.EventTypeChannelDelete:
		return decode[gateway.EventChannelDelete](data)
	case gateway.EventTypeGuildRoleCreate:
		return decode[gateway.EventGuildRoleCreate](data)
	case gateway.EventTypeGuildRoleUpdate:
		return decode[gateway.EventGuildRoleUpdate](data)
	case gateway.EventTypeGuildRoleDelete:
		return decode[gateway.EventGuildRoleDelete](data)
	case gateway.EventTypeGuildMemberAdd:
		return decode[gateway.EventGuildMemberAdd](data)
	case gateway.EventTypeGuildMemberUpdate:
		return decode[gateway.EventGuildMemberUpdate](data)
	case gateway.EventTypeInteractionCreate:
		return decode[gateway.EventInteractionCreate](data)
	case gateway.EventTypeGuildMemberRemove:
		return decode[gateway.EventGuildMemberRemove](data)
	case gateway.EventTypeVoiceStateUpdate:
		return decode[gateway.EventVoiceStateUpdate](data)
	}
	return nil, nil
}

func decode[T gateway.EventData](data jsontext.Value) (gateway.EventData, error) {
	var event T
	err := json.Unmarshal(data, &event)
	return event, err
}

func (c *Cache) Handle(event gateway.EventData) {
	switch e := event.(type) {
	case gateway.EventReady:
		c.SetSelfUser(e.User)
	case gateway.EventGuildCreate:
		c.guildCreate(e)
	case gateway.EventGuildUpdate:
		c.guildUpdate(e.Guild)
	case gateway.EventGuildDelete:
		if !e.Unavailable {
			c.removeGuild(e.ID)
		}
	case gateway.EventChannelCreate:
		c.AddChannel(discord.ApplyGuildIDToChannel(e.GuildChannel, e.GuildID()))
	case gateway.EventChannelUpdate:
		c.AddChannel(discord.ApplyGuildIDToChannel(e.GuildChannel, e.GuildID()))
	case gateway.EventChannelDelete:
		c.RemoveChannel(e.ID())
	case gateway.EventGuildRoleCreate:
		c.AddRole(e.Role)
	case gateway.EventGuildRoleUpdate:
		c.AddRole(e.Role)
	case gateway.EventGuildRoleDelete:
		c.RemoveRole(e.GuildID, e.RoleID)
	case gateway.EventGuildMemberAdd:
		c.AddMember(e.Member)
	case gateway.EventGuildMemberUpdate:
		c.AddMember(e.Member)
	case gateway.EventInteractionCreate:
		// Every command and button comes with the member's current roles. Only those someone asked about are kept.
		if member, guildID := e.Member(), e.GuildID(); member != nil && guildID != nil {
			if _, known := c.Member(*guildID, member.User.ID); known {
				current := member.Member
				current.GuildID = *guildID
				c.AddMember(current)
			}
		}
	case gateway.EventGuildMemberRemove:
		c.RemoveMember(e.GuildID, e.User.ID)
	case gateway.EventVoiceStateUpdate:
		if e.ChannelID == nil {
			c.RemoveVoiceState(e.GuildID, e.UserID)
		} else {
			c.AddVoiceState(e.VoiceState)
		}
		c.AddMember(e.Member)
	}
}

func (c *Cache) guildCreate(e gateway.EventGuildCreate) {
	c.AddGuild(e.CacheGuild)
	c.RemoveChannelsByGuildID(e.ID)
	c.RemoveRolesByGuildID(e.ID)
	c.RemoveMembersByGuildID(e.ID)
	c.RemoveVoiceStatesByGuildID(e.ID)

	for _, channel := range e.Channels {
		c.AddChannel(discord.ApplyGuildIDToChannel(channel, e.ID))
	}
	for _, thread := range e.Threads {
		c.AddChannel(discord.ApplyGuildIDToThread(thread, e.ID))
	}
	for _, role := range e.Roles {
		role.GuildID = e.ID
		c.AddRole(role)
	}
	for _, member := range e.Members {
		member.GuildID = e.ID
		c.AddMember(member)
	}
	for _, state := range e.VoiceStates {
		state.GuildID = e.ID
		if state.ChannelID != nil {
			c.AddVoiceState(state)
		}
	}
}

func (c *Cache) guildUpdate(guild discord.Guild) {
	current, _ := c.Guild(guild.ID)
	current.Guild = guild
	c.AddGuild(current)
}

func (c *Cache) removeGuild(guildID snowflake.ID) {
	c.RemoveGuild(guildID)
	c.RemoveChannelsByGuildID(guildID)
	c.RemoveRolesByGuildID(guildID)
	c.RemoveMembersByGuildID(guildID)
	c.RemoveVoiceStatesByGuildID(guildID)
}
