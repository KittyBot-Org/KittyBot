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
	// Lyrics adds a button that shows the playing track's lyrics.
	Lyrics bool
	// WebPlayer is the link to the server's player on the website, which gets a button when set.
	WebPlayer string
	// Extra is shown under the buttons, like the menu of the song's chapters.
	Extra []discord.ContainerSubComponent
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
	buttons := []discord.ActionRowSubComponent{
		discord.NewSecondaryButton("", "/player/previous").WithEmoji(Emoji(IconPrevious)),
		discord.NewSecondaryButton("", "/player/pause_play").WithEmoji(Emoji(playPause)),
		discord.NewSecondaryButton("", "/player/next").WithEmoji(Emoji(IconNext)),
		p.more(),
	}

	components := []discord.ContainerSubComponent{
		body,
		discord.NewSmallSeparator(),
		discord.NewActionRow(buttons...),
	}
	return []discord.LayoutComponent{Container(PrimaryColor, append(components, p.Extra...)...)}
}

// more is the overflow menu with the player's less used actions, which keeps the controls in one row. Its groups are
// the queue, the song, and stopping.
func (p Player) more() discord.OverflowMenuComponent {
	queue := []discord.MenuActionItemComponent{
		discord.NewDefaultMenuActionItem("Shuffle", "/player/shuffle").
			WithDescription("Shuffles the songs in the queue").
			WithEmoji(Emoji(IconShuffle)),
		discord.NewDefaultMenuActionItem("Repeat", "/player/repeat").
			WithDescription("Switches between off, the song and the queue").
			WithEmoji(Emoji(IconRepeat)),
		discord.NewDefaultMenuActionItem("Queue", "/player/queue").
			WithDescription("Shows what plays next, only to you").
			WithEmoji(Emoji(IconMusic)),
		discord.NewDefaultMenuActionItem("Filters", "/player/filters").
			WithDescription("Opens the filter editor, only for you").
			WithEmoji(Emoji(IconFilter)),
	}
	var song []discord.MenuActionItemComponent
	if p.Like {
		song = append(song, discord.NewDefaultMenuActionItem("Like", "/liked-songs/add").
			WithDescription("Adds the song to your liked songs").
			WithEmoji(Emoji(IconLike)))
	}
	if p.Lyrics {
		song = append(song, discord.NewDefaultMenuActionItem("Lyrics", "/player/lyrics").
			WithDescription("Shows the song's lyrics, only to you").
			WithEmoji(Emoji(IconMusic)))
	}
	if p.WebPlayer != "" {
		song = append(song, WebPlayerItem(p.WebPlayer))
	}
	stop := discord.NewOverflowMenuGroup(discord.NewDangerMenuActionItem("Stop", "/player/stop").
		WithDescription("Stops the music and leaves the voice channel").
		WithEmoji(Emoji(IconStop)))

	groups := []discord.OverflowMenuGroup{discord.NewOverflowMenuGroup(queue...)}
	if len(song) > 0 {
		groups = append(groups, discord.NewOverflowMenuGroup(song...))
	}
	return discord.NewOverflowMenu(append(groups, stop)...)
}

// More is an overflow menu with the given actions, for the less used actions of a message.
func More(items ...discord.MenuActionItemComponent) discord.OverflowMenuComponent {
	return discord.NewOverflowMenu(discord.NewOverflowMenuGroup(items...))
}

// WebPlayerButton opens the server's player on the website.
func WebPlayerButton(url string) discord.ButtonComponent {
	return discord.NewLinkButton("Web player", url)
}

// WebPlayerItem opens the server's player on the website from an overflow menu.
func WebPlayerItem(url string) discord.MenuActionItemComponent {
	return discord.NewLinkMenuActionItem("Web player", url).
		WithDescription("Opens the server's player on the website")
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
