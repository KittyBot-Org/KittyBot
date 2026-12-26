package commandinfo

import (
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/omit"

	"github.com/kittybot-org/kittybot/internal/moderation"
)

// Commands are KittyBot's application commands. The bot registers them with Discord, and the website lists them.
var Commands = []discord.ApplicationCommandCreate{
	playCommand,
	withEphemeral(playerCommand, "now-playing", "queue", "history", "muted"),
	filterCommand,
	withEphemeral(lyricsCommand),
	withEphemeral(playlistCommand),
	withEphemeral(likedSongsCommand),
	withEphemeral(tagCommand),
	withEphemeral(tagsCommand),
	reportUserCommand,
	reportMessageCommand,
	reportUserAppCommand,
	withEphemeral(modCommand),
	withEphemeral(settingsCommand),
	withEphemeral(aboutCommand),
	withEphemeral(helpCommand),
	withEphemeral(hastebinCommand),
	uploadMessageCommand,
	withEphemeral(translateCommand),
	withEphemeral(stealEmoteCommand),
}

// modCommand holds the moderation commands. The bans, kicks and reports each check their own permission too.
var modCommand = discord.SlashCommandCreate{
	Name:                     "mod",
	Description:              "Moderates members and their reports",
	Contexts:                 guildOnly,
	DefaultMemberPermissions: omit.NewPtr(moderation.ModeratorPermissions),
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionSubCommand{Name: "ban", Description: "Bans a member", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionUser{Name: "user", Description: "The user to ban", Required: true},
			discord.ApplicationCommandOptionString{Name: "reason", Description: "The ban reason, for the audit log"},
		}},
		discord.ApplicationCommandOptionSubCommand{Name: "unban", Description: "Removes a ban", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionUser{Name: "user", Description: "The user to unban", Required: true},
		}},
		discord.ApplicationCommandOptionSubCommand{Name: "bans", Description: "Lists the bans"},
		discord.ApplicationCommandOptionSubCommand{Name: "kick", Description: "Kicks a member", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionUser{Name: "user", Description: "The user to kick", Required: true},
			discord.ApplicationCommandOptionString{Name: "reason", Description: "The kick reason, for the audit log"},
		}},
		discord.ApplicationCommandOptionSubCommand{Name: "reports", Description: "Shows the reports about a member, or one of them", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionUser{Name: "user", Description: "The reported member", Required: true},
			discord.ApplicationCommandOptionInt{Name: "report", Description: "One report. Omit to list them all", Autocomplete: true},
		}},
		discord.ApplicationCommandOptionSubCommand{Name: "delete-reports", Description: "Deletes the reports about a member, or one of them", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionUser{Name: "user", Description: "The reported member", Required: true},
			discord.ApplicationCommandOptionInt{Name: "report", Description: "One report. Omit to delete them all", Autocomplete: true},
		}},
	},
}

// uploadMessageCommand uploads the text files of a message, or its text when it has none.
var uploadMessageCommand = discord.MessageCommandCreate{Name: "Upload to hastebin"}

// The commands about KittyBot itself: /about shows everything about it at once, /help the commands.
var (
	aboutCommand = discord.SlashCommandCreate{Name: "about", Description: "Shows KittyBot's version, uptime, your vote and its links"}
	helpCommand  = discord.SlashCommandCreate{Name: "help", Description: "Lists the commands"}
)

// likedSongsCommand opens the user's liked songs, where they are played and removed.
var likedSongsCommand = discord.SlashCommandCreate{
	Name:        "liked-songs",
	Description: "Shows your liked songs, to play or remove them",
}

var lyricsCommand = discord.SlashCommandCreate{
	Name:        "lyrics",
	Description: "Shows the lyrics of the playing song, or of another song",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionString{
			Name:        "song",
			Description: "The song or link to find the lyrics of, the playing song by default",
		},
		discord.ApplicationCommandOptionBool{
			Name:        "live",
			Description: "Whether the lyrics follow the playing song, on by default",
		},
	},
}

// playCommand is its own command, since playing a song is what members do most.
var playCommand = discord.SlashCommandCreate{
	Name:        "play",
	Description: "Plays a song",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionString{
			Name:         "query",
			Description:  "The song or search to play",
			Required:     true,
			Autocomplete: true,
		},
		discord.ApplicationCommandOptionString{
			Name:        "source",
			Description: "The source to search on",
			Choices:     SearchSources,
		},
	},
}

// SearchSources are where /play and adding songs to a playlist search, when the query isn't a link.
var SearchSources = []discord.ApplicationCommandOptionChoiceString{
	{Name: "YouTube", Value: string(lavalink.SearchTypeYouTube)},
	{Name: "YouTube Music", Value: string(lavalink.SearchTypeYouTubeMusic)},
	{Name: "SoundCloud", Value: string(lavalink.SearchTypeSoundCloud)},
	{Name: "Spotify", Value: "spsearch"},
	{Name: "Apple Music", Value: "amsearch"},
	{Name: "Deezer", Value: "dzsearch"},
	{Name: "Deezer ISRC", Value: "dzisrc"},
}

var playerCommand = discord.SlashCommandCreate{
	Name:        "player",
	Description: "Controls the music player",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionSubCommand{
			Name:        "now-playing",
			Description: "Shows the playing song, how far along it is and the repeat mode.",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "pause",
			Description: "Pauses the player.",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "resume",
			Description: "Resumes the player.",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "skip",
			Description: "Skips to the next song in the queue",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "previous",
			Description: "Skips to the previous song in the history",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "queue",
			Description: "Shows the queue, where songs are shuffled, repeated, removed and cleared",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "history",
			Description: "Shows the songs played before, to play one again or clear them",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "stop",
			Description: "Stops the music and leaves the voice channel",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "volume",
			Description: "Sets the player volume.",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "volume",
					Description:  "The volume to set.",
					Required:     true,
					Autocomplete: true,
					MinValue:     new(0),
					MaxValue:     new(200),
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "seek",
			Description: "Seeks to a position in the current song.",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "position",
					Description:  "The position to seek to, like 90 or 1:30",
					Required:     true,
					Autocomplete: true,
				},
				discord.ApplicationCommandOptionInt{
					Name:        "unit",
					Description: "The unit of the position, seconds by default",
					Choices: []discord.ApplicationCommandOptionChoiceInt{
						{
							Name:  "Hours",
							Value: int(lavalink.Hour),
						},
						{
							Name:  "Minutes",
							Value: int(lavalink.Minute),
						},
						{
							Name:  "Seconds",
							Value: int(lavalink.Second),
						},
						{
							Name:  "Milliseconds",
							Value: int(lavalink.Millisecond),
						},
					},
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "dj-mode",
			Description: "Turns DJ mode on or off. While it's on and a DJ listens, others propose what to do",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionBool{
					Name:        "enabled",
					Description: "Whether DJ mode is on",
					Required:    true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "timeout",
			Description: "Turns pausing and leaving when everyone left on or off, until the music is stopped",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionBool{
					Name:        "enabled",
					Description: "Whether to pause when everyone left, and leave after 5 minutes",
					Required:    true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "autoplay",
			Description: "Turns queueing similar songs when the queue runs out on or off, until the music is stopped",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionBool{
					Name:        "enabled",
					Description: "Whether to queue similar songs when the queue runs out",
					Required:    true,
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "muted",
			Description: "Shows who DJs muted, so they can't ask for anything, and lets DJs unmute them",
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "forward",
			Description: "Forwards the current song by the given number of seconds",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "seconds",
					Description:  "Seconds to forward",
					Required:     true,
					Autocomplete: true,
					MinValue:     new(1),
				},
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "rewind",
			Description: "Rewinds the current song by the given number of seconds",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionInt{
					Name:         "seconds",
					Description:  "Seconds to rewind",
					Required:     true,
					Autocomplete: true,
					MinValue:     new(1),
				},
			},
		},
	},
}

// filterCommand opens the filter editor, where everything about how the music sounds is changed.
var filterCommand = discord.SlashCommandCreate{
	Name:        "filters",
	Description: "Changes how the music sounds, with presets and buttons for the filters",
}

// playlistCommand opens the playlist menu, where playlists are made, filled, played, renamed and deleted.
var playlistCommand = discord.SlashCommandCreate{
	Name:        "playlist",
	Description: "Shows your playlists, to play, fill and change them",
}

var guildOnly = []discord.InteractionContextType{discord.InteractionContextTypeGuild}

var reportMessageCommand = discord.MessageCommandCreate{
	Name:     "Report message",
	Contexts: guildOnly,
}

// reportUserAppCommand reports a member from their Apps menu, like /report does.
var reportUserAppCommand = discord.UserCommandCreate{
	Name:     "Report user",
	Contexts: guildOnly,
}

var reportUserCommand = discord.SlashCommandCreate{
	Name:        "report",
	Description: "Reports a member to the moderators",
	Contexts:    guildOnly,
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionUser{Name: "user", Description: "The member to report", Required: true},
	},
}

var settingsCommand = discord.SlashCommandCreate{
	Name:                     "settings",
	Description:              "Opens the settings panel of this server",
	DefaultMemberPermissions: omit.NewPtr(discord.PermissionManageGuild),
	Contexts:                 guildOnly,
}

// tagsCommand opens the server's tag list, where tags are made, found, sent, changed and published.
var tagsCommand = discord.SlashCommandCreate{
	Name:        "tags",
	Description: "Lists this server's tags, to make, find, send and change them",
}

// tagCommand sends a tag. It is its own command, so sending one, the thing members do most, is short to type.
var tagCommand = discord.SlashCommandCreate{
	Name:        "tag",
	Description: "Sends a tag",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionString{Name: "name", Description: "The tag name", Required: true, Autocomplete: true},
	},
}

var hastebinCommand = discord.SlashCommandCreate{
	Name:        "hastebin",
	Description: "Uploads text and files to hastebin",
}

var translateCommand = discord.SlashCommandCreate{
	Name:        "translate",
	Description: "Translates text",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionString{Name: "to", Description: "The target language, for example en", Required: true, Autocomplete: true},
		discord.ApplicationCommandOptionString{Name: "from", Description: "The source language, defaults to auto", Autocomplete: true},
	},
}

var stealEmoteCommand = discord.SlashCommandCreate{
	Name:                     "steal-emote",
	Description:              "Adds an emote to this server",
	Contexts:                 guildOnly,
	DefaultMemberPermissions: omit.NewPtr(discord.PermissionManageGuildExpressions),
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionString{Name: "name", Description: "The new emote name", Required: true},
		discord.ApplicationCommandOptionString{Name: "emote", Description: "An emote mention or name"},
		discord.ApplicationCommandOptionString{Name: "emote-id", Description: "An emote id"},
		discord.ApplicationCommandOptionString{Name: "url", Description: "A direct image URL"},
	},
}
