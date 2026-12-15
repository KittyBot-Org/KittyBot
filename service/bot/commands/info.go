package commands

import (
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"

	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// botCommand is everything about KittyBot itself.
var botCommand = discord.SlashCommandCreate{
	Name:        "bot",
	Description: "About KittyBot",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionSubCommand{Name: "about", Description: "Shows information about KittyBot"},
		discord.ApplicationCommandOptionSubCommand{Name: "help", Description: "Lists the commands"},
		discord.ApplicationCommandOptionSubCommand{Name: "ping", Description: "Checks that KittyBot answers"},
		discord.ApplicationCommandOptionSubCommand{Name: "uptime", Description: "Shows how long KittyBot has been running"},
		discord.ApplicationCommandOptionSubCommand{Name: "vote", Description: "Shows your vote status"},
		discord.ApplicationCommandOptionSubCommand{Name: "privacy", Description: "Shows the privacy policy"},
		discord.ApplicationCommandOptionSubCommand{Name: "dashboard", Description: "Shows the dashboard link"},
	},
}

func (c *commands) OnBotPing(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return e.CreateMessage(ui.Create("Pong!"))
}

func (c *commands) OnBotAbout(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	user, _ := c.Discord.Caches.SelfUser()
	guilds := c.Discord.Caches.GuildsLen()
	return e.CreateMessage(ui.Createf("%s\nVersion: `%s`\nCommit: `%s`\nGuilds: `%d`\nSupport: %s", user.Tag(), c.Version, c.Commit, guilds, c.Config.Links.SupportInvite))
}

func (c *commands) OnBotUptime(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return e.CreateMessage(ui.Createf("Up for %s", time.Since(c.Started).Round(time.Second)))
}

func (c *commands) OnBotVote(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	expiry, err := c.Database.VoteExpiry(e.Ctx, int64(e.User().ID))
	if err != nil || !expiry.Valid || time.Now().After(expiry.Time) {
		return e.CreateMessage(ui.Createf("You have no active vote. %s", c.Config.Links.VoteURL))
	}
	return e.CreateMessage(ui.Createf("Your vote lasts until %s", expiry.Time.Format(time.RFC822)))
}

func (c *commands) OnBotPrivacy(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return e.CreateMessage(ui.Create(c.Config.Links.PrivacyURL))
}

func (c *commands) OnBotDashboard(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return e.CreateMessage(ui.Create(c.Config.Links.WebsiteURL))
}
