// Package commandinfo holds KittyBot's commands and what the bot's /help and the website say about them. The bot
// registers the commands from here, and the website reads them from here instead of asking Discord.
package commandinfo

// Category groups commands by what they are for.
type Category struct {
	Name     string
	Emoji    string
	Commands []string
}

// Categories groups the commands, in the order they are shown.
var Categories = []Category{
	{"Music", "🎵", []string{"play", "player", "filters", "lyrics", "playlist", "liked-songs"}},
	{"Tags", "🏷️", []string{"tag", "tags"}},
	{"Moderation", "🛡️", []string{"report", "Report message", "Report user", "mod"}},
	{"Utilities", "🧰", []string{"hastebin", "Upload to hastebin", "translate", "steal-emote"}},
	{"Bot", "🐱", []string{"settings", "about", "help"}},
}

// ContextDescriptions describes the message and user commands, which have no description on Discord.
var ContextDescriptions = map[string]string{
	"Report message":     "Reports a message to the moderators",
	"Report user":        "Reports a member to the moderators",
	"Upload to hastebin": "Uploads the message's text files, or its text, to hastebin",
}
