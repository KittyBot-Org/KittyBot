package ui

import (
	"github.com/disgoorg/disgo/discord"
)

// Player is a player message: a text, optional artwork and the player controls.
type Player struct {
	// Content is the markdown shown in the message.
	Content string
	// Artwork is shown next to the content when set.
	Artwork string
	// Paused shows a play button instead of a pause button.
	Paused bool
	// Like adds a button to add the playing track to the liked songs.
	Like bool
}

func (p Player) components() []discord.LayoutComponent {
	var body discord.ContainerSubComponent = discord.NewTextDisplay(p.Content)
	if p.Artwork != "" {
		body = discord.NewSection(discord.NewTextDisplay(p.Content)).
			WithAccessory(discord.NewThumbnail(p.Artwork))
	}

	playPause := IconPause
	if p.Paused {
		playPause = IconPlay
	}
	// Secondary (grey) buttons, so the brand colored icons stand out.
	buttons := []discord.InteractiveComponent{
		discord.NewSecondaryButton("", "/player/previous").WithEmoji(Emoji(IconPrevious)),
		discord.NewSecondaryButton("", "/player/pause_play").WithEmoji(Emoji(playPause)),
		discord.NewSecondaryButton("", "/player/next").WithEmoji(Emoji(IconNext)),
		discord.NewSecondaryButton("", "/player/stop").WithEmoji(Emoji(IconStop)),
	}
	if p.Like {
		buttons = append(buttons, discord.NewSecondaryButton("", "/liked-songs/add").WithEmoji(Emoji(IconLike)))
	}

	return []discord.LayoutComponent{
		Container(PrimaryColor,
			body,
			discord.NewSmallSeparator(),
			discord.NewActionRow(buttons...),
		),
	}
}

// CreatePlayer builds a player message. Mentions in it, like the requester, don't ping anyone.
func CreatePlayer(p Player) discord.MessageCreate {
	create := CreateComponents(p.components()...)
	create.AllowedMentions = &discord.AllowedMentions{}
	return create
}

// UpdatePlayer replaces a message with a player message. Mentions in it, like the requester, don't ping anyone.
func UpdatePlayer(p Player) discord.MessageUpdate {
	update := UpdateComponents(p.components()...)
	update.AllowedMentions = &discord.AllowedMentions{}
	return update
}
