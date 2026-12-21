package backend

import (
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

// maxAnnouncementLength keeps join and leave messages well inside Discord's message limit once the placeholders are filled in.
const maxAnnouncementLength = 1500

// tagNamePattern is what Discord allows as a command name, which a published tag becomes.
var tagNamePattern = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// userInfo is a Discord user as the website shows them.
type userInfo struct {
	ID        Snowflake `json:"id"`
	Name      string    `json:"name"`
	Username  string    `json:"username"`
	AvatarURL string    `json:"avatar_url"`
}

func newUserInfo(user discord.User) userInfo {
	return userInfo{ID: Snowflake(user.ID), Name: user.EffectiveName(), Username: user.Username, AvatarURL: user.EffectiveAvatarURL(discord.WithSize(128))}
}

// unknownUser stands in for a user Discord doesn't know (any more).
func unknownUser(id snowflake.ID) userInfo {
	return userInfo{ID: Snowflake(id), Name: "Unknown user", Username: id.String()}
}

// userInfoOf returns the user, or a placeholder when Discord doesn't know them.
func (s *Server) userInfoOf(r *http.Request, id snowflake.ID) userInfo {
	if id == 0 {
		return unknownUser(id)
	}
	user, err := s.user(r.Context(), id)
	if err != nil {
		return unknownUser(id)
	}
	return newUserInfo(user)
}

// handleMe says who is logged in, null for nobody. Every page asks, so not being logged in is no error here.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	if sessionFrom(r.Context()) == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	s.requireLogin(func(w http.ResponseWriter, _ *http.Request, current *session, info login) {
		writeJSON(w, http.StatusOK, map[string]any{
			"user": newUserInfo(info.User),
			"dev":  s.isDev(current.UserID),
		})
	})(w, r)
}

// guildInfo is one of the user's guilds.
type guildInfo struct {
	ID      Snowflake `json:"id"`
	Name    string    `json:"name"`
	IconURL *string   `json:"icon_url"`
	// Joined is whether KittyBot is in the guild.
	Joined bool   `json:"joined"`
	Access access `json:"access"`
}

// handleGuilds lists the guilds KittyBot is in, and the ones the user could invite it to.
func (s *Server) handleGuilds(w http.ResponseWriter, _ *http.Request, current *session, info login) {
	dev := s.isDev(current.UserID)
	guilds := make([]guildInfo, len(info.Guilds))
	var wg sync.WaitGroup
	// The cache answers one guild per request; ask for a few at once.
	limit := make(chan struct{}, 16)
	for i, guild := range info.Guilds {
		wg.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()
			_, joined := s.Cache.Guild(guild.ID)
			if !joined && !canInvite(guild) {
				// There is nothing to do in a guild without the bot for someone who can't add it.
				return
			}
			guilds[i] = guildInfo{
				ID:      Snowflake(guild.ID),
				Name:    guild.Name,
				IconURL: guild.IconURL(discord.WithSize(128)),
				Joined:  joined,
				Access:  accessFor(guild, dev),
			}
		})
	}
	wg.Wait()
	guilds = slices.DeleteFunc(guilds, func(guild guildInfo) bool {
		return guild.ID == 0
	})
	slices.SortFunc(guilds, func(a, b guildInfo) int {
		if a.Joined != b.Joined {
			if a.Joined {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	writeJSON(w, http.StatusOK, guilds)
}

// voiceGuild is a guild where the user or the bot is in a voice channel, for the music player's server switcher.
type voiceGuild struct {
	ID      Snowflake `json:"id"`
	Name    string    `json:"name"`
	IconURL *string   `json:"icon_url"`
	// Channel is the voice channel's name, empty when the cache doesn't know it. It is the user's when they are in one.
	Channel string `json:"channel"`
	// Joined is whether the user is in a voice channel there. Otherwise only the bot is, and they can just look.
	Joined bool `json:"joined"`
}

// handleVoiceGuilds lists the user's guilds where they or KittyBot are in a voice channel right now, those they are in
// first. That can be more than one, since bots, alts and the client on several devices each have their own voice state.
func (s *Server) handleVoiceGuilds(w http.ResponseWriter, _ *http.Request, current *session, info login) {
	found := make([]*voiceGuild, len(info.Guilds))
	var wg sync.WaitGroup
	// The cache answers one guild per request; ask for a few at once.
	limit := make(chan struct{}, 16)
	for i, guild := range info.Guilds {
		wg.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()
			state, ok := s.Cache.VoiceState(guild.ID, current.UserID)
			joined := ok && state.ChannelID != nil
			if !joined {
				if state, ok = s.Cache.VoiceState(guild.ID, s.ApplicationID); !ok || state.ChannelID == nil {
					return
				}
			}
			channel := ""
			if c, ok := s.Cache.Channel(*state.ChannelID); ok {
				channel = c.Name()
			}
			found[i] = &voiceGuild{ID: Snowflake(guild.ID), Name: guild.Name, IconURL: guild.IconURL(discord.WithSize(128)), Channel: channel, Joined: joined}
		})
	}
	wg.Wait()
	guilds := make([]voiceGuild, 0)
	for _, guild := range found {
		if guild != nil {
			guilds = append(guilds, *guild)
		}
	}
	slices.SortFunc(guilds, func(a, b voiceGuild) int {
		if a.Joined != b.Joined {
			if a.Joined {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	writeJSON(w, http.StatusOK, guilds)
}

func (s *Server) handleGuild(w http.ResponseWriter, _ *http.Request, _ *session, _ login, guild guildAccess) {
	var icon *string
	if guild.Guild.Icon != nil {
		icon = guild.Guild.IconURL(discord.WithSize(128))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":       Snowflake(guild.ID),
		"name":     guild.Guild.Name,
		"icon_url": icon,
		"access":   guild.Access,
		// What the user may do on the moderation page, so it only offers what works.
		"permissions": map[string]bool{
			"kick":     guild.can(discord.PermissionKickMembers),
			"ban":      guild.can(discord.PermissionBanMembers),
			"timeout":  guild.can(discord.PermissionModerateMembers),
			"messages": guild.can(discord.PermissionManageMessages),
		},
	})
}

// settings is a guild's settings on the website. Unset channels and roles are null.
type settings struct {
	AnnouncementChannelID  Snowflake `json:"announcement_channel_id"`
	JoinMessagesEnabled    bool      `json:"join_messages_enabled"`
	JoinMessage            string    `json:"join_message"`
	LeaveMessagesEnabled   bool      `json:"leave_messages_enabled"`
	LeaveMessage           string    `json:"leave_message"`
	DjRoleID               Snowflake `json:"dj_role_id"`
	RoleSaverEnabled       bool      `json:"role_saver_enabled"`
	ModerationLogChannelID Snowflake `json:"moderation_log_channel_id"`
	// DJModeEnabled makes what non-DJs do to the music a proposal while a DJ listens. It only counts with a DJ role.
	DJModeEnabled bool `json:"dj_mode_enabled"`
	// VoiceStatusEnabled shows the playing song as the voice channel's status.
	VoiceStatusEnabled bool `json:"voice_status_enabled"`
	// AutoplayEnabled is whether new players queue similar songs once their queue runs out.
	AutoplayEnabled bool `json:"autoplay_enabled"`
	// VotesEnabled makes skipping, stopping and the like a vote of the listeners while DJ mode doesn't apply.
	VotesEnabled bool `json:"votes_enabled"`
	// MusicTextChannelIDs are the channels music commands work in, MusicVoiceChannelIDs the voice channels the bot joins.
	// Empty allows every channel.
	MusicTextChannelIDs  []Snowflake `json:"music_text_channel_ids"`
	MusicVoiceChannelIDs []Snowflake `json:"music_voice_channel_ids"`
	// SponsorBlockCategories are the parts of YouTube videos the player skips. Empty skips nothing.
	SponsorBlockCategories []string `json:"sponsorblock_categories"`
}

func newSettings(guild dbsqlc.Guild) settings {
	return settings{
		AnnouncementChannelID:  storedID(guild.AnnouncementChannelID),
		JoinMessagesEnabled:    guild.JoinMessagesEnabled,
		JoinMessage:            guild.JoinMessage,
		LeaveMessagesEnabled:   guild.LeaveMessagesEnabled,
		LeaveMessage:           guild.LeaveMessage,
		DjRoleID:               storedID(guild.DjRoleID),
		RoleSaverEnabled:       guild.RoleSaverEnabled,
		ModerationLogChannelID: storedID(guild.ModerationLogChannelID),
		DJModeEnabled:          guild.DjModeEnabled,
		VoiceStatusEnabled:     guild.VoiceStatusEnabled,
		AutoplayEnabled:        guild.AutoplayEnabled,
		VotesEnabled:           guild.VotesEnabled,
		MusicTextChannelIDs:    snowflakes(guild.MusicTextChannelIds),
		MusicVoiceChannelIDs:   snowflakes(guild.MusicVoiceChannelIds),
		SponsorBlockCategories: guild.SponsorblockCategories,
	}
}

func snowflakes(ids []int64) []Snowflake {
	list := make([]Snowflake, len(ids))
	for i, id := range ids {
		list[i] = Snowflake(id)
	}
	return list
}

func (s *Server) writeSettings(w http.ResponseWriter, r *http.Request, guild dbsqlc.Guild) {
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": newSettings(guild),
		// Join and leave messages and the role saver only work once Discord granted the Server Members intent.
		"members_intent": s.hasMembersIntent(r.Context()),
		// The parts of YouTube videos SponsorBlock can skip, for picking them.
		"sponsorblock_categories": botwire.SponsorBlockCategories,
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	stored, err := s.Database.GuildSettings(r.Context(), int64(guild.ID))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load settings", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the settings")
		return
	}
	s.writeSettings(w, r, stored)
}

// settingsUpdate changes the settings that are set.
type settingsUpdate struct {
	AnnouncementChannelID  *Snowflake   `json:"announcement_channel_id"`
	JoinMessagesEnabled    *bool        `json:"join_messages_enabled"`
	JoinMessage            *string      `json:"join_message"`
	LeaveMessagesEnabled   *bool        `json:"leave_messages_enabled"`
	LeaveMessage           *string      `json:"leave_message"`
	DjRoleID               *Snowflake   `json:"dj_role_id"`
	RoleSaverEnabled       *bool        `json:"role_saver_enabled"`
	ModerationLogChannelID *Snowflake   `json:"moderation_log_channel_id"`
	DJModeEnabled          *bool        `json:"dj_mode_enabled"`
	VoiceStatusEnabled     *bool        `json:"voice_status_enabled"`
	AutoplayEnabled        *bool        `json:"autoplay_enabled"`
	VotesEnabled           *bool        `json:"votes_enabled"`
	MusicTextChannelIDs    *[]Snowflake `json:"music_text_channel_ids"`
	MusicVoiceChannelIDs   *[]Snowflake `json:"music_voice_channel_ids"`
	SponsorBlockCategories *[]string    `json:"sponsorblock_categories"`
}

func (s *Server) handlePatchSettings(w http.ResponseWriter, r *http.Request, current *session, _ login, guild guildAccess) {
	var update settingsUpdate
	if !decodeJSON(w, r, &update) {
		return
	}
	for _, text := range []*string{update.JoinMessage, update.LeaveMessage} {
		if text != nil && utf8.RuneCountInString(*text) > maxAnnouncementLength {
			writeError(w, http.StatusBadRequest, "Join and leave messages can be at most 1500 characters long")
			return
		}
	}
	for _, channelID := range []*Snowflake{update.AnnouncementChannelID, update.ModerationLogChannelID} {
		if channelID == nil || *channelID == 0 {
			continue
		}
		if !s.isTextChannel(r, guild.ID, snowflake.ID(*channelID)) {
			writeError(w, http.StatusBadRequest, "That channel isn't a text channel in this server")
			return
		}
	}
	for _, list := range []struct {
		ids   *[]Snowflake
		voice bool
	}{{update.MusicTextChannelIDs, false}, {update.MusicVoiceChannelIDs, true}} {
		if list.ids == nil || len(*list.ids) == 0 {
			continue
		}
		if len(*list.ids) > maxMusicChannels {
			writeError(w, http.StatusBadRequest, "Pick at most 25 music channels")
			return
		}
		if !s.areMusicChannels(r, guild.ID, *list.ids, list.voice) {
			writeError(w, http.StatusBadRequest, "Those music channels aren't all channels of the right kind in this server")
			return
		}
	}
	if update.SponsorBlockCategories != nil {
		for _, category := range *update.SponsorBlockCategories {
			if !botwire.IsSponsorBlockCategory(category) {
				writeError(w, http.StatusBadRequest, "Unknown SponsorBlock category")
				return
			}
		}
	}
	if update.DjRoleID != nil && *update.DjRoleID != 0 {
		roles, err := s.Rest.GetRoles(guild.ID, rest.WithCtx(r.Context()))
		if err != nil || !slices.ContainsFunc(roles, func(role discord.Role) bool { return role.ID == snowflake.ID(*update.DjRoleID) }) {
			writeError(w, http.StatusBadRequest, "That role isn't in this server")
			return
		}
	}

	stored, err := s.Database.GuildSettings(r.Context(), int64(guild.ID))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load settings", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the settings")
		return
	}
	if update.AnnouncementChannelID != nil {
		stored.AnnouncementChannelID = dbID(*update.AnnouncementChannelID)
	}
	if update.JoinMessagesEnabled != nil {
		stored.JoinMessagesEnabled = *update.JoinMessagesEnabled
	}
	if update.JoinMessage != nil {
		stored.JoinMessage = strings.TrimSpace(*update.JoinMessage)
	}
	if update.LeaveMessagesEnabled != nil {
		stored.LeaveMessagesEnabled = *update.LeaveMessagesEnabled
	}
	if update.LeaveMessage != nil {
		stored.LeaveMessage = strings.TrimSpace(*update.LeaveMessage)
	}
	if update.DjRoleID != nil {
		stored.DjRoleID = dbID(*update.DjRoleID)
	}
	if update.RoleSaverEnabled != nil {
		stored.RoleSaverEnabled = *update.RoleSaverEnabled
	}
	if update.ModerationLogChannelID != nil {
		stored.ModerationLogChannelID = dbID(*update.ModerationLogChannelID)
	}
	if update.DJModeEnabled != nil {
		stored.DjModeEnabled = *update.DJModeEnabled
	}
	if update.VoiceStatusEnabled != nil {
		stored.VoiceStatusEnabled = *update.VoiceStatusEnabled
	}
	if update.AutoplayEnabled != nil {
		stored.AutoplayEnabled = *update.AutoplayEnabled
	}
	if update.VotesEnabled != nil {
		stored.VotesEnabled = *update.VotesEnabled
	}
	if update.MusicTextChannelIDs != nil {
		stored.MusicTextChannelIds = dbIDs(*update.MusicTextChannelIDs)
	}
	if update.MusicVoiceChannelIDs != nil {
		stored.MusicVoiceChannelIds = dbIDs(*update.MusicVoiceChannelIDs)
	}
	if update.SponsorBlockCategories != nil {
		stored.SponsorblockCategories = slices.Compact(slices.Sorted(slices.Values(*update.SponsorBlockCategories)))
	}
	if err = s.Database.UpdateGuild(r.Context(), dbsqlc.UpdateGuildParams{
		ID:                     stored.ID,
		AnnouncementChannelID:  stored.AnnouncementChannelID,
		JoinMessage:            stored.JoinMessage,
		JoinMessagesEnabled:    stored.JoinMessagesEnabled,
		LeaveMessage:           stored.LeaveMessage,
		LeaveMessagesEnabled:   stored.LeaveMessagesEnabled,
		DjRoleID:               stored.DjRoleID,
		RoleSaverEnabled:       stored.RoleSaverEnabled,
		ModerationLogChannelID: stored.ModerationLogChannelID,
		DjModeEnabled:          stored.DjModeEnabled,
		VoiceStatusEnabled:     stored.VoiceStatusEnabled,
		AutoplayEnabled:        stored.AutoplayEnabled,
		VotesEnabled:           stored.VotesEnabled,
		MusicTextChannelIds:    stored.MusicTextChannelIds,
		MusicVoiceChannelIds:   stored.MusicVoiceChannelIds,
		SponsorblockCategories: stored.SponsorblockCategories,
	}); err != nil {
		slog.ErrorContext(r.Context(), "failed to save settings", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to save the settings")
		return
	}
	// The bot shows or clears the voice status right away, the player shows the autoplay default, and it skips what
	// SponsorBlock now should from the next song on.
	botwire.Publish(s.NATS, botwire.SubjectSettingsChanged, botwire.SettingsChanged{GuildID: guild.ID})
	slog.InfoContext(r.Context(), "settings changed", slog.String("guild_id", guild.ID.String()), slog.String("user_id", current.UserID.String()))
	s.writeSettings(w, r, stored)
}

// maxMusicChannels is how many channels each music channel list takes, like the channel menu of /settings.
const maxMusicChannels = 25

// dbIDs stores a list of channels, without duplicates.
func dbIDs(ids []Snowflake) []int64 {
	list := make([]int64, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(list, int64(id)) {
			list = append(list, int64(id))
		}
	}
	return list
}

// areMusicChannels reports whether the channels are all in the guild: voice channels for voice, otherwise channels with
// a chat, which voice channels have too.
func (s *Server) areMusicChannels(r *http.Request, guildID snowflake.ID, ids []Snowflake, voice bool) bool {
	channels, err := s.Rest.GetGuildChannels(guildID, rest.WithCtx(r.Context()))
	if err != nil {
		return false
	}
	for _, id := range ids {
		if !slices.ContainsFunc(channels, func(channel discord.GuildChannel) bool {
			if channel.ID() != snowflake.ID(id) {
				return false
			}
			isVoice := channel.Type() == discord.ChannelTypeGuildVoice || channel.Type() == discord.ChannelTypeGuildStageVoice
			return isVoice || !voice && isMessageChannel(channel.Type())
		}) {
			return false
		}
	}
	return true
}

// isTextChannel reports whether the channel is one in the guild the bot can post messages to.
func (s *Server) isTextChannel(r *http.Request, guildID snowflake.ID, channelID snowflake.ID) bool {
	channels, err := s.Rest.GetGuildChannels(guildID, rest.WithCtx(r.Context()))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(channels, func(channel discord.GuildChannel) bool {
		return channel.ID() == channelID && isMessageChannel(channel.Type())
	})
}

func isMessageChannel(channelType discord.ChannelType) bool {
	return channelType == discord.ChannelTypeGuildText || channelType == discord.ChannelTypeGuildNews
}

type channelInfo struct {
	ID       Snowflake `json:"id"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Category string    `json:"category"`
	Position int       `json:"position"`
}

// handleChannels lists the guild's text and voice channels, in the order Discord shows them.
func (s *Server) handleChannels(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	channels, err := s.Rest.GetGuildChannels(guild.ID, rest.WithCtx(r.Context()))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to get channels", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the channels")
		return
	}
	categories := map[snowflake.ID]discord.GuildChannel{}
	for _, channel := range channels {
		if channel.Type() == discord.ChannelTypeGuildCategory {
			categories[channel.ID()] = channel
		}
	}
	type sortable struct {
		info             channelInfo
		categoryPosition int
	}
	var list []sortable
	for _, channel := range channels {
		kind := ""
		switch {
		case isMessageChannel(channel.Type()):
			kind = "text"
		case channel.Type() == discord.ChannelTypeGuildVoice || channel.Type() == discord.ChannelTypeGuildStageVoice:
			kind = "voice"
		default:
			continue
		}
		entry := sortable{info: channelInfo{ID: Snowflake(channel.ID()), Name: channel.Name(), Kind: kind, Position: channel.Position()}, categoryPosition: -1}
		if parentID := channel.ParentID(); parentID != nil {
			if category, ok := categories[*parentID]; ok {
				entry.info.Category = category.Name()
				entry.categoryPosition = category.Position()
			}
		}
		list = append(list, entry)
	}
	slices.SortFunc(list, func(a, b sortable) int {
		if a.categoryPosition != b.categoryPosition {
			return a.categoryPosition - b.categoryPosition
		}
		if a.info.Kind != b.info.Kind {
			// Discord lists text channels before voice channels in a category.
			return strings.Compare(a.info.Kind, b.info.Kind) * -1
		}
		return a.info.Position - b.info.Position
	})
	payload := make([]channelInfo, len(list))
	for i, entry := range list {
		payload[i] = entry.info
	}
	writeJSON(w, http.StatusOK, payload)
}

// handleRoles lists the roles a setting can use: not @everyone and not the ones bots and boosts manage.
func (s *Server) handleRoles(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	roles, err := s.Rest.GetRoles(guild.ID, rest.WithCtx(r.Context()))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to get roles", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the roles")
		return
	}
	type roleInfo struct {
		ID       Snowflake `json:"id"`
		Name     string    `json:"name"`
		Color    int       `json:"color"`
		Position int       `json:"position"`
	}
	payload := make([]roleInfo, 0, len(roles))
	for _, role := range roles {
		if role.ID == guild.ID || role.Managed {
			continue
		}
		payload = append(payload, roleInfo{ID: Snowflake(role.ID), Name: role.Name, Color: role.Color, Position: role.Position})
	}
	// Highest role first, like Discord lists them.
	slices.SortFunc(payload, func(a, b roleInfo) int { return b.Position - a.Position })
	writeJSON(w, http.StatusOK, payload)
}

type tagInfo struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Content   string    `json:"content"`
	Owner     userInfo  `json:"owner"`
	Published bool      `json:"published"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Server) newTagInfo(r *http.Request, tag dbsqlc.GuildTag) tagInfo {
	info := tagInfo{
		ID:        tag.ID,
		Name:      tag.Name,
		Content:   tag.Content,
		Owner:     s.userInfoOf(r, snowflake.ID(tag.UserID)),
		Published: tag.CommandID > 0,
		CreatedAt: tag.CreatedAt.Time,
		UpdatedAt: tag.CreatedAt.Time,
	}
	if tag.UpdatedAt.Valid {
		info.UpdatedAt = tag.UpdatedAt.Time
	}
	return info
}

func (s *Server) handleTags(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	tags, err := s.Database.ListTags(r.Context(), int64(guild.ID))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load tags", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the tags")
		return
	}
	payload := make([]tagInfo, len(tags))
	for i, tag := range tags {
		payload[i] = s.newTagInfo(r, tag)
	}
	writeJSON(w, http.StatusOK, payload)
}

type tagBody struct {
	Name    *string `json:"name"`
	Content *string `json:"content"`
}

// validTag checks a tag's name and content, writing the error when they aren't.
func validTag(w http.ResponseWriter, name string, content string) bool {
	if !tagNamePattern.MatchString(name) {
		writeError(w, http.StatusBadRequest, "Tag names must be 1-32 characters of a-z, 0-9, _ or -")
		return false
	}
	if strings.TrimSpace(content) == "" || utf8.RuneCountInString(content) > 2000 {
		writeError(w, http.StatusBadRequest, "Tags need some content, at most 2000 characters")
		return false
	}
	return true
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (s *Server) handleCreateTag(w http.ResponseWriter, r *http.Request, current *session, _ login, guild guildAccess) {
	var body tagBody
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Name == nil || body.Content == nil {
		writeError(w, http.StatusBadRequest, "Tags need a name and content")
		return
	}
	name := strings.ToLower(strings.TrimSpace(*body.Name))
	if !validTag(w, name, *body.Content) {
		return
	}
	if err := s.Database.CreateTag(r.Context(), dbsqlc.CreateTagParams{
		Name:    name,
		GuildID: int64(guild.ID),
		UserID:  int64(current.UserID),
		Content: *body.Content,
	}); err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "A tag with that name already exists")
			return
		}
		slog.ErrorContext(r.Context(), "failed to create tag", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to create the tag")
		return
	}
	tag, err := s.Database.GetTag(r.Context(), dbsqlc.GetTagParams{GuildID: int64(guild.ID), Name: name})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load the tag")
		return
	}
	writeJSON(w, http.StatusCreated, s.newTagInfo(r, tag))
}

// tagOf loads the tag in the request's path, writing the error when it can't.
func (s *Server) tagOf(w http.ResponseWriter, r *http.Request, guild guildAccess) (dbsqlc.GuildTag, bool) {
	tagID, ok := pathInt(r, "tag")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid tag id")
		return dbsqlc.GuildTag{}, false
	}
	tag, err := s.Database.GetTagByID(r.Context(), dbsqlc.GetTagByIDParams{GuildID: int64(guild.ID), ID: tagID})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "That tag doesn't exist")
		return dbsqlc.GuildTag{}, false
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to load tag", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to load the tag")
		return dbsqlc.GuildTag{}, false
	}
	return tag, true
}

func (s *Server) handleUpdateTag(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	tag, ok := s.tagOf(w, r, guild)
	if !ok {
		return
	}
	var body tagBody
	if !decodeJSON(w, r, &body) {
		return
	}
	name, content := tag.Name, tag.Content
	if body.Name != nil {
		name = strings.ToLower(strings.TrimSpace(*body.Name))
	}
	if body.Content != nil {
		content = *body.Content
	}
	if !validTag(w, name, content) {
		return
	}
	if _, err := s.Database.EditTagByID(r.Context(), dbsqlc.EditTagByIDParams{
		GuildID: int64(guild.ID),
		ID:      tag.ID,
		Name:    name,
		Content: content,
		UserID:  tag.UserID,
	}); err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "A tag with that name already exists")
			return
		}
		slog.ErrorContext(r.Context(), "failed to update tag", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to save the tag")
		return
	}
	// A published tag is also a slash command, which has to follow the new name.
	if tag.CommandID > 0 && name != tag.Name {
		if _, err := s.Rest.UpdateGuildCommand(s.ApplicationID, guild.ID, snowflake.ID(tag.CommandID), discord.SlashCommandUpdate{Name: &name}, rest.WithCtx(r.Context())); err != nil {
			slog.ErrorContext(r.Context(), "failed to rename tag command", slog.Int64("tag_id", tag.ID), tint.Err(err))
		}
	}
	tag.Name, tag.Content = name, content
	tag.UpdatedAt.Time, tag.UpdatedAt.Valid = time.Now(), true
	writeJSON(w, http.StatusOK, s.newTagInfo(r, tag))
}

func (s *Server) handleDeleteTag(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	tag, ok := s.tagOf(w, r, guild)
	if !ok {
		return
	}
	if _, err := s.Database.DeleteTagByID(r.Context(), dbsqlc.DeleteTagByIDParams{GuildID: int64(guild.ID), ID: tag.ID}); err != nil {
		slog.ErrorContext(r.Context(), "failed to delete tag", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to delete the tag")
		return
	}
	if tag.CommandID > 0 {
		if err := s.Rest.DeleteGuildCommand(s.ApplicationID, guild.ID, snowflake.ID(tag.CommandID), rest.WithCtx(r.Context())); err != nil {
			slog.ErrorContext(r.Context(), "failed to delete tag command", slog.Int64("tag_id", tag.ID), tint.Err(err))
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePublishTag makes the tag a slash command of the guild.
func (s *Server) handlePublishTag(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	tag, ok := s.tagOf(w, r, guild)
	if !ok {
		return
	}
	if tag.CommandID > 0 {
		writeError(w, http.StatusConflict, "That tag is already published")
		return
	}
	var body struct {
		Description string `json:"description"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	body.Description = strings.TrimSpace(body.Description)
	if body.Description == "" || utf8.RuneCountInString(body.Description) > 100 {
		writeError(w, http.StatusBadRequest, "Published tags need a description of at most 100 characters")
		return
	}
	command, err := s.Rest.CreateGuildCommand(s.ApplicationID, guild.ID, discord.SlashCommandCreate{
		Name:        tag.Name,
		Description: body.Description,
	}, rest.WithCtx(r.Context()))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to publish tag", slog.Int64("tag_id", tag.ID), tint.Err(err))
		writeError(w, http.StatusBadRequest, "Discord didn't accept that command")
		return
	}
	if err = s.Database.SetTagCommandID(r.Context(), dbsqlc.SetTagCommandIDParams{ID: tag.ID, CommandID: int64(command.ID())}); err != nil {
		slog.ErrorContext(r.Context(), "failed to store published tag", tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to store the published command")
		return
	}
	tag.CommandID = int64(command.ID())
	writeJSON(w, http.StatusOK, s.newTagInfo(r, tag))
}

func (s *Server) handleUnpublishTag(w http.ResponseWriter, r *http.Request, _ *session, _ login, guild guildAccess) {
	tag, ok := s.tagOf(w, r, guild)
	if !ok {
		return
	}
	if tag.CommandID > 0 {
		if err := s.Rest.DeleteGuildCommand(s.ApplicationID, guild.ID, snowflake.ID(tag.CommandID), rest.WithCtx(r.Context())); err != nil {
			slog.ErrorContext(r.Context(), "failed to delete tag command", slog.Int64("tag_id", tag.ID), tint.Err(err))
		}
	}
	if err := s.Database.SetTagCommandID(r.Context(), dbsqlc.SetTagCommandIDParams{ID: tag.ID, CommandID: -1}); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to update the tag")
		return
	}
	tag.CommandID = -1
	writeJSON(w, http.StatusOK, s.newTagInfo(r, tag))
}
