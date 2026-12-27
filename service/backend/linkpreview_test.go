package backend

import (
	"encoding/json/v2"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/commandinfo"
	"github.com/kittybot-org/kittybot/internal/ttlcache"
)

func previewServer() *Server {
	return &Server{Config: Config{
		Backend: BackendConfig{PublicURL: "https://kittybot.de"},
		Links: LinksConfig{
			// As long as the real links, which count toward Discord's limit.
			SupportInvite: "https://discord.gg/kittybot",
			VoteURLs:      []string{"https://top.gg/bot/587697058602025011/vote", "https://discordbotlist.com/bots/587697058602025011/upvote"},
			SourceURL:     "https://github.com/KittyBot-Org/KittyBot",
		},
	}}
}

// allIcons has an ID of the longest kind for every emoji, which makes the embeds as big as they get.
func allIcons() icons {
	ic := icons{}
	for i, name := range []string{
		iconAdd, iconMusic, iconPlay, iconLike, iconClear, iconDashboard, iconCommands, iconHeadphones, iconStatus,
		iconLock, iconChat, iconCode, iconShield, iconTag, iconDoor, iconSparkle, iconOnline,
		iconOffline, iconWarning, iconUser, iconHome, iconBlock, iconSettings,
		iconPlaylist,
	} {
		ic[name] = snowflake.ID(1450000000000000000 + uint64(i))
	}
	return ic
}

// allCommandIDs has an ID of the longest kind for every slash command, which makes the embeds as big as they get.
func allCommandIDs() commandIDs {
	ids := commandIDs{}
	for i, command := range botCommands() {
		if command.Type == discord.ApplicationCommandTypeSlash {
			ids[command.Name] = snowflake.ID(1460000000000000000 + uint64(i))
		}
	}
	return ids
}

// checkEmbed fails when build fits no level, or what fits breaks one of Discord's rules for component embeds.
func checkEmbed(t *testing.T, name string, build func(level int) (discord.ContainerComponent, bool)) {
	t.Helper()
	data := fitEmbed(build)
	if data == nil {
		t.Fatalf("%s: no level fits", name)
	}
	if strings.Contains(string(data), `"flags"`) {
		t.Errorf("%s: media items have flags", name)
	}
	if strings.Contains(string(data), "<") {
		t.Errorf("%s: < could end the script", name)
	}
	var embed struct {
		Component discord.ContainerComponent `json:"component"`
	}
	if err := json.Unmarshal(data, &embed); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	for c := range embed.Component.SubComponents() {
		switch c := c.(type) {
		case discord.ButtonComponent:
			if c.Style != discord.ButtonStyleLink || c.URL == "" || c.CustomID != "" {
				t.Errorf("%s: button %q isn't a link", name, c.Label)
			}
		case discord.MenuActionItemComponent:
			if c.Style != discord.MenuActionItemStyleLink || c.URL == "" || c.CustomID != "" {
				t.Errorf("%s: menu item %q isn't a link", name, c.Label)
			}
		case discord.SectionComponent:
			if len(c.Components) < 1 || len(c.Components) > 3 || c.Accessory == nil {
				t.Errorf("%s: section has %d texts", name, len(c.Components))
			}
		case discord.CollapsibleComponent:
			if len(c.Items) < 1 || len(c.Items) > 10 {
				t.Errorf("%s: collapsible has %d items", name, len(c.Items))
			}
			for _, item := range c.Items {
				if n := len([]rune(item.Label)); n < 1 || n > 100 || len([]rune(item.Description)) > 100 {
					t.Errorf("%s: collapsible item %q has a bad label or description", name, item.Label)
				}
			}
		case discord.OverflowMenuComponent:
			items := 0
			for _, group := range c.Groups {
				items += len(group.Components)
			}
			if len(c.Groups) > 8 || items > 8 {
				t.Errorf("%s: overflow menu has %d items", name, items)
			}
		}
	}
}

// testCommands are the bot's commands with long descriptions, which make the embeds as big as they get.
func testCommands() []rawCommand {
	var commands []rawCommand
	for _, category := range commandinfo.Categories {
		for _, name := range category.Commands {
			commands = append(commands, rawCommand{Name: name, Type: discord.ApplicationCommandTypeSlash, Description: strings.Repeat("Does something useful ", 4)})
		}
	}
	return commands
}

func TestStaticEmbedsFit(t *testing.T) {
	s := previewServer()
	for _, ic := range []icons{nil, allIcons()} {
		checkEmbed(t, "home", s.homeEmbed(ic, allCommandIDs(), testCommands()))
		checkEmbed(t, "home without commands", s.homeEmbed(ic, nil, nil))
		checkEmbed(t, "privacy", s.privacyPreview(ic).Embed)
	}
}

func TestHomeEmbedShowsCommandGroups(t *testing.T) {
	s := previewServer()
	first, _ := s.homeEmbed(allIcons(), allCommandIDs(), testCommands())(0)
	if _, ok := first.Components[0].(discord.MediaGalleryComponent); !ok {
		t.Error("the home page doesn't lead with the banner")
	}
	groups := first.Components[2].(discord.CollapsibleComponent).Items
	if len(groups) != len(commandinfo.Categories) || groups[0].Label != commandinfo.Categories[0].Name {
		t.Errorf("home page has %d command groups, want one per category", len(groups))
	}
	fallback, _ := s.homeEmbed(nil, nil, nil)(0)
	if items := fallback.Components[2].(discord.CollapsibleComponent).Items; len(items) != 1 {
		t.Errorf("without commands, the home page has %d items", len(items))
	}
}

func TestCommandsEmbedFits(t *testing.T) {
	s := previewServer()
	commands := testCommands()
	checkEmbed(t, "commands", s.commandsEmbed(allIcons(), allCommandIDs(), commands, "music"))
	checkEmbed(t, "no commands", s.commandsEmbed(allIcons(), allCommandIDs(), nil, ""))
	first, _ := s.commandsEmbed(nil, nil, commands, "music")(0)
	if !first.Components[1].(discord.CollapsibleComponent).Items[0].Expanded {
		t.Error("the asked category isn't open")
	}
}

func TestPlaylistEmbedFits(t *testing.T) {
	s := previewServer()
	for _, count := range []int{0, 1, 12, 500} {
		songs := make([]playlistSong, count)
		for i := range songs {
			songs[i].Track = botwire.Track{
				Title:  fmt.Sprintf("A very long song title with [brackets] and *stars* number %d that goes on", i),
				Author: "Some Artist </script>",
				URI:    fmt.Sprintf("https://www.youtube.com/watch?v=%011d", i),
				Length: 213000,
			}
		}
		checkEmbed(t, fmt.Sprintf("playlist with %d songs", count), s.playlistEmbed(allIcons(), "Road trip </script>", "topi", songs, "", "https://kittybot.de/playlists/shared/ABC"))
	}
}

func TestStatusEmbedFits(t *testing.T) {
	s := previewServer()
	now := time.Now()
	status := serviceStatus{
		Website:   partStatus{Online: true, Since: &now, Version: "v1.2.3"},
		Bot:       partStatus{Online: true, Since: &now, Version: "v1.2.3"},
		Gateway:   partStatus{Online: true, Since: &now},
		CheckedAt: now,
	}
	for i := range 128 {
		status.Shards = append(status.Shards, shard{ID: i, Status: "Ready", NoBot: i == 5})
	}
	for i := range 8 {
		status.Nodes = append(status.Nodes, nodeStatus{Name: fmt.Sprintf("node-%d", i), Online: i != 3, Ping: 12, Players: 40})
	}
	embed, allGood := s.statusEmbed(allIcons(), status)
	if allGood {
		t.Error("a shard without a bot and a node offline count as all good")
	}
	checkEmbed(t, "status", embed)
}

func TestEmbedUsesOwnEmojis(t *testing.T) {
	s := previewServer()
	data := string(fitEmbed(s.privacyPreview(allIcons()).Embed))
	for _, want := range []string{
		`"emoji":{"id":"1450000000000000000","name":"kb_i_add"}`,
		`\u003c:kb_i_music:`,
	} {
		if !strings.Contains(data, want) {
			t.Errorf("embed misses %s:\n%s", want, data)
		}
	}
	// Without the emojis, buttons keep their labels and go without.
	if data := string(fitEmbed(s.privacyPreview(nil).Embed)); strings.Contains(data, "emoji") || strings.Contains(data, `\u003c:`) {
		t.Errorf("embed has emojis it doesn't know:\n%s", data)
	}
}

func TestPageHead(t *testing.T) {
	s := previewServer()
	head := string(s.pageHead(httptest.NewRequest("GET", "/privacy", nil)))
	for _, want := range []string{
		`<meta property="og:title" content="Privacy · KittyBot">`,
		`<meta property="og:url" content="https://kittybot.de/privacy">`,
		`<meta property="og:image" content="https://kittybot.de/SocialMediaPreview.png">`,
	} {
		if !strings.Contains(head, want) {
			t.Errorf("head misses %s:\n%s", want, head)
		}
	}
	if strings.Contains(head, "discord:component-embed") {
		t.Error("browsers get the component embed")
	}
	if home := string(s.pageHead(httptest.NewRequest("GET", "/", nil))); !strings.Contains(home, `content="https://kittybot.de">`) {
		t.Errorf("home page url isn't the bare site:\n%s", home)
	}
}

func TestIsPreviewBot(t *testing.T) {
	for agent, want := range map[string]bool{
		"Mozilla/5.0 (compatible; Discordbot/2.0; +https://discordapp.com)": true,
		"Discordbot/2.0": true,
		"Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0":         false,
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/140 Safari": false,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("User-Agent", agent)
		if got := isPreviewBot(r); got != want {
			t.Errorf("isPreviewBot(%q) = %v", agent, got)
		}
	}
}

func TestBotCommandsComeFromTheBot(t *testing.T) {
	commands := botCommands()
	if len(commands) != len(commandinfo.Commands) {
		t.Fatalf("got %d commands, the bot registers %d", len(commands), len(commandinfo.Commands))
	}
	byName := map[string]rawCommand{}
	for _, command := range commands {
		byName[command.Name] = command
	}
	if byName["play"].Type != discord.ApplicationCommandTypeSlash || byName["play"].Description == "" {
		t.Errorf("/play reads as %+v", byName["play"])
	}
	if byName["Report message"].Type != discord.ApplicationCommandTypeMessage || byName["Report user"].Type != discord.ApplicationCommandTypeUser {
		t.Error("the context menu commands lost their kind")
	}
	// The groups on the home page and the commands page only show the commands in a category.
	for _, category := range commandinfo.Categories {
		for _, name := range category.Commands {
			if _, ok := byName[name]; !ok {
				t.Errorf("category %s lists %q, which the bot doesn't register", category.Name, name)
			}
		}
	}
}

func TestPagesWithoutPreviewShowTheHomePages(t *testing.T) {
	s := previewServer()
	s.emojis = ttlcache.New[string, icons](time.Minute)
	_, _ = s.emojis.Get("", func() (icons, error) { return allIcons(), nil })
	s.commandIDs = ttlcache.New[string, commandIDs](time.Minute)
	_, _ = s.commandIDs.Get("", func() (commandIDs, error) { return allCommandIDs(), nil })
	for _, path := range []string{"/dev", "/guilds", "/guilds/1/settings", "/player", "/player/1", "/nope", "/playlists/nope"} {
		r := httptest.NewRequest("GET", path, nil)
		preview := s.pagePreview(r, true)
		if preview.Title != brandName || preview.Embed == nil {
			t.Errorf("%s: preview %q has no home embed", path, preview.Title)
			continue
		}
		embed, _ := preview.Embed(0)
		if _, ok := embed.Components[0].(discord.MediaGalleryComponent); !ok {
			t.Errorf("%s doesn't show the home page's banner", path)
		}
	}
}

func TestCommandMentions(t *testing.T) {
	ids := commandIDs{"play": 1460000000000000000}
	commands := []rawCommand{
		{Name: "play", Type: discord.ApplicationCommandTypeSlash, Description: "Plays a song"},
		{Name: "lyrics", Type: discord.ApplicationCommandTypeSlash, Description: "Shows lyrics"},
		{Name: "Report message", Type: discord.ApplicationCommandTypeMessage},
	}
	groups, _ := commandGroups(commands, ids, false, "")
	var texts []string
	for _, group := range groups {
		texts = append(texts, group.Components[0].(discord.TextDisplayComponent).Content)
	}
	got := strings.Join(texts, "\n")
	for _, want := range []string{"</play:1460000000000000000> Plays a song", "`/lyrics` Shows lyrics", "`Report message` Reports a message"} {
		if !strings.Contains(got, want) {
			t.Errorf("command groups miss %q:\n%s", want, got)
		}
	}
}

func TestHomeEmbedKeepsMentions(t *testing.T) {
	s := previewServer()
	data := string(fitEmbed(s.homeEmbed(allIcons(), allCommandIDs(), botCommands())))
	if !strings.Contains(data, `\u003c/play:`) {
		t.Errorf("the home page's embed lost its command mentions:\n%s", data)
	}
}
