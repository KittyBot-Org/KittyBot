package backend

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/commandinfo"
	"github.com/kittybot-org/kittybot/internal/logwebhook"
)

// Link previews: the website is a single page app, so the backend writes each page's preview into the app shell.
// Every site reads the Open Graph tags. Discord also reads a component embed, which is a Components V2 container with
// collapsibles and menus: https://docs.discord.com/developers/link-previews/component-embeds

const (
	// embedLimit is the most bytes Discord reads of a component embed.
	embedLimit = 3000
	// embedComponents is the most components a component embed may have, the container included.
	embedComponents = 40
	// previewTimeout is how long a preview waits for the bot, Discord or the database. Discord gives up on a link after 10s.
	previewTimeout = 4 * time.Second
	brandColor     = 0x5c5fea
	brandName      = "KittyBot"
	brandTagline   = "Music, tags and moderation for your Discord server. Free and open source."
)

// previewBots are parts of the user agents of the services that fetch links for previews. Only they get previews with
// commands, status, playlists and a component embed; browsers get the page's plain tags and never wait for anything.
var previewBots = []string{
	"discordbot", "twitterbot", "slackbot", "facebookexternalhit", "telegrambot", "whatsapp", "linkedinbot",
	"embedly", "mastodon", "bluesky", "redditbot", "skypeuripreview", "iframely", "synapse", "googlebot", "bingbot",
}

func isPreviewBot(r *http.Request) bool {
	agent := strings.ToLower(r.UserAgent())
	for _, bot := range previewBots {
		if strings.Contains(agent, bot) {
			return true
		}
	}
	return false
}

// linkPreview is what a link to a page shows.
type linkPreview struct {
	Title       string
	Description string
	// Image is an absolute URL. Empty means the social media preview.
	Image string
	// Embed builds the component embed. Higher levels leave out more, until it fits Discord's limits. It returns false
	// when there is nothing left to leave out. nil means no component embed.
	Embed func(level int) (discord.ContainerComponent, bool)
}

// pageHead returns the link preview tags for the page r asks for.
func (s *Server) pageHead(r *http.Request) []byte {
	preview := s.pagePreview(r, isPreviewBot(r))
	pageURL := s.Config.Backend.PublicURL + path.Clean("/"+r.URL.Path)
	if pageURL == s.Config.Backend.PublicURL+"/" {
		pageURL = s.Config.Backend.PublicURL
	}

	var b bytes.Buffer
	meta := func(attribute string, key string, value string) {
		if value != "" {
			fmt.Fprintf(&b, `<meta %s="%s" content="%s">`, attribute, key, html.EscapeString(value))
		}
	}
	meta("property", "og:site_name", brandName)
	meta("property", "og:type", "website")
	meta("property", "og:title", preview.Title)
	meta("property", "og:description", preview.Description)
	meta("property", "og:url", pageURL)
	if preview.Image == "" {
		// Link previews need the image's full address; Discord and Twitter skip relative ones.
		meta("property", "og:image", s.Config.Backend.PublicURL+"/SocialMediaPreview.png")
		meta("property", "og:image:width", "1200")
		meta("property", "og:image:height", "630")
		meta("name", "twitter:card", "summary_large_image")
		meta("name", "twitter:image", s.Config.Backend.PublicURL+"/SocialMediaPreview.png")
	} else {
		meta("property", "og:image", preview.Image)
		meta("name", "twitter:card", "summary")
		meta("name", "twitter:image", preview.Image)
	}
	if preview.Embed != nil {
		if embed := fitEmbed(preview.Embed); embed != nil {
			b.WriteString(`<script id="discord:component-embed" type="application/json">`)
			b.Write(embed)
			b.WriteString(`</script>`)
		}
	}
	return b.Bytes()
}

// fitEmbed returns the first level of the embed that fits Discord's limits, nil if none does.
func fitEmbed(build func(level int) (discord.ContainerComponent, bool)) []byte {
	for level := 0; level < 10; level++ {
		container, more := build(level)
		data, err := marshalEmbed(container)
		if err == nil && len(data) <= embedLimit && countComponents(container) <= embedComponents {
			return data
		}
		if !more {
			break
		}
	}
	return nil
}

// marshalEmbed encodes a component embed to put into a <script>. JSON only has < in strings, where \u003c means the
// same, and without it no text can end the script early.
func marshalEmbed(container discord.ContainerComponent) ([]byte, error) {
	// Discord reads nothing but the url of a media item; disgo would also write its zero flags.
	data, err := json.Marshal(struct {
		Component discord.ContainerComponent `json:"component"`
	}{container}, json.OmitZeroStructFields(true))
	if err != nil {
		return nil, err
	}
	return bytes.ReplaceAll(data, []byte("<"), []byte(`\u003c`)), nil
}

// pagePreview picks the preview of a page. Without live, it asks nobody and builds no component embed, so browsers
// get the page right away.
func (s *Server) pagePreview(r *http.Request, live bool) linkPreview {
	ctx, cancel := context.WithTimeout(r.Context(), previewTimeout)
	defer cancel()

	var ic icons
	var ids commandIDs
	if live {
		ic = s.loadIcons(ctx)
		ids = s.loadCommandIDs(ctx)
	}
	parts := strings.Split(strings.Trim(path.Clean("/"+r.URL.Path), "/"), "/")
	var preview linkPreview
	switch {
	case parts[0] == "":
		preview = s.homePreview(ic, ids)
	case parts[0] == "commands" && len(parts) == 1:
		preview = s.commandsPreview(ic, ids, r.URL.Query().Get("category"))
	case parts[0] == "status" && len(parts) == 1:
		preview = s.statusPreview(live, ic)
	case parts[0] == "privacy" && len(parts) == 1:
		preview = s.privacyPreview(ic)
	case parts[0] == "playlists" && len(parts) == 3 && parts[1] == "shared":
		preview = s.sharedPlaylistPreview(ctx, r, live, ic, ids, parts[2])
	default:
		// The pages behind the login (/dev, /guilds and /player) and unknown paths show the home page's preview.
		preview = s.homePreview(ic, ids)
	}
	if !live {
		preview.Embed = nil
	}
	return preview
}

// icons are the IDs of the bot's application emojis by name. The bot uploads them from service/bot/ui/emojis, so
// the backend only looks them up. Missing ones are left out.
type icons map[string]snowflake.ID

func (s *Server) loadIcons(ctx context.Context) icons {
	ic, err := s.emojis.Get("", func() (icons, error) {
		emojis, err := s.Rest.GetApplicationEmojis(s.ApplicationID, rest.WithCtx(ctx))
		if err != nil {
			return nil, err
		}
		ic := make(icons, len(emojis))
		for _, emoji := range emojis {
			ic[emoji.Name] = emoji.ID
		}
		return ic, nil
	})
	if err != nil {
		slog.ErrorContext(ctx, "failed to get application emojis for a link preview", tint.Err(err))
	}
	return ic
}

// commandIDs are the IDs Discord gave the bot's slash commands by name, which mentions need. Missing ones are written
// as plain text.
type commandIDs map[string]snowflake.ID

func (s *Server) loadCommandIDs(ctx context.Context) commandIDs {
	ids, err := s.commandIDs.Get("", func() (commandIDs, error) {
		commands, err := s.Rest.GetGlobalCommands(s.ApplicationID, false, rest.WithCtx(ctx))
		if err != nil {
			return nil, err
		}
		ids := make(commandIDs, len(commands))
		for _, command := range commands {
			if command.Type() == discord.ApplicationCommandTypeSlash {
				ids[command.Name()] = command.ID()
			}
		}
		return ids, nil
	})
	if err != nil {
		slog.ErrorContext(ctx, "failed to get command ids for a link preview", tint.Err(err))
	}
	return ids
}

// mention writes a slash command as a mention Discord lets people click to use it, or as /name without its ID.
func (ids commandIDs) mention(name string) string {
	if id, ok := ids[name]; ok {
		return "</" + name + ":" + id.String() + ">"
	}
	return "`/" + name + "`"
}

// text returns the emoji as message markup with a space after it, or nothing.
func (ic icons) text(name string) string {
	if id, ok := ic[name]; ok {
		return "<:" + name + ":" + id.String() + "> "
	}
	return ""
}

// emoji returns the emoji for a button or menu item, or nil.
func (ic icons) emoji(name string) *discord.ComponentEmoji {
	if id, ok := ic[name]; ok {
		return &discord.ComponentEmoji{ID: id, Name: name}
	}
	return nil
}

// Names of the application emojis, see service/bot/ui/emojis.go.
const (
	iconAdd        = "kb_i_add"
	iconMusic      = "kb_i_music"
	iconPlay       = "kb_i_play"
	iconLike       = "kb_i_like"
	iconClear      = "kb_i_clear"
	iconDashboard  = "kb_i_dashboard"
	iconCommands   = "kb_i_commands"
	iconHeadphones = "kb_i_headphones"
	iconStatus     = "kb_i_status"
	iconLock       = "kb_i_lock"
	iconChat       = "kb_i_chat"
	iconCode       = "kb_i_code"
	iconShield     = "kb_i_shield"
	iconTag        = "kb_i_tag"
	iconDoor       = "kb_i_door"
	iconSparkle    = "kb_i_sparkle"
	iconOnline     = "kb_i_online"
	iconOffline    = "kb_i_offline"
	iconWarning    = "kb_i_warning"
	iconUser       = "kb_i_user"
	iconHome       = "kb_i_home"
	iconBlock      = "kb_i_block"
	iconSettings   = "kb_i_settings"
	iconPlaylist   = "kb_i_playlist"
)

// iconLines writes one line per entry of emoji, bold title and text.
func iconLines(ic icons, entries ...[3]string) string {
	lines := make([]string, len(entries))
	for i, entry := range entries {
		lines[i] = ic.text(entry[0]) + "**" + entry[1] + "** · " + entry[2]
	}
	return strings.Join(lines, "\n")
}

// header is the top of the component embeds besides the home page's: the page's title and text next to the kitty.
func (s *Server) header(ic icons, icon string, title string, lines ...string) discord.SectionComponent {
	return section(thumbnail(s.Config.Backend.PublicURL+"/KittyBot.png", brandName), "# "+ic.text(icon)+title, strings.Join(lines, "\n"))
}

// footer holds the buttons at the bottom of a component embed, with the main one first.
func (s *Server) footer(ic icons, primary discord.ButtonComponent) []discord.ContainerSubComponent {
	return []discord.ContainerSubComponent{
		discord.NewSmallSeparator(),
		discord.NewActionRow(primary, linkButton(ic, "Add to Discord", iconAdd, s.Config.Backend.PublicURL+"/invite")),
	}
}

// moreMenu links to everything else on the website, and to supporting KittyBot. short leaves out the descriptions.
// compact leaves out the web player, which needs a login, and the privacy page, which every page links to.
func (s *Server) moreMenu(ic icons, short bool, compact bool) discord.OverflowMenuComponent {
	site := s.Config.Backend.PublicURL
	pages := discord.OverflowMenuGroup{Label: "Website", Components: []discord.MenuActionItemComponent{
		menuLink(ic, "Commands", "Every command and what it does", iconCommands, site+"/commands"),
	}}
	if !compact {
		pages.Components = append(pages.Components, menuLink(ic, "Web player", "Control the music from your browser", iconHeadphones, site+"/player"))
	}
	pages.Components = append(pages.Components, menuLink(ic, "Status", "How the bot, shards and nodes are doing", iconStatus, site+"/status"))
	if !compact {
		pages.Components = append(pages.Components, menuLink(ic, "Privacy", "What KittyBot stores and why", iconLock, site+"/privacy"))
	}
	groups := []discord.OverflowMenuGroup{pages}
	var community []discord.MenuActionItemComponent
	if s.Config.Links.SupportInvite != "" {
		community = append(community, menuLink(ic, "Support server", "Ask for help or share an idea", iconChat, site+"/support"))
	}
	for _, vote := range s.Config.Links.Votes() {
		if len(pages.Components)+len(community) >= 7 {
			break
		}
		community = append(community, menuLink(ic, "Vote on "+vote.Name, "Help others find KittyBot", iconLike, vote.URL))
	}
	if s.Config.Links.SourceURL != "" && len(pages.Components)+len(community) < 8 {
		community = append(community, menuLink(ic, "Source code", "KittyBot is open source", iconCode, s.Config.Links.SourceURL))
	}
	if len(community) > 0 {
		groups = append(groups, discord.OverflowMenuGroup{Label: "Community", Components: community})
	}
	if short {
		for _, group := range groups {
			for i := range group.Components {
				group.Components[i].Description = ""
			}
		}
	}
	return discord.NewOverflowMenu(groups...)
}

// musicPitch is the line next to the home page's menu. The banner says what KittyBot is for; this says what its music
// does.
const musicPitch = "Play songs from Spotify, YouTube, SoundCloud and more. Follow along with synced lyrics, skip sponsor segments, and control it all from the web player."

var features = [][3]string{
	{iconMusic, "Music", "YouTube, Spotify, SoundCloud and more, with playlists"},
	{iconHeadphones, "Web player", "search, queue, skip and seek from your browser"},
	{iconShield, "Moderation", "reports and AutoMod hits in one place"},
	{iconTag, "Tags", "saved messages, also as their own slash commands"},
	{iconDoor, "Join & leave messages", "greetings, goodbyes and saved roles"},
	{iconSparkle, "Easy & free", "slash commands only, and 100% free"},
}

// homePreview leads with the banner and keeps the rest short: a line next to a menu of links, the commands by category
// behind collapsibles, and the buttons that matter.
func (s *Server) homePreview(ic icons, ids commandIDs) linkPreview {
	return linkPreview{Title: brandName, Description: brandTagline, Embed: s.homeEmbed(ic, ids, botCommands())}
}

// homeEmbed is the home page's component embed. Without commands, it says what KittyBot does instead.
func (s *Server) homeEmbed(ic icons, ids commandIDs, commands []rawCommand) func(level int) (discord.ContainerComponent, bool) {
	site := s.Config.Backend.PublicURL
	return func(level int) (discord.ContainerComponent, bool) {
		// Level 1 drops the menu's descriptions, level 2 the commands' too, level 3 the Commands button, which the menu
		// has as well, level 4 the web player and privacy page from the menu, and level 5 the mentions.
		mentions := ids
		if level >= 5 {
			mentions = nil
		}
		groups, _ := commandGroups(commands, mentions, level >= 2, "")
		if len(groups) == 0 {
			groups = []discord.CollapsibleItem{collapsibleItem("What KittyBot can do", "Music, a web player, moderation, tags and more", iconLines(ic, features...))}
		}
		buttons := []discord.ActionRowSubComponent{
			linkButton(ic, "Add to Discord", iconAdd, site+"/invite"),
			linkButton(ic, "Dashboard", iconDashboard, site+"/guilds"),
		}
		if level < 3 {
			buttons = append(buttons, linkButton(ic, "Commands", iconCommands, site+"/commands"))
		}
		return container(
			gallery(site+"/KittyBotBanner.gif", "KittyBot: music, tags and moderation for your server"),
			section(s.moreMenu(ic, level >= 1, level >= 4), musicPitch),
			discord.NewCollapsible(groups...),
			discord.NewActionRow(buttons...),
		), level < 5
	}
}

func (s *Server) commandsPreview(ic icons, ids commandIDs, category string) linkPreview {
	return linkPreview{
		Title:       "Commands · KittyBot",
		Description: "Every KittyBot command, sorted by what it is for: music, tags, moderation, utilities and the bot itself.",
		Embed:       s.commandsEmbed(ic, ids, botCommands(), category),
	}
}

// commandGroups puts the commands into one collapsible item per category, with the category open open. Slash commands
// are mentions where ids has them. short leaves out the descriptions. total is how many commands there are.
func commandGroups(commands []rawCommand, ids commandIDs, short bool, open string) (groups []discord.CollapsibleItem, total int) {
	byName := make(map[string]rawCommand, len(commands))
	for _, command := range commands {
		byName[command.Name] = command
	}
	for _, info := range commandinfo.Categories {
		var lines []string
		for _, name := range info.Commands {
			command, ok := byName[name]
			if !ok {
				continue
			}
			// Message and user commands can't be mentioned; they are in the Apps menu.
			label := "`" + name + "`"
			if command.Type == discord.ApplicationCommandTypeSlash {
				label = ids.mention(name)
			}
			description := command.Description
			if description == "" {
				description = commandinfo.ContextDescriptions[command.Name]
			}
			if !short && description != "" {
				label += " " + logwebhook.Escape(description)
			}
			lines = append(lines, label)
		}
		if len(lines) == 0 {
			continue
		}
		total += len(lines)
		separator := "\n"
		if short {
			separator = " · "
		}
		groups = append(groups, collapsibleItem(info.Name, plural(len(lines), "command"), strings.Join(lines, separator)).
			WithExpanded(strings.EqualFold(info.Name, open)))
	}
	return groups, total
}

// commandsEmbed lists the commands by category, with category open.
func (s *Server) commandsEmbed(ic icons, ids commandIDs, commands []rawCommand, category string) func(level int) (discord.ContainerComponent, bool) {
	pageURL := s.Config.Backend.PublicURL + "/commands"
	return func(level int) (discord.ContainerComponent, bool) {
		// Level 1 drops the descriptions, level 2 the mentions too.
		mentions := ids
		if level >= 2 {
			mentions = nil
		}
		groups, total := commandGroups(commands, mentions, level >= 1, category)
		title := "Commands"
		if category != "" {
			title = "Commands · " + logwebhook.Escape(category)
		}
		children := []discord.ContainerSubComponent{
			s.header(ic, iconCommands, title, fmt.Sprintf("**%d** commands in **%d** categories.", total, len(groups))),
		}
		if len(groups) > 0 {
			children = append(children, discord.NewCollapsible(groups...))
		}
		children = append(children, s.footer(ic, linkButton(ic, "All commands", iconCommands, pageURL))...)
		return container(children...), level < 2
	}
}

func (s *Server) statusPreview(live bool, ic icons) linkPreview {
	preview := linkPreview{Title: "Status · KittyBot", Description: "How KittyBot's bot, gateway, shards and music nodes are doing right now."}
	if !live {
		return preview
	}
	status, _ := s.status.Get("", func() (serviceStatus, error) { return s.loadStatus(), nil })
	var allGood bool
	preview.Embed, allGood = s.statusEmbed(ic, status)
	if allGood {
		preview.Description = "All systems are running."
	} else {
		preview.Description = "Some parts of KittyBot have problems right now."
	}
	return preview
}

// statusEmbed sums up status. allGood is whether everything runs.
func (s *Server) statusEmbed(ic icons, status serviceStatus) (embed func(level int) (discord.ContainerComponent, bool), allGood bool) {
	connected := 0
	for _, shard := range status.Shards {
		if shardReady(shard) {
			connected++
		}
	}
	onlineNodes := 0
	for _, node := range status.Nodes {
		if node.Online {
			onlineNodes++
		}
	}
	allGood = status.Bot.Online && status.Gateway.Online && connected == len(status.Shards) && onlineNodes == len(status.Nodes)
	return func(level int) (discord.ContainerComponent, bool) {
		summary := ic.text(iconOnline) + "All systems are running"
		accent := 0x23a55a
		if !allGood {
			summary, accent = ic.text(iconWarning)+"Some parts have problems", 0xf0b232
		}
		parts := []string{
			partLine(ic, "Website", status.Website, ""),
			partLine(ic, "Bot", status.Bot, plural(status.Bots, "bot")),
			partLine(ic, "Gateway", status.Gateway, fmt.Sprintf("%d/%d shards connected", connected, len(status.Shards))),
		}
		var items []discord.CollapsibleItem
		if len(status.Nodes) > 0 {
			var lines []string
			for _, node := range status.Nodes {
				line := upIcon(ic, node.Online) + "**" + logwebhook.Escape(node.Name) + "**"
				if node.Online && level == 0 {
					line += fmt.Sprintf(" · %d ms · %s", node.Ping, plural(node.Players, "player"))
				}
				lines = append(lines, line)
			}
			items = append(items, collapsibleItem("Music nodes", fmt.Sprintf("%d of %d online", onlineNodes, len(status.Nodes)), strings.Join(lines, "\n")))
		}
		if len(status.Shards) > 0 {
			counts := map[string]int{}
			var order []string
			for _, shard := range status.Shards {
				name := strings.ToLower(shard.Status)
				if shard.NoBot {
					name = "no bot"
				}
				if counts[name] == 0 {
					order = append(order, name)
				}
				counts[name]++
			}
			var lines []string
			for _, name := range order {
				lines = append(lines, fmt.Sprintf("%s**%d** %s", upIcon(ic, name == "ready"), counts[name], logwebhook.Escape(name)))
			}
			items = append(items, collapsibleItem("Shards", fmt.Sprintf("%d of %d connected", connected, len(status.Shards)), strings.Join(lines, "\n")).WithExpanded(connected != len(status.Shards)))
		}
		children := []discord.ContainerSubComponent{
			s.header(ic, iconStatus, "Status", summary, fmt.Sprintf("-# Checked <t:%d:R>", status.CheckedAt.Unix())),
			text(strings.Join(parts, "\n")),
		}
		if len(items) > 0 {
			children = append(children, discord.NewCollapsible(items...))
		}
		children = append(children, s.footer(ic, linkButton(ic, "Live status", iconStatus, s.Config.Backend.PublicURL+"/status"))...)
		return container(children...).WithAccentColor(accent), level < 1
	}, allGood
}

// shardReady matches the status page, where a shard is up when it is ready and a bot handles it.
func shardReady(shard shard) bool {
	return strings.EqualFold(shard.Status, "ready") && !shard.NoBot
}

func partLine(ic icons, name string, part partStatus, extra string) string {
	line := upIcon(ic, part.Online) + "**" + name + "**"
	if !part.Online {
		return line + " · offline"
	}
	if part.Version != "" {
		line += " · `" + part.Version + "`"
	}
	if extra != "" {
		line += " · " + extra
	}
	if part.Since != nil {
		line += fmt.Sprintf(" · up since <t:%d:R>", part.Since.Unix())
	}
	return line
}

// upIcon marks something as up or down, with words when the emojis are missing.
func upIcon(ic icons, up bool) string {
	name, fallback := iconOnline, "Up · "
	if !up {
		name, fallback = iconOffline, "Down · "
	}
	if icon := ic.text(name); icon != "" {
		return icon
	}
	return fallback
}

func (s *Server) privacyPreview(ic icons) linkPreview {
	return linkPreview{
		Title:       "Privacy · KittyBot",
		Description: "What KittyBot stores about you and your server, why, and how to delete it.",
		Embed: func(int) (discord.ContainerComponent, bool) {
			children := []discord.ContainerSubComponent{
				s.header(ic, iconLock, "Privacy", "KittyBot only stores what its features need, and you can delete it."),
				discord.NewCollapsible(
					collapsibleItem("About you", "Music, votes and your website login", iconLines(ic,
						[3]string{iconMusic, "Music", "your liked songs, playlists, saved filters and your last 10 songs"},
						[3]string{iconLike, "Votes", "when your vote runs out, for the voter perks"},
						[3]string{iconUser, "Login", "your user id and Discord's tokens, for 30 days or until you log out"},
					)),
					collapsibleItem("About servers", "Settings, tags, reports and saved roles", iconLines(ic,
						[3]string{iconSettings, "Settings", "channels, join and leave messages, the DJ role and features"},
						[3]string{iconTag, "Tags", "name, content, who made it and when"},
						[3]string{iconShield, "Reports", "who reported whom, why, and what moderators did"},
						[3]string{iconHome, "Role saver", "the roles of members who leave, if it is on"},
					)),
					collapsibleItem("What KittyBot doesn't store", "",
						ic.text(iconBlock)+"Messages, voice and anything else its features don't need."),
					collapsibleItem("Deleting your data", "",
						ic.text(iconClear)+"Delete playlists and liked songs yourself, or ask on the support server to have everything about you removed."),
				),
			}
			children = append(children, s.footer(ic, linkButton(ic, "Read it all", iconLock, s.Config.Backend.PublicURL+"/privacy"))...)
			return container(children...), false
		},
	}
}

func (s *Server) sharedPlaylistPreview(ctx context.Context, r *http.Request, live bool, ic icons, ids commandIDs, code string) linkPreview {
	preview := linkPreview{Title: "Shared playlist · KittyBot", Description: "A playlist shared with KittyBot. Play it in your server or save a copy."}
	if !live {
		return preview
	}
	playlist, err := s.Database.GetPlaylistByShareCode(ctx, pgtype.Text{String: code, Valid: true})
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			slog.ErrorContext(ctx, "failed to load shared playlist for a link preview", tint.Err(err))
		}
		// A link that isn't shared (any more) shows the home page's preview.
		return s.homePreview(ic, ids)
	}
	songs, err := s.playlistSongs(ctx, playlist.ID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to load playlist tracks for a link preview", tint.Err(err))
		return s.homePreview(ic, ids)
	}
	owner := s.userInfoOf(r.WithContext(ctx), snowflake.ID(playlist.UserID))
	var length int64
	for _, song := range songs {
		length += song.Track.Length
	}
	for _, song := range songs {
		if song.Track.ArtworkURL != "" {
			preview.Image = song.Track.ArtworkURL
			break
		}
	}
	preview.Title = playlist.Name + " · KittyBot"
	preview.Description = fmt.Sprintf("A playlist by %s with %s (%s). Play it in your server with KittyBot or save a copy.", owner.Name, plural(len(songs), "song"), formatLength(length))
	preview.Embed = s.playlistEmbed(ic, playlist.Name, owner.Name, songs, preview.Image, s.Config.Backend.PublicURL+"/playlists/shared/"+url.PathEscape(code))
	return preview
}

// playlistEmbed shows a shared playlist and its first songs, with cover as the image if it isn't empty.
func (s *Server) playlistEmbed(ic icons, name string, owner string, songs []playlistSong, cover string, pageURL string) func(level int) (discord.ContainerComponent, bool) {
	var length int64
	for _, song := range songs {
		length += song.Track.Length
	}
	if cover == "" || len(cover) > 300 {
		cover = s.Config.Backend.PublicURL + "/KittyBot.png"
	}
	return func(level int) (discord.ContainerComponent, bool) {
		// Each level shows fewer songs, and from level 2 on without links.
		shown := min(len(songs), max(15-level*3, 3))
		lines := make([]string, 0, shown+1)
		for i, song := range songs[:shown] {
			title := logwebhook.Escape(trimRunes(song.Track.Title, 60))
			if level < 2 && song.Track.URI != "" && len(song.Track.URI) < 120 {
				title = "[" + title + "](<" + song.Track.URI + ">)"
			}
			line := fmt.Sprintf("%d. %s", i+1, title)
			if song.Track.Author != "" {
				line += " · " + logwebhook.Escape(trimRunes(song.Track.Author, 30))
			}
			if !song.Track.IsStream {
				line += " `" + formatLength(song.Track.Length) + "`"
			}
			lines = append(lines, line)
		}
		if rest := len(songs) - shown; rest > 0 {
			lines = append(lines, fmt.Sprintf("-# and %s more", plural(rest, "song")))
		}

		children := []discord.ContainerSubComponent{
			section(thumbnail(cover, name),
				"# "+ic.text(iconPlaylist)+logwebhook.Escape(trimRunes(name, 80)),
				fmt.Sprintf("Shared by **%s**\n%s · %s", logwebhook.Escape(owner), plural(len(songs), "song"), formatLength(length))),
		}
		if len(lines) > 0 {
			children = append(children, discord.NewCollapsible(
				collapsibleItem("Songs", fmt.Sprintf("%s · %s", plural(len(songs), "song"), formatLength(length)), strings.Join(lines, "\n")).WithExpanded(true),
			))
		}
		children = append(children, text("-# Log in to play it where you are in a voice channel, or save a copy to your playlists."))
		children = append(children, s.footer(ic, linkButton(ic, "Open playlist", iconPlay, pageURL))...)
		return container(children...), shown > 3 || level < 2
	}
}

// formatLength shows a length in milliseconds like 3:07 or 1:02:03.
func formatLength(ms int64) string {
	total := ms / 1000
	hours, minutes, seconds := total/3600, total/60%60, total%60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, seconds)
	}
	return fmt.Sprintf("%d:%02d", minutes, seconds)
}

// formatCount writes a number with thousands separators, like 12,345.
func formatCount(n int) string {
	digits := strconv.Itoa(n)
	var b strings.Builder
	for i, digit := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 && digits[i-1] != '-' {
			b.WriteByte(',')
		}
		b.WriteRune(digit)
	}
	return b.String()
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return formatCount(n) + " " + word + "s"
}

func trimRunes(s string, length int) string {
	runes := []rune(s)
	if len(runes) > length {
		return string(runes[:length-1]) + "…"
	}
	return s
}

// The builders below make the components Discord allows in component embeds. Buttons and menu items have to be links,
// and Discord drops the whole embed if one has any other field set.

func container(children ...discord.ContainerSubComponent) discord.ContainerComponent {
	return discord.NewContainer(children...).WithAccentColor(brandColor)
}

func text(content string) discord.TextDisplayComponent {
	return discord.NewTextDisplay(content)
}

// section puts up to three texts next to an accessory. Empty texts are left out.
func section(accessory discord.SectionAccessoryComponent, texts ...string) discord.SectionComponent {
	children := make([]discord.SectionSubComponent, 0, len(texts))
	for _, content := range texts {
		if content != "" {
			children = append(children, text(content))
		}
	}
	return discord.NewSection(children...).WithAccessory(accessory)
}

func thumbnail(imageURL string, description string) discord.ThumbnailComponent {
	return discord.NewThumbnail(imageURL).WithDescription(description)
}

// gallery shows one image across the whole width.
func gallery(imageURL string, description string) discord.MediaGalleryComponent {
	return discord.NewMediaGallery(discord.MediaGalleryItem{Media: discord.UnfurledMediaItem{URL: imageURL}, Description: description})
}

func linkButton(ic icons, label string, icon string, target string) discord.ButtonComponent {
	button := discord.NewLinkButton(label, target)
	button.Emoji = ic.emoji(icon)
	return button
}

func menuLink(ic icons, label string, description string, icon string, target string) discord.MenuActionItemComponent {
	item := discord.NewLinkMenuActionItem(label, target).WithDescription(description)
	item.Emoji = ic.emoji(icon)
	return item
}

// collapsibleItem is a collapsible's item with one text in it.
func collapsibleItem(label string, description string, content string) discord.CollapsibleItem {
	return discord.NewCollapsibleItem(label, text(content)).WithDescription(description)
}

// countComponents counts c and every component in it.
func countComponents(c discord.ContainerComponent) int {
	n := 1
	for range c.SubComponents() {
		n++
	}
	return n
}
