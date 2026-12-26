package backend

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/disgoorg/disgo"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/commandinfo"
	"github.com/kittybot-org/kittybot/internal/gatewaywire"
	"github.com/kittybot-org/kittybot/internal/votelinks"
)

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// botApplication returns the bot's application, cached for a while.
func (s *Server) botApplication(ctx context.Context) (discord.Application, error) {
	return s.application.Get("", func() (discord.Application, error) {
		application, err := s.Rest.GetBotApplicationInfo(rest.WithCtx(ctx))
		if err != nil {
			return discord.Application{}, err
		}
		return *application, nil
	})
}

// hasMembersIntent reports whether Discord gave the bot the Server Members intent, which join and leave messages need.
func (s *Server) hasMembersIntent(ctx context.Context) bool {
	application, err := s.botApplication(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "failed to get application", tint.Err(err))
		return false
	}
	return application.Flags.Has(discord.ApplicationFlagGatewayGuildMembers) ||
		application.Flags.Has(discord.ApplicationFlagGatewayGuildMemberLimited)
}

// handleConfig tells the website the links it shows.
func (s *Server) handleConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"application_id": s.ApplicationID.String(),
		"support_invite": s.Config.Links.SupportInvite,
		"votes":          votelinks.WithWidgets(s.Config.Links.Votes(), s.ApplicationID.String()),
		"source_url":     s.Config.Links.SourceURL,
		"version":        s.Version,
		"commit":         s.Commit,
	})
}

// stats are the numbers the home page shows.
type stats struct {
	Guilds   int    `json:"guilds"`
	Users    int    `json:"users"`
	Shards   int    `json:"shards"`
	Players  int    `json:"players"`
	Commands int    `json:"commands"`
	Library  string `json:"library"`
	// Version and Commit are the bot's; empty when the bot didn't answer.
	Version string    `json:"version"`
	Commit  string    `json:"commit"`
	Started time.Time `json:"started"`
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	info, err := s.loadInfo(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load the stats")
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// loadInfo returns the numbers the home page shows, cached for a while.
func (s *Server) loadInfo(ctx context.Context) (stats, error) {
	return s.stats.Get("", func() (stats, error) {
		info := stats{
			Guilds:  s.Cache.GuildsLen(),
			Library: "disgo " + disgo.Version,
		}
		for guild := range s.Cache.Guilds() {
			info.Users += guild.MemberCount
		}
		if gateways, err := gatewaywire.RequestInfo(ctx, s.NATS); err == nil {
			info.Shards = gateways.ShardCount
		} else {
			slog.ErrorContext(ctx, "failed to get shards", tint.Err(err))
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if botStats, err := botwire.RequestStats(ctx, s.NATS, botwire.StatsRequest{}); err == nil {
			info.Players = botStats.Players
			info.Commands = botStats.Commands
			info.Version = botStats.Version
			info.Commit = botStats.Commit
			info.Started = botStats.Started
		} else {
			slog.ErrorContext(ctx, "failed to get bot stats", tint.Err(err))
		}
		return info, nil
	})
}

func (s *Server) handleShards(w http.ResponseWriter, r *http.Request) {
	gateways, err := gatewaywire.RequestInfo(r.Context(), s.NATS)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load shard status", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load shards")
		return
	}
	writeJSON(w, http.StatusOK, newShards(gateways, s.shardGuilds, nil))
}

// handleInvite sends the user to add the bot. With guild_id, Discord picks that guild already.
func (s *Server) handleInvite(w http.ResponseWriter, r *http.Request) {
	target := s.Config.Links.BotInviteURL
	if target == "" {
		target = discord.AuthorizeURL(discord.QueryValues{
			"client_id": s.ApplicationID.String(),
			"scope":     "bot applications.commands",
		})
	}
	if guildID, err := snowflake.Parse(r.URL.Query().Get("guild_id")); err == nil {
		if parsed, err := url.Parse(target); err == nil {
			query := parsed.Query()
			query.Set("guild_id", guildID.String())
			query.Set("disable_guild_select", "true")
			parsed.RawQuery = query.Encode()
			target = parsed.String()
		}
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (s *Server) handleSupport(w http.ResponseWriter, r *http.Request) {
	if s.Config.Links.SupportInvite == "" {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	http.Redirect(w, r, s.Config.Links.SupportInvite, http.StatusFound)
}

// command is one entry on the commands page: a command, or one of its subcommands.
type command struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Category    string          `json:"category"`
	Kind        string          `json:"kind"`
	Permissions []string        `json:"permissions"`
	Options     []commandOption `json:"options"`
	// Ephemeral is whether the command has the bot's ephemeral option, which the page shows as a note instead of an option.
	Ephemeral bool `json:"ephemeral"`
}

type commandOption struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
}

// rawCommand is a command the way Discord describes it, with nested subcommands.
type rawCommand struct {
	Name                     string                         `json:"name"`
	Description              string                         `json:"description"`
	Type                     discord.ApplicationCommandType `json:"type"`
	DefaultMemberPermissions *string                        `json:"default_member_permissions"`
	Options                  []rawOption                    `json:"options"`
}

type rawOption struct {
	Name        string                               `json:"name"`
	Description string                               `json:"description"`
	Type        discord.ApplicationCommandOptionType `json:"type"`
	Required    bool                                 `json:"required"`
	Options     []rawOption                          `json:"options"`
}

func (s *Server) handleCommands(w http.ResponseWriter, _ *http.Request) {
	commands := botCommands()
	categoryOf := make(map[string]string)
	categories := make([]string, 0, len(commandinfo.Categories))
	for _, category := range commandinfo.Categories {
		for _, name := range category.Commands {
			categoryOf[name] = category.Name
		}
		categories = append(categories, category.Name)
	}

	entries := make([]command, 0, len(commands))
	for _, data := range commands {
		base := command{
			Name:        data.Name,
			Description: data.Description,
			Category:    categoryOf[data.Name],
			Kind:        commandKind(data.Type),
			Permissions: permissionNames(data.DefaultMemberPermissions),
		}
		if base.Description == "" {
			base.Description = commandinfo.ContextDescriptions[data.Name]
		}
		if base.Category == "" {
			base.Category = "Other"
		}
		entries = append(entries, flattenCommand(base, data.Options)...)
	}
	slices.SortStableFunc(entries, func(a, b command) int { return strings.Compare(a.Name, b.Name) })
	writeJSON(w, http.StatusOK, map[string]any{"categories": categories, "commands": entries})
}

// botCommands are the commands the bot registers with Discord, as Discord describes them.
var botCommands = sync.OnceValue(func() []rawCommand {
	commands := make([]rawCommand, 0, len(commandinfo.Commands))
	for _, create := range commandinfo.Commands {
		// Go through JSON, so every kind of command and option reads the same.
		raw, err := json.Marshal(create)
		if err != nil {
			panic(fmt.Sprintf("encode command %s: %v", create.CommandName(), err))
		}
		var command rawCommand
		if err = json.Unmarshal(raw, &command); err != nil {
			panic(fmt.Sprintf("decode command %s: %v", create.CommandName(), err))
		}
		commands = append(commands, command)
	}
	return commands
})

func commandKind(commandType discord.ApplicationCommandType) string {
	switch commandType {
	case discord.ApplicationCommandTypeUser:
		return "user"
	case discord.ApplicationCommandTypeMessage:
		return "message"
	default:
		return "slash"
	}
}

// flattenCommand turns a command with subcommands into one entry per subcommand, like "player skip".
func flattenCommand(base command, options []rawOption) []command {
	var entries []command
	params := make([]commandOption, 0, len(options))
	for _, option := range options {
		switch option.Type {
		case discord.ApplicationCommandOptionTypeSubCommand, discord.ApplicationCommandOptionTypeSubCommandGroup:
			sub := base
			sub.Name = base.Name + " " + option.Name
			sub.Description = option.Description
			sub.Options = nil
			entries = append(entries, flattenCommand(sub, option.Options)...)
		case discord.ApplicationCommandOptionTypeBool:
			if option.Name == "ephemeral" {
				base.Ephemeral = true
				continue
			}
			params = append(params, commandOption{Name: option.Name, Description: option.Description, Required: option.Required})
		default:
			params = append(params, commandOption{Name: option.Name, Description: option.Description, Required: option.Required})
		}
	}
	if len(entries) > 0 {
		return entries
	}
	base.Options = params
	return []command{base}
}

// permissionNames returns the names of the permissions a command requires, like "Manage Server".
func permissionNames(raw *string) []string {
	names := []string{}
	if raw == nil {
		return names
	}
	bits, err := strconv.ParseInt(*raw, 10, 64)
	if err != nil || bits == 0 {
		return names
	}
	names = strings.Split(discord.Permissions(bits).String(), ", ")
	slices.Sort(names)
	return names
}
