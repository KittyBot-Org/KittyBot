package cacheclient

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/disgoorg/disgo/cache"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/otel"
)

// Client reads the gateway cache over HTTP. Writes are ignored because the gateway already applied the event.
// With several gateways, each has the guilds of its shards, so it asks the right one or puts their answers together.
type Client struct {
	cache.Caches
	gateways []*source
	http     *http.Client
}

// New takes the addresses of all gateways, separated by commas.
func New(urls string) *Client {
	c := &Client{
		Caches: cache.New(cache.WithCaches(cache.FlagGuilds, cache.FlagChannels, cache.FlagRoles, cache.FlagVoiceStates)),
		http: &http.Client{
			Timeout:   5 * time.Second,
			Transport: otel.Transport(nil),
		},
	}
	for url := range strings.SplitSeq(urls, ",") {
		if url = strings.TrimRight(strings.TrimSpace(url), "/"); url != "" {
			c.gateways = append(c.gateways, &source{base: url})
		}
	}
	return c
}

func (c *Client) SelfUser() (discord.OAuth2User, bool) {
	var user discord.OAuth2User
	if !c.getAny("/api/self", &user) {
		return discord.OAuth2User{}, false
	}
	return user, true
}

func (c *Client) SetSelfUser(discord.OAuth2User) {}

func (c *Client) Guild(guildID snowflake.ID) (discord.CacheGuild, bool) {
	var guild discord.CacheGuild
	if !c.getGuild(guildID, "", &guild) {
		return discord.CacheGuild{}, false
	}
	return guild, true
}

// Guilds streams the guilds from the gateway caches. Each iteration makes new requests.
func (c *Client) Guilds() iter.Seq[discord.CacheGuild] {
	return func(yield func(discord.CacheGuild) bool) {
		for _, gateway := range c.gateways {
			if !c.guildsOf(gateway, yield) {
				return
			}
		}
	}
}

// guildsOf yields one gateway's guilds and returns false when yield wants no more.
func (c *Client) guildsOf(gateway *source, yield func(discord.CacheGuild) bool) bool {
	const path = "/api/guilds"
	response, ok := c.request(gateway, path)
	if !ok {
		return true
	}
	defer closeBody(response)

	decoder := jsontext.NewDecoder(response.Body)
	if _, err := decoder.ReadToken(); err != nil {
		slog.Error("failed to decode cache response", slog.String("path", path), tint.Err(err))
		return true
	}
	for decoder.PeekKind() == '{' {
		var guild discord.CacheGuild
		if err := json.UnmarshalDecode(decoder, &guild); err != nil {
			slog.Error("failed to decode cache response", slog.String("path", path), tint.Err(err))
			return true
		}
		if !yield(guild) {
			return false
		}
	}
	// The closing bracket is missing if the response broke off.
	if _, err := decoder.ReadToken(); err != nil {
		slog.Error("failed to decode cache response", slog.String("path", path), tint.Err(err))
	}
	return true
}

// GuildsLen asks the gateways for their guild counts instead of fetching every guild.
func (c *Client) GuildsLen() int {
	total := 0
	for _, gateway := range c.gateways {
		var body struct {
			Count int `json:"count"`
		}
		if c.get(gateway, "/api/guilds/count", &body) {
			total += body.Count
		}
	}
	return total
}

func (c *Client) AddGuild(discord.CacheGuild) {}

func (c *Client) RemoveGuild(snowflake.ID) (discord.CacheGuild, bool) {
	return discord.CacheGuild{}, false
}

func (c *Client) Channel(channelID snowflake.ID) (discord.GuildChannel, bool) {
	var channel discord.GuildChannel
	if !c.getAny("/api/channels/"+channelID.String(), &channel) {
		return nil, false
	}
	return channel, channel != nil
}

func (c *Client) AddChannel(discord.GuildChannel) {}

func (c *Client) RemoveChannel(snowflake.ID) (discord.GuildChannel, bool) {
	return nil, false
}

func (c *Client) RemoveChannelsByGuildID(snowflake.ID) {}

func (c *Client) AddRole(discord.Role) {}

func (c *Client) RemoveRole(snowflake.ID, snowflake.ID) (discord.Role, bool) {
	return discord.Role{}, false
}

func (c *Client) RemoveRolesByGuildID(snowflake.ID) {}

func (c *Client) AddMember(discord.Member) {}

func (c *Client) RemoveMember(snowflake.ID, snowflake.ID) (discord.Member, bool) {
	return discord.Member{}, false
}

func (c *Client) RemoveMembersByGuildID(snowflake.ID) {}

func (c *Client) VoiceState(guildID snowflake.ID, userID snowflake.ID) (discord.VoiceState, bool) {
	var state discord.VoiceState
	if !c.getGuild(guildID, fmt.Sprintf("/voice-states/%s", userID), &state) {
		return discord.VoiceState{}, false
	}
	return state, true
}

// UserVoiceStates returns the voice states of a user in every guild.
func (c *Client) UserVoiceStates(userID snowflake.ID) []discord.VoiceState {
	var states []discord.VoiceState
	for _, gateway := range c.gateways {
		var found []discord.VoiceState
		if c.get(gateway, fmt.Sprintf("/api/users/%s/voice-states", userID), &found) {
			states = append(states, found...)
		}
	}
	return states
}

// VoiceMember is a member in a voice channel, with their permissions there.
type VoiceMember struct {
	Member      discord.Member      `json:"member"`
	Permissions discord.Permissions `json:"permissions"`
}

// VoiceMembers returns the members in a voice channel, which the bot uses to see whether a DJ listens.
func (c *Client) VoiceMembers(guildID snowflake.ID, channelID snowflake.ID) ([]VoiceMember, bool) {
	var members []VoiceMember
	if !c.getGuild(guildID, fmt.Sprintf("/channels/%s/voice-members", channelID), &members) {
		return nil, false
	}
	return members, true
}

func (c *Client) AddVoiceState(discord.VoiceState) {}

func (c *Client) RemoveVoiceState(snowflake.ID, snowflake.ID) (discord.VoiceState, bool) {
	return discord.VoiceState{}, false
}

func (c *Client) RemoveVoiceStatesByGuildID(snowflake.ID) {}

func (c *Client) MemberPermissionsInChannel(channel discord.GuildChannel, member discord.Member) discord.Permissions {
	if channel == nil || member.User.ID == 0 {
		return discord.PermissionsNone
	}
	var body struct {
		Permissions discord.Permissions `json:"permissions"`
	}
	if !c.getGuild(channel.GuildID(), fmt.Sprintf("/channels/%s/permissions/%s", channel.ID(), member.User.ID), &body) {
		return discord.PermissionsNone
	}
	return body.Permissions
}

// getGuild gets what is at path below the guild from the gateway that has it.
func (c *Client) getGuild(guildID snowflake.ID, path string, dest any) bool {
	path = "/api/guilds/" + guildID.String() + path
	if len(c.gateways) == 1 {
		return c.get(c.gateways[0], path, dest)
	}
	for _, gateway := range c.gateways {
		if c.mayHave(gateway, guildID) && c.get(gateway, path, dest) {
			return true
		}
	}
	return false
}

// getAny gets path from the first gateway that has something there.
func (c *Client) getAny(path string, dest any) bool {
	for _, gateway := range c.gateways {
		if c.get(gateway, path, dest) {
			return true
		}
	}
	return false
}

// get decodes the gateway's response for path straight from the body into dest.
func (c *Client) get(gateway *source, path string, dest any) bool {
	response, ok := c.request(gateway, path)
	if !ok {
		return false
	}
	defer closeBody(response)
	if err := json.UnmarshalRead(response.Body, dest, discord.UnmarshalOptions); err != nil {
		slog.Error("failed to decode cache response", slog.String("path", path), tint.Err(err))
		return false
	}
	return true
}

// request returns the response for path if it has status 200. Callers must close it with closeBody.
func (c *Client) request(gateway *source, path string) (*http.Response, bool) {
	response, err := c.http.Get(gateway.base + path)
	if err != nil {
		slog.Error("cache request failed", slog.String("path", path), tint.Err(err))
		return nil, false
	}
	if response.StatusCode == http.StatusOK {
		return response, true
	}
	defer closeBody(response)
	if response.StatusCode != http.StatusNotFound {
		body, _ := io.ReadAll(io.LimitReader(response.Body, maxErrorBody))
		slog.Error("cache request failed", slog.String("path", path), slog.Int("status", response.StatusCode), slog.String("body", string(body)))
	}
	return nil, false
}

// maxErrorBody caps how much of an error response gets logged.
const maxErrorBody = 1 << 10

// closeBody drains what is left of the body so the connection can be reused, then closes it.
func closeBody(response *http.Response) {
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
}
