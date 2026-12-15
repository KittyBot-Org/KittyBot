// Package commandinfo holds what both the bot's /bot help and the website's commands page say about the commands,
// beyond what Discord stores.
package commandinfo

// Category groups commands by what they are for.
type Category struct {
	Name     string
	Emoji    string
	Commands []string
}

// Categories groups the commands, in the order they are shown.
var Categories = []Category{
	{"Music", "🎵", []string{"play", "player", "filter", "queue", "playlists", "liked-songs"}},
	{"Tags", "🏷️", []string{"tag", "tags"}},
	{"Utilities", "🧰", []string{"hastebin", "translate", "steal-emote"}},
	{"Moderation", "🛡️", []string{"report", "Report message", "Report user", "mod"}},
	{"Settings", "⚙️", []string{"settings"}},
	{"Bot", "🐱", []string{"bot"}},
}

// ContextDescriptions describes the message and user commands, which have no description on Discord.
var ContextDescriptions = map[string]string{
	"Report message": "Reports a message to the moderators",
	"Report user":    "Reports a member to the moderators",
}
