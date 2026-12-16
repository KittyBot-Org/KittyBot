package backend

import (
	"net/http"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/moderation"
)

// access is what a user may do in a guild on the website.
type access int

const (
	// accessNone means the user isn't in the guild, or the bot isn't.
	accessNone access = iota
	// accessMember may use the music player.
	accessMember
	// accessModerator may also see and act on reports.
	accessModerator
	// accessAdmin may also change the settings and tags.
	accessAdmin
)

func (a access) String() string {
	switch a {
	case accessMember:
		return "member"
	case accessModerator:
		return "moderator"
	case accessAdmin:
		return "admin"
	default:
		return "none"
	}
}

func (a access) MarshalText() ([]byte, error) {
	return []byte(a.String()), nil
}

// accessFor works out the user's access from the permissions Discord lists with their guilds.
// Those leave out channel overwrites, which don't matter for anything the website does.
func accessFor(guild discord.OAuth2Guild, dev bool) access {
	if dev || guild.Owner || guild.Permissions.Has(discord.PermissionAdministrator) || guild.Permissions.Has(discord.PermissionManageGuild) {
		return accessAdmin
	}
	if guild.Permissions.Has(discord.PermissionKickMembers) ||
		guild.Permissions.Has(discord.PermissionBanMembers) ||
		guild.Permissions.Has(discord.PermissionModerateMembers) {
		return accessModerator
	}
	return accessMember
}

// canInvite is whether Discord lets the user add the bot to the guild. Being a dev doesn't help there.
func canInvite(guild discord.OAuth2Guild) bool {
	return accessFor(guild, false) == accessAdmin
}

// guildAccess is a request's guild with what the user may do there.
type guildAccess struct {
	ID          snowflake.ID
	Guild       discord.CacheGuild
	Access      access
	Permissions discord.Permissions
}

// can reports whether the user has the permission in the guild, which devs always do.
func (g guildAccess) can(permission discord.Permissions) bool {
	return g.Permissions.Has(discord.PermissionAdministrator) || g.Permissions.Has(permission)
}

// guildOf returns the guild in the request's path if the bot is in it and the user is too.
func (s *Server) guildOf(r *http.Request, current *session, info login) (guildAccess, int, string) {
	guildID, ok := pathID(r, "guild")
	if !ok {
		return guildAccess{}, http.StatusBadRequest, "Invalid guild id"
	}
	guild, ok := s.Cache.Guild(guildID)
	if !ok {
		return guildAccess{}, http.StatusNotFound, "KittyBot isn't in that server"
	}
	dev := s.isDev(current.UserID)
	for _, oauthGuild := range info.Guilds {
		if oauthGuild.ID != guildID {
			continue
		}
		permissions := oauthGuild.Permissions
		if dev || oauthGuild.Owner {
			permissions = discord.PermissionsAll
		}
		return guildAccess{ID: guildID, Guild: guild, Access: accessFor(oauthGuild, dev), Permissions: permissions}, 0, ""
	}
	if dev {
		return guildAccess{ID: guildID, Guild: guild, Access: accessAdmin, Permissions: discord.PermissionsAll}, 0, ""
	}
	return guildAccess{}, http.StatusNotFound, "You aren't in that server"
}

// requireGuild answers unless the user has at least the given access to the guild in the path.
func (s *Server) requireGuild(min access, h func(w http.ResponseWriter, r *http.Request, current *session, info login, guild guildAccess)) http.HandlerFunc {
	return s.requireGuildAge(false, min, h)
}

// requirePlayer is requireGuild for the music player, which everyone in the guild may open. It accepts an older login, so
// the buttons react fast.
func (s *Server) requirePlayer(h func(w http.ResponseWriter, r *http.Request, current *session, info login, guild guildAccess)) http.HandlerFunc {
	return s.requireGuildAge(true, accessMember, h)
}

func (s *Server) requireGuildAge(stale bool, min access, h func(w http.ResponseWriter, r *http.Request, current *session, info login, guild guildAccess)) http.HandlerFunc {
	return s.requireLoginAge(stale, func(w http.ResponseWriter, r *http.Request, current *session, info login) {
		guild, status, message := s.guildOf(r, current, info)
		if status != 0 {
			writeError(w, status, message)
			return
		}
		if guild.Access < min {
			writeError(w, http.StatusForbidden, "You don't have permission for that in this server")
			return
		}
		h(w, r, current, info, guild)
	})
}

// canModerate reports whether the user may take the action on a report.
func (g guildAccess) canModerate(action moderation.Action) bool {
	return g.can(action.Permission())
}
