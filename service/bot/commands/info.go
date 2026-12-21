package commands

import (
	"fmt"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"

	"github.com/kittybot-org/kittybot/internal/votelinks"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// The commands about KittyBot itself: /about shows everything about it at once, /help the commands.
var (
	aboutCommand = discord.SlashCommandCreate{Name: "about", Description: "Shows KittyBot's version, uptime, your vote and its links"}
	helpCommand  = discord.SlashCommandCreate{Name: "help", Description: "Lists the commands"}
)

// about is what /about shows.
type about struct {
	Name, Avatar     string
	Version, Commit  string
	Guilds           int
	Started          time.Time
	Latency          time.Duration
	VoteExpiry       time.Time
	Votes            []votelinks.Link
	Website          string
	Privacy, Support string
}

func (c *commands) OnBotAbout(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	info := about{
		Name:    "KittyBot",
		Version: c.Version,
		Commit:  c.Commit,
		Guilds:  c.Discord.Caches.GuildsLen(),
		Started: c.Started,
		// How long the interaction took to get here, which is what a slow answer feels like.
		Latency: time.Since(e.ID().Time()),
		Website: c.Config.Links.WebsiteURL,
		Votes:   c.Config.Links.Votes(),
		Privacy: c.Config.Links.PrivacyURL,
		Support: c.Config.Links.SupportInvite,
	}
	if user, ok := c.Discord.Caches.SelfUser(); ok {
		info.Name, info.Avatar = user.EffectiveName(), user.EffectiveAvatarURL()
	}
	if expiry, err := c.Database.VoteExpiry(e.Ctx, int64(e.User().ID)); err == nil && expiry.Valid {
		info.VoteExpiry = expiry.Time
	}
	return e.CreateMessage(ui.CreateComponents(aboutView(info, time.Now())...))
}

// aboutView draws /about: the bot, how it runs, the user's vote, a button for each link that is set, and below them one
// to vote on each bot list.
func aboutView(info about, now time.Time) []discord.LayoutComponent {
	details := []string{
		"## " + info.Name,
		fmt.Sprintf("Version `%s` · commit `%s`", info.Version, info.Commit),
		fmt.Sprintf("In %d %s · running since <t:%d:R> · answered in %d ms",
			info.Guilds, plural(info.Guilds, "server", "servers"), info.Started.Unix(), info.Latency.Milliseconds()),
	}
	if info.VoteExpiry.After(now) {
		details = append(details, fmt.Sprintf("Your vote lasts until <t:%d:f>. Thanks!", info.VoteExpiry.Unix()))
	} else {
		details = append(details, "You haven't voted lately.")
	}

	var head discord.ContainerSubComponent = discord.NewTextDisplay(strings.Join(details, "\n"))
	if info.Avatar != "" {
		head = discord.NewSection(discord.NewTextDisplay(strings.Join(details, "\n"))).WithAccessory(discord.NewThumbnail(info.Avatar))
	}
	components := []discord.ContainerSubComponent{head}

	var links []discord.ActionRowSubComponent
	for _, link := range []struct{ label, url string }{
		{"Dashboard", info.Website},
		{"Privacy", info.Privacy},
		{"Support", info.Support},
	} {
		if link.url != "" {
			links = append(links, discord.NewLinkButton(link.label, link.url))
		}
	}
	// A row holds five buttons.
	var votes []discord.ActionRowSubComponent
	for _, vote := range info.Votes[:min(len(info.Votes), 5)] {
		votes = append(votes, discord.NewLinkButton("Vote on "+vote.Name, vote.URL))
	}
	if len(links) > 0 || len(votes) > 0 {
		components = append(components, discord.NewSmallSeparator())
	}
	if len(links) > 0 {
		components = append(components, discord.NewActionRow(links...))
	}
	if len(votes) > 0 {
		components = append(components, discord.NewActionRow(votes...))
	}
	return []discord.LayoutComponent{ui.Container(ui.PrimaryColor, components...)}
}
