package bot

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/disgo"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/lavaqueue-plugin"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybotgo/internal/otel"
	"github.com/kittybot-org/kittybotgo/service/bot/db/dbsqlc"
)

// The dashboard API mirrors the routes and responses of the Java KittyBot backend, so the website works against either.

func (b *Bot) startDashboard() {
	if b.Config.Dashboard.Port <= 0 {
		return
	}
	if b.Config.Bot.Secret == "" {
		slog.Warn("dashboard login is disabled, bot.secret is not set")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health_check", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("alive"))
	})
	mux.HandleFunc("GET /info", b.dashboardInfo)
	mux.HandleFunc("GET /shards", b.dashboardShards)
	mux.HandleFunc("GET /discord_login", b.dashboardDiscordLogin)
	mux.HandleFunc("GET /bot_invite", b.dashboardBotInvite)
	mux.HandleFunc("GET /discord_invite", b.dashboardDiscordInvite)
	mux.HandleFunc("GET /commands", b.dashboardCommands)
	mux.HandleFunc("POST /login", b.dashboardLogin)
	mux.HandleFunc("DELETE /login", b.dashboardLogout)
	mux.HandleFunc("GET /user/me", b.dashboardMe)
	mux.HandleFunc("POST /webhooks/votes/{botlist}", b.dashboardVote)
	mux.HandleFunc("GET /guilds", b.dashboardGuilds)
	mux.HandleFunc("GET /guilds/{guildId}/roles", b.dashboardRoles)
	mux.HandleFunc("GET /guilds/{guildId}/channels", b.dashboardChannels)
	mux.HandleFunc("GET /guilds/{guildId}/emotes", b.dashboardEmotes)
	mux.HandleFunc("GET /guilds/{guildId}/users", b.dashboardUsers)
	mux.HandleFunc("GET /guilds/{guildId}/invites", b.dashboardInvites)
	mux.HandleFunc("GET /guilds/{guildId}/tags", b.dashboardTags)
	mux.HandleFunc("POST /guilds/{guildId}/tags/{tagId}", b.dashboardPostTag)
	mux.HandleFunc("DELETE /guilds/{guildId}/tags/{tagId}", b.dashboardDeleteTag)
	mux.HandleFunc("GET /guilds/{guildId}/settings", b.dashboardGetSettings)
	mux.HandleFunc("POST /guilds/{guildId}/settings", b.dashboardPostSettings)

	b.httpServer = &http.Server{
		Addr:    fmt.Sprintf("%s:%d", b.Config.Dashboard.Host, b.Config.Dashboard.Port),
		Handler: otel.Handler(b.withCORS(mux), "dashboard"),
	}
	go func() {
		slog.Info("dashboard listening", slog.String("addr", b.httpServer.Addr))
		if err := b.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("dashboard stopped", tint.Err(err))
		}
	}()
}

func (b *Bot) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := b.Config.Dashboard.OriginURL
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (b *Bot) dashboardInfo(w http.ResponseWriter, r *http.Request) {
	shards, _ := b.remote.Shards(r.Context())
	users := 0
	for guild := range b.Discord.Caches.Guilds() {
		users += guild.MemberCount
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"shards": len(shards),
		"guilds": b.Discord.Caches.GuildsLen(),
		"users":  users,
		// The website shows this as the library version.
		"jda_version": "disgo " + disgo.Version,
		"players":     b.activePlayers(),
		"commands":    len(b.commands),
	})
}

func (b *Bot) dashboardShards(w http.ResponseWriter, r *http.Request) {
	shards, err := b.remote.Shards(r.Context())
	if err != nil {
		slog.Error("failed to load shard status", tint.Err(err))
		writeError(w, http.StatusBadGateway, "Failed to load shards")
		return
	}
	guilds := make(map[int]int, len(shards))
	if len(shards) > 0 {
		for guild := range b.Discord.Caches.Guilds() {
			guilds[int(uint64(guild.ID)>>22%uint64(len(shards)))]++
		}
	}
	payload := make([]map[string]any, 0, len(shards))
	for _, shard := range shards {
		payload = append(payload, map[string]any{
			"id":     shard.ID,
			"guilds": guilds[shard.ID],
			"status": shard.Status,
			"ping":   shard.LatencyMS,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"shards": payload})
}

func (b *Bot) dashboardDiscordLogin(w http.ResponseWriter, r *http.Request) {
	if _, ok := b.authorizedSession(r); ok {
		http.Redirect(w, r, b.Config.Dashboard.RedirectURL, http.StatusFound)
		return
	}
	state := randomToken()
	b.stateMu.Lock()
	b.states[state] = time.Now().Add(10 * time.Minute)
	b.stateMu.Unlock()
	http.Redirect(w, r, discord.AuthorizeURL(discord.QueryValues{
		"client_id":     b.Discord.ApplicationID.String(),
		"redirect_uri":  b.Config.Dashboard.RedirectURL,
		"response_type": "code",
		"scope":         string(discord.OAuth2ScopeIdentify) + " " + string(discord.OAuth2ScopeGuilds),
		"state":         state,
	}), http.StatusFound)
}

func (b *Bot) dashboardBotInvite(w http.ResponseWriter, r *http.Request) {
	target := b.Config.Dashboard.BotInviteURL
	if target == "" {
		target = discord.AuthorizeURL(discord.QueryValues{
			"client_id": b.Discord.ApplicationID.String(),
			"scope":     "bot applications.commands",
		})
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (b *Bot) dashboardDiscordInvite(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, b.Config.Dashboard.SupportInvite, http.StatusFound)
}

// commandCategories groups the commands like the website's commands page, with the Java bot's category names and icons.
var commandCategories = []struct {
	name     string
	emojiID  string
	commands []string
}{
	{"Information", "794598349634404422", []string{"info", "ping"}},
	{"Utilities", "794598350053310534", []string{"utility"}},
	{"Music", "794598349377372210", []string{"music", "queue", "history", "playlists", "liked-songs"}},
	{"Neko", "760947689511714836", []string{"neko"}},
	{"Admin", "794598347956289537", []string{"admin", "settings"}},
	{"Notification", "794598349348012093", []string{"notification"}},
	{"Tags", "794598349113786389", []string{"tags"}},
}

func (b *Bot) dashboardCommands(w http.ResponseWriter, _ *http.Request) {
	categoryOf := make(map[string]string)
	categories := make([]map[string]any, 0, len(commandCategories))
	for _, category := range commandCategories {
		for _, name := range category.commands {
			categoryOf[name] = category.name
		}
		categories = append(categories, map[string]any{
			"name":  category.name,
			"url":   strings.TrimSuffix(b.Config.Dashboard.OriginURL, "/") + "/commands#" + strings.ToLower(category.name),
			"emote": "https://cdn.discordapp.com/emojis/" + category.emojiID + ".png",
		})
	}

	commands := make([]map[string]any, 0, len(b.commands))
	for _, command := range b.commands {
		// Go through JSON, so options come out the way Discord and the Java bot describe them.
		raw, err := json.Marshal(command)
		if err != nil {
			continue
		}
		var data struct {
			Name                     string            `json:"name"`
			Description              string            `json:"description"`
			DefaultMemberPermissions *string           `json:"default_member_permissions"`
			Options                  []json.RawMessage `json:"options"`
		}
		if err = json.Unmarshal(raw, &data); err != nil {
			continue
		}
		entry := map[string]any{
			"name":        data.Name,
			"description": data.Description,
			"category":    categoryOf[data.Name],
			"permissions": permissionNames(data.DefaultMemberPermissions),
		}
		if len(data.Options) > 0 {
			entry["options"] = data.Options
		}
		commands = append(commands, entry)
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": categories, "commands": commands})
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

func (b *Bot) dashboardLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code  string `json:"code"`
		State string `json:"state"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Code == "" || body.State == "" {
		writeError(w, http.StatusUnauthorized, "State or code is invalid")
		return
	}
	b.stateMu.Lock()
	expiry, ok := b.states[body.State]
	delete(b.states, body.State)
	b.stateMu.Unlock()
	if !ok || time.Now().After(expiry) {
		writeError(w, http.StatusUnauthorized, "State invalid/expired. Please try again")
		return
	}
	token, err := b.Discord.Rest.GetAccessToken(b.Discord.ApplicationID, b.Config.Bot.Secret, body.Code, b.Config.Dashboard.RedirectURL)
	if err != nil {
		slog.Error("failed to exchange dashboard login code", tint.Err(err))
		writeError(w, http.StatusBadRequest, "Don't spam login")
		return
	}
	user, err := b.Discord.Rest.GetCurrentUser(token.AccessToken)
	if err != nil {
		slog.Error("failed to load dashboard login user", tint.Err(err))
		writeError(w, http.StatusForbidden, "Could not login")
		return
	}
	if err := b.Database.UpsertSession(r.Context(), dbsqlc.UpsertSessionParams{
		UserID:       int64(user.ID),
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		Expiration:   pgtype.Timestamp{Time: time.Now().Add(token.ExpiresIn), Valid: true},
	}); err != nil {
		slog.Error("failed to store dashboard session", tint.Err(err))
		writeError(w, http.StatusForbidden, "Could not login")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"token": signJWT(user.ID, b.Config.Dashboard.SigningKey)})
}

func (b *Bot) dashboardLogout(w http.ResponseWriter, r *http.Request) {
	userID, ok := b.authorizedUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "provided token is not valid")
		return
	}
	_ = b.Database.DeleteSession(r.Context(), int64(userID))
	w.WriteHeader(http.StatusOK)
}

func (b *Bot) dashboardMe(w http.ResponseWriter, r *http.Request) {
	session, ok := b.requireSession(w, r)
	if !ok {
		return
	}
	user, err := b.Discord.Rest.GetCurrentUser(session.AccessToken)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "Please login again")
		return
	}
	guilds, err := b.Discord.Rest.GetCurrentUserGuilds(session.AccessToken, 0, 0, 200, 0, false)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "Please login again")
		return
	}
	// Only the guilds the user can manage and the bot is in, like the Java bot.
	guildData := make([]map[string]any, 0, len(guilds))
	for _, guild := range guilds {
		if !guild.Owner && !guild.Permissions.Has(discord.PermissionAdministrator) {
			continue
		}
		if _, ok := b.Discord.Caches.Guild(guild.ID); !ok {
			continue
		}
		guildData = append(guildData, map[string]any{"id": guild.ID.String(), "name": guild.Name, "icon": guild.IconURL()})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":   user.Username,
		"id":     user.ID.String(),
		"icon":   user.EffectiveAvatarURL(),
		"guilds": guildData,
	})
}

// botList is a bot list that sends vote webhooks.
type botList struct {
	// voteCooldown is how often a user can vote there. A vote counts for one and a half cooldowns, like in the Java bot.
	voteCooldown time.Duration
	// userID reads the voter from the webhook body.
	userID func(body map[string]any) (snowflake.ID, error)
}

var botLists = map[string]botList{
	"top_gg":               {12 * time.Hour, voteUserField("user")},
	"botlist_space":        {24 * time.Hour, voteUserObject},
	"bots_for_discord_com": {24 * time.Hour, voteUserField("user")},
	"discord_boats":        {12 * time.Hour, voteUserObject},
	"discord_bot_list_com": {12 * time.Hour, voteUserField("id")},
	"discordservices_net":  {12 * time.Hour, voteUserObject},
}

func voteUserField(key string) func(map[string]any) (snowflake.ID, error) {
	return func(body map[string]any) (snowflake.ID, error) {
		return anyID(body[key])
	}
}

func voteUserObject(body map[string]any) (snowflake.ID, error) {
	user, _ := body["user"].(map[string]any)
	return anyID(user["id"])
}

func (b *Bot) dashboardVote(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("botlist")
	list, ok := botLists[name]
	if !ok {
		writeError(w, http.StatusNotFound, "botlist not found")
		return
	}
	token := b.Config.Dashboard.VoteTokens[name]
	if token == "" || !hmac.Equal([]byte(r.Header.Get("Authorization")), []byte(token)) {
		slog.Error("unauthorized vote webhook", slog.String("botlist", name))
		writeError(w, http.StatusUnauthorized, "You are not authorized to use this endpoint")
		return
	}
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid body")
		return
	}
	userID, err := list.userID(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid user")
		return
	}
	duration := list.voteCooldown * 3 / 2
	// top.gg counts weekend votes double.
	if weekend, _ := body["isWeekend"].(bool); weekend {
		duration *= 2
	}
	if err = b.Database.AddVote(r.Context(), dbsqlc.AddVoteParams{
		UserID:   int64(userID),
		Duration: pgtype.Interval{Microseconds: duration.Microseconds(), Valid: true},
	}); err != nil {
		slog.Error("failed to add vote", slog.String("botlist", name), tint.Err(err))
		writeError(w, http.StatusInternalServerError, "Failed to add vote")
		return
	}
	slog.Info("received vote", slog.String("botlist", name), slog.String("user_id", userID.String()))
	w.WriteHeader(http.StatusOK)
}

func (b *Bot) dashboardGuilds(w http.ResponseWriter, r *http.Request) {
	session, ok := b.requireSession(w, r)
	if !ok {
		return
	}
	if !slices.Contains(b.Config.Bot.DevIDs, snowflake.ID(session.UserID)) {
		writeError(w, http.StatusForbidden, "Only bot devs have access to this")
		return
	}
	guilds := make([]map[string]any, 0, b.Discord.Caches.GuildsLen())
	for guild := range b.Discord.Caches.Guilds() {
		entry := map[string]any{
			"id":           guild.ID.String(),
			"name":         guild.Name,
			"icon":         guild.IconURL(),
			"count":        guild.MemberCount,
			"owner":        guild.OwnerID.String(),
			"plays_music":  false,
			"queue_size":   0,
			"history_size": 0,
		}
		if player := b.Lavalink.ExistingPlayer(guild.ID); player != nil && player.Track != nil {
			entry["plays_music"] = true
			if queue, err := lavaqueue.GetQueue(r.Context(), player.Node, guild.ID); err == nil {
				entry["queue_size"] = len(queue.Tracks)
			}
			if history, err := lavaqueue.GetHistory(r.Context(), player.Node, guild.ID); err == nil {
				entry["history_size"] = len(history)
			}
		}
		guilds = append(guilds, entry)
	}
	writeJSON(w, http.StatusOK, map[string]any{"guilds": guilds})
}

func (b *Bot) dashboardRoles(w http.ResponseWriter, r *http.Request) {
	guildID, ok := b.guildParam(w, r)
	if !ok {
		return
	}
	roles, err := b.Discord.Rest.GetRoles(guildID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to load roles")
		return
	}
	payload := make([]map[string]any, 0, len(roles))
	for _, role := range roles {
		// Leave out @everyone.
		if role.ID == guildID {
			continue
		}
		payload = append(payload, map[string]any{"id": role.ID.String(), "name": role.Name, "color": hexColor(role.Color)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": payload})
}

func (b *Bot) dashboardChannels(w http.ResponseWriter, r *http.Request) {
	guildID, ok := b.guildParam(w, r)
	if !ok {
		return
	}
	channels, err := b.Discord.Rest.GetGuildChannels(guildID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to load channels")
		return
	}
	payload := make([]map[string]any, 0, len(channels))
	for _, channel := range channels {
		// Only text channels, which includes announcement channels like in the Java bot.
		if channel.Type() != discord.ChannelTypeGuildText && channel.Type() != discord.ChannelTypeGuildNews {
			continue
		}
		payload = append(payload, map[string]any{"id": channel.ID().String(), "name": channel.Name()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": payload})
}

func (b *Bot) dashboardEmotes(w http.ResponseWriter, r *http.Request) {
	guildID, ok := b.guildParam(w, r)
	if !ok {
		return
	}
	emojis, err := b.Discord.Rest.GetEmojis(guildID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to load emotes")
		return
	}
	payload := make([]map[string]any, 0, len(emojis))
	for _, emoji := range emojis {
		format := discord.FileFormatPNG
		if emoji.Animated {
			format = discord.FileFormatGIF
		}
		payload = append(payload, map[string]any{"id": emoji.ID.String(), "name": emoji.Name, "url": emoji.URL(discord.WithFormat(format))})
	}
	writeJSON(w, http.StatusOK, map[string]any{"emotes": payload})
}

// maxDashboardMembers caps how many members the users route loads, 1000 per request.
const maxDashboardMembers = 10000

func (b *Bot) dashboardUsers(w http.ResponseWriter, r *http.Request) {
	guildID, ok := b.guildParam(w, r)
	if !ok {
		return
	}
	roles, err := b.Discord.Rest.GetRoles(guildID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to load users")
		return
	}
	rolesByID := make(map[snowflake.ID]discord.Role, len(roles))
	for _, role := range roles {
		rolesByID[role.ID] = role
	}

	// Listing members needs the Server Members intent enabled in the developer portal.
	var members []discord.Member
	var after snowflake.ID
	for len(members) < maxDashboardMembers {
		page, err := b.Discord.Rest.GetMembers(guildID, 1000, after)
		if rest.IsJSONErrorCode(err, rest.JSONErrorCodeMissingAccess) {
			// Without the intent there is no member list. The website only uses it for the ignored users picker,
			// but loads the whole page at once, so answer with no users instead of failing it.
			writeJSON(w, http.StatusOK, map[string]any{"users": []any{}})
			return
		}
		if err != nil {
			slog.Error("failed to load dashboard users", slog.String("guild_id", guildID.String()), tint.Err(err))
			writeError(w, http.StatusBadGateway, "Failed to load users")
			return
		}
		members = append(members, page...)
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].User.ID
	}

	payload := make([]map[string]any, 0, len(members))
	for _, member := range members {
		payload = append(payload, map[string]any{
			"id":    member.User.ID.String(),
			"name":  member.User.Tag(),
			"url":   member.User.EffectiveAvatarURL(),
			"color": memberColor(member, rolesByID),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": payload})
}

// memberColor returns the color of the member's highest colored role, as the Discord client shows it.
func memberColor(member discord.Member, roles map[snowflake.ID]discord.Role) string {
	var top *discord.Role
	for _, roleID := range member.RoleIDs {
		role, ok := roles[roleID]
		if !ok || role.Color == 0 {
			continue
		}
		if top == nil || role.Position > top.Position {
			top = &role
		}
	}
	if top == nil {
		return ""
	}
	return hexColor(top.Color)
}

func (b *Bot) dashboardInvites(w http.ResponseWriter, r *http.Request) {
	guildID, ok := b.guildParam(w, r)
	if !ok {
		return
	}
	invites, err := b.Discord.Rest.GetGuildInvites(guildID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to load invites")
		return
	}
	payload := make([]map[string]any, 0, len(invites))
	for _, invite := range invites {
		var userID int64
		if invite.Inviter != nil {
			userID = int64(invite.Inviter.ID)
		}
		payload = append(payload, map[string]any{"code": invite.Code, "user_id": userID, "uses": invite.Uses})
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": payload})
}

func (b *Bot) dashboardTags(w http.ResponseWriter, r *http.Request) {
	guildID, ok := b.guildParam(w, r)
	if !ok {
		return
	}
	tags, err := b.Database.ListTags(r.Context(), int64(guildID))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load tags")
		return
	}
	payload := make([]map[string]any, 0, len(tags))
	for _, tag := range tags {
		payload = append(payload, map[string]any{
			"id":         tag.ID,
			"name":       tag.Name,
			"content":    tag.Content,
			"user_id":    tag.UserID,
			"guild_id":   tag.GuildID,
			"created_at": tag.CreatedAt.Time.Unix(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": payload})
}

func (b *Bot) dashboardPostTag(w http.ResponseWriter, r *http.Request) {
	guildID, ok := b.guildParam(w, r)
	if !ok {
		return
	}
	tagID, ok := tagParam(w, r)
	if !ok {
		return
	}
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Please provide a valid name, content or userId")
		return
	}
	name, _ := body["name"].(string)
	content, _ := body["content"].(string)
	userID, err := anyID(body["user_id"])
	if strings.TrimSpace(name) == "" || strings.TrimSpace(content) == "" || err != nil {
		writeError(w, http.StatusBadRequest, "Please provide a valid name, content or userId")
		return
	}

	tag, err := b.Database.GetTagByID(r.Context(), dbsqlc.GetTagByIDParams{GuildID: int64(guildID), ID: tagID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Error while updating tag")
		return
	}
	commandID, err := b.Database.EditTagByID(r.Context(), dbsqlc.EditTagByIDParams{
		GuildID: int64(guildID),
		ID:      tagID,
		Name:    name,
		Content: content,
		UserID:  int64(userID),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Error while updating tag")
		return
	}
	// A published tag is also a slash command, which has to follow the new name.
	if commandID > 0 && name != tag.Name {
		if _, err = b.Discord.Rest.UpdateGuildCommand(b.Discord.ApplicationID, guildID, snowflake.ID(commandID), discord.SlashCommandUpdate{Name: &name}); err != nil {
			slog.Error("failed to rename tag command", slog.Int64("tag_id", tagID), tint.Err(err))
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]any{})
}

func (b *Bot) dashboardDeleteTag(w http.ResponseWriter, r *http.Request) {
	guildID, ok := b.guildParam(w, r)
	if !ok {
		return
	}
	tagID, ok := tagParam(w, r)
	if !ok {
		return
	}
	commandID, err := b.Database.DeleteTagByID(r.Context(), dbsqlc.DeleteTagByIDParams{GuildID: int64(guildID), ID: tagID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Error while deleting tag")
		return
	}
	if commandID > 0 {
		if err = b.Discord.Rest.DeleteGuildCommand(b.Discord.ApplicationID, guildID, snowflake.ID(commandID)); err != nil {
			slog.Error("failed to delete tag command", slog.Int64("tag_id", tagID), tint.Err(err))
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]any{})
}

func (b *Bot) dashboardGetSettings(w http.ResponseWriter, r *http.Request) {
	guildID, ok := b.guildParam(w, r)
	if !ok {
		return
	}
	settings, err := b.guild(r.Context(), guildID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to load settings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"announcement_channel_id": idString(settings.AnnouncementChannelID),
		"join_messages_enabled":   settings.JoinMessagesEnabled,
		"join_message":            settings.JoinMessage,
		"leave_messages_enabled":  settings.LeaveMessagesEnabled,
		"leave_message":           settings.LeaveMessage,
		"nsfw_enabled":            settings.NsfwEnabled,
		"dj_role_id":              idString(settings.DjRoleID),
		"role_saver_enabled":      settings.RoleSaverEnabled,
		// The Go bot dropped these features. They keep the values of a guild that never set them, so the website still renders.
		"stream_announcement_channel_id": "-1",
		"stream_announcement_message":    "",
		"request_channel_id":             "-1",
		"requests_enabled":               false,
		"log_channel_id":                 "-1",
		"log_messages_enabled":           false,
		"inactive_role_id":               "-1",
		"inactive_duration":              0,
		"snipes_enabled":                 false,
		"snipe_disabled_channels":        []string{},
		"bot_disabled_channels":          []string{},
		"bot_ignored_users":              []string{},
		"self_assignable_role_groups":    []any{},
		"invite_roles":                   []any{},
	})
}

func (b *Bot) dashboardPostSettings(w http.ResponseWriter, r *http.Request) {
	guildID, ok := b.guildParam(w, r)
	if !ok {
		return
	}
	var payload map[string]any
	if err := decodeJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid body")
		return
	}
	// Settings of dropped features are ignored, like the Java bot ignored the ones it couldn't save yet.
	for _, key := range []string{
		"announcement_channel_id",
		"join_message",
		"join_messages_enabled",
		"leave_message",
		"leave_messages_enabled",
		"nsfw_enabled",
		"dj_role_id",
		"role_saver_enabled",
	} {
		value, exists := payload[key]
		if !exists {
			continue
		}
		parsed, ok := settingValue(key, value)
		if !ok {
			continue
		}
		if err := b.Database.SetGuildColumn(r.Context(), int64(guildID), key, parsed); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to save settings")
			return
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]any{})
}

// guildParam checks the guild in the path and that the user may manage it: the bot has to be in it,
// and the user has to be a bot dev or an administrator there.
func (b *Bot) guildParam(w http.ResponseWriter, r *http.Request) (snowflake.ID, bool) {
	session, ok := b.requireSession(w, r)
	if !ok {
		return 0, false
	}
	guildID, err := snowflake.Parse(r.PathValue("guildId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Please provide a valid guild id")
		return 0, false
	}
	if _, ok = b.Discord.Caches.Guild(guildID); !ok {
		writeError(w, http.StatusNotFound, "Guild not found")
		return 0, false
	}
	userID := snowflake.ID(session.UserID)
	if slices.Contains(b.Config.Bot.DevIDs, userID) {
		return guildID, true
	}
	perms, err := b.Discord.Rest.GetGuildMemberPermissions(guildID, userID)
	if err != nil {
		writeError(w, http.StatusNotFound, "I could not find you in that guild")
		return 0, false
	}
	if !perms.Has(discord.PermissionAdministrator) {
		writeError(w, http.StatusForbidden, "You have no permission for this guild")
		return 0, false
	}
	return guildID, true
}

func tagParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	tagID, err := strconv.ParseInt(r.PathValue("tagId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "Invalid tag id")
		return 0, false
	}
	return tagID, true
}

// requireSession answers with 401 unless the request carries a valid token of a logged in user.
func (b *Bot) requireSession(w http.ResponseWriter, r *http.Request) (dbsqlc.Session, bool) {
	if _, ok := b.authorizedUser(r); !ok {
		writeError(w, http.StatusUnauthorized, "provided token is not valid")
		return dbsqlc.Session{}, false
	}
	session, ok := b.authorizedSession(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Invalid token")
		return dbsqlc.Session{}, false
	}
	return session, true
}

func (b *Bot) authorizedSession(r *http.Request) (dbsqlc.Session, bool) {
	userID, ok := b.authorizedUser(r)
	if !ok {
		return dbsqlc.Session{}, false
	}
	session, err := b.Database.GetSession(r.Context(), int64(userID))
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			slog.Error("failed to load dashboard session", tint.Err(err))
		}
		return dbsqlc.Session{}, false
	}
	return session, true
}

func (b *Bot) authorizedUser(r *http.Request) (snowflake.ID, bool) {
	token := strings.TrimSpace(r.Header.Get("Authorization"))
	token = strings.TrimPrefix(token, "Bearer ")
	userID, ok := parseJWT(token, b.Config.Dashboard.SigningKey)
	return userID, ok
}

// activePlayers counts the players that are playing a track.
func (b *Bot) activePlayers() int {
	count := 0
	for player := range b.Lavalink.Players() {
		if player.Track != nil {
			count++
		}
	}
	return count
}

// hexColor formats a role color like the Java bot: "#rrggbb", or empty for no color.
func hexColor(color int) string {
	if color == 0 {
		return ""
	}
	return fmt.Sprintf("#%06x", color)
}

// anyID reads a snowflake that a JSON body sends as a string or a number.
func anyID(value any) (snowflake.ID, error) {
	switch typed := value.(type) {
	case string:
		return snowflake.Parse(typed)
	case json.Number:
		return snowflake.Parse(typed.String())
	}
	return 0, fmt.Errorf("invalid id %v", value)
}

func idString(id int64) string {
	return strconv.FormatInt(id, 10)
}

func settingValue(key string, value any) (any, bool) {
	switch key {
	case "announcement_channel_id", "dj_role_id":
		switch typed := value.(type) {
		case string:
			parsed, err := strconv.ParseInt(typed, 10, 64)
			return parsed, err == nil
		case json.Number:
			parsed, err := typed.Int64()
			return parsed, err == nil
		}
	case "join_message", "leave_message":
		text, ok := value.(string)
		return text, ok
	case "join_messages_enabled", "leave_messages_enabled", "nsfw_enabled", "role_saver_enabled":
		enabled, ok := value.(bool)
		return enabled, ok
	}
	return nil, false
}

// decodeJSON decodes the request body, keeping numbers exact: snowflakes don't fit in a float64.
func decodeJSON(r *http.Request, v any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	return decoder.Decode(v)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// writeError answers in the JSON error format of Javalin, which the Java bot's errors came in.
func writeError(w http.ResponseWriter, status int, title string) {
	writeJSON(w, status, map[string]any{
		"title":   title,
		"status":  status,
		"type":    "",
		"details": map[string]any{},
	})
}

func signJWT(userID snowflake.ID, key string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"sub":"%s","iat":%d}`, userID, time.Now().Unix())))
	return header + "." + payload + "." + signHS256(header+"."+payload, key)
}

func parseJWT(token string, key string) (snowflake.ID, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || signHS256(parts[0]+"."+parts[1], key) != parts[2] {
		return 0, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return 0, false
	}
	var body struct {
		Subject string `json:"sub"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return 0, false
	}
	id, err := snowflake.Parse(body.Subject)
	return id, err == nil
}

func signHS256(message string, key string) string {
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write([]byte(message))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func randomToken() string {
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}
