package cacheclient

import (
	"encoding/json"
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
type Client struct {
	cache.Caches
	base string
	http *http.Client
}

func New(baseURL string) *Client {
	return &Client{
		Caches: cache.New(cache.WithCaches(cache.FlagGuilds, cache.FlagChannels, cache.FlagRoles, cache.FlagVoiceStates)),
		base:   strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout:   5 * time.Second,
			Transport: otel.Transport(nil),
		},
	}
}

func (c *Client) SelfUser() (discord.OAuth2User, bool) {
	var user discord.OAuth2User
	if !c.get("/api/self", &user) {
		return discord.OAuth2User{}, false
	}
	return user, true
}

func (c *Client) SetSelfUser(discord.OAuth2User) {}

func (c *Client) Guild(guildID snowflake.ID) (discord.CacheGuild, bool) {
	var guild discord.CacheGuild
	if !c.get("/api/guilds/"+guildID.String(), &guild) {
		return discord.CacheGuild{}, false
	}
	return guild, true
}

// Guilds streams the guilds from the gateway cache. Each iteration makes a new request.
func (c *Client) Guilds() iter.Seq[discord.CacheGuild] {
	return func(yield func(discord.CacheGuild) bool) {
		const path = "/api/guilds"
		response, ok := c.request(path)
		if !ok {
			return
		}
		defer closeBody(response)

		decoder := json.NewDecoder(response.Body)
		if _, err := decoder.Token(); err != nil {
			slog.Error("failed to decode cache response", slog.String("path", path), tint.Err(err))
			return
		}
		for decoder.More() {
			var guild discord.CacheGuild
			if err := decoder.Decode(&guild); err != nil {
				slog.Error("failed to decode cache response", slog.String("path", path), tint.Err(err))
				return
			}
			if !yield(guild) {
				return
			}
		}
	}
}

// GuildsLen asks the gateway for the guild count instead of fetching every guild.
func (c *Client) GuildsLen() int {
	var body struct {
		Count int `json:"count"`
	}
	if !c.get("/api/guilds/count", &body) {
		return 0
	}
	return body.Count
}

func (c *Client) AddGuild(discord.CacheGuild) {}

func (c *Client) RemoveGuild(snowflake.ID) (discord.CacheGuild, bool) {
	return discord.CacheGuild{}, false
}

func (c *Client) Channel(channelID snowflake.ID) (discord.GuildChannel, bool) {
	var channel discord.UnmarshalChannel
	if !c.get("/api/channels/"+channelID.String(), &channel) {
		return nil, false
	}
	guildChannel, ok := channel.Channel.(discord.GuildChannel)
	return guildChannel, ok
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
	if !c.get(fmt.Sprintf("/api/guilds/%s/voice-states/%s", guildID, userID), &state) {
		return discord.VoiceState{}, false
	}
	return state, true
}

// UserVoiceStates returns the voice states of a user in every guild.
func (c *Client) UserVoiceStates(userID snowflake.ID) []discord.VoiceState {
	var states []discord.VoiceState
	if !c.get(fmt.Sprintf("/api/users/%s/voice-states", userID), &states) {
		return nil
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
	if !c.get(fmt.Sprintf("/api/guilds/%s/channels/%s/voice-members", guildID, channelID), &members) {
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
	path := fmt.Sprintf("/api/guilds/%s/channels/%s/permissions/%s", channel.GuildID(), channel.ID(), member.User.ID)
	if !c.get(path, &body) {
		return discord.PermissionsNone
	}
	return body.Permissions
}

// get decodes the response for path straight from the body into dest.
func (c *Client) get(path string, dest any) bool {
	response, ok := c.request(path)
	if !ok {
		return false
	}
	defer closeBody(response)
	if err := json.NewDecoder(response.Body).Decode(dest); err != nil {
		slog.Error("failed to decode cache response", slog.String("path", path), tint.Err(err))
		return false
	}
	return true
}

// request returns the response for path if it has status 200. Callers must close it with closeBody.
func (c *Client) request(path string) (*http.Response, bool) {
	response, err := c.http.Get(c.base + path)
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
