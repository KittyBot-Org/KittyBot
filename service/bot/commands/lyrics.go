package commands

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// Discord shows the lyrics as one message. The website's player follows synced lyrics along with the song.

var lyricsCommand = discord.SlashCommandCreate{
	Name:        "lyrics",
	Description: "Shows the lyrics of the playing song, or of another song",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionString{
			Name:        "song",
			Description: "The song or link to find the lyrics of, the playing song by default",
		},
	},
}

// maxLyricsLength keeps the lyrics with the rest of the message under Discord's 4000 characters of text.
const maxLyricsLength = 3500

func (c *commands) OnLyrics(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	guildID := e.GuildID()
	track, err := c.lyricsTrack(e.Ctx, guildID, strings.TrimSpace(data.String("song")))
	if err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	lyrics, err := c.Lyrics(e.Ctx, track.Encoded)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get the lyrics", err))
	}
	return e.CreateMessage(ui.CreateComponents(c.lyricsMessage(guildID, track, lyrics)...))
}

// OnPlayerLyricsButton shows the playing song's lyrics to whoever clicked, so the channel isn't filled with them.
func (c *commands) OnPlayerLyricsButton(e *handler.ComponentEvent) error {
	track, err := c.lyricsTrack(e.Ctx, e.GuildID(), "")
	if err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	lyrics, err := c.Lyrics(e.Ctx, track.Encoded)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to get the lyrics", err))
	}
	return e.CreateMessage(onlyYou(ui.CreateComponents(c.lyricsMessage(e.GuildID(), track, lyrics)...)))
}

// lyricsTrack is the song to show the lyrics of: the one song finds, or the guild's playing song.
func (c *commands) lyricsTrack(ctx context.Context, guildID *snowflake.ID, song string) (lavalink.Track, error) {
	if song == "" {
		if guildID != nil {
			if player := c.Lavalink.ExistingPlayer(*guildID); player != nil && player.Track != nil {
				return *player.Track, nil
			}
		}
		return lavalink.Track{}, errors.New("Nothing is playing right now. Name a song to find its lyrics.")
	}
	node := c.Lavalink.BestNode()
	if node == nil {
		return lavalink.Track{}, errors.New("No music server is available right now, please try again later.")
	}
	// The search only finds which song is meant; its title, artist and length are what LRCLIB matches the lyrics by.
	// Spotify has the cleanest titles, so a plain search looks there first.
	tracks, _, err := c.LoadQuery(ctx, node, song, "spsearch")
	if err != nil || len(tracks) == 0 {
		tracks, _, err = c.LoadQuery(ctx, node, song, string(lavalink.SearchTypeYouTubeMusic))
	}
	if err != nil || len(tracks) == 0 {
		return lavalink.Track{}, errors.New("Couldn't find that song.")
	}
	return tracks[0], nil
}

// lyricsMessage shows track's lyrics, or that there are none.
func (c *commands) lyricsMessage(guildID *snowflake.ID, track lavalink.Track, lyrics *botwire.Lyrics) []discord.LayoutComponent {
	title := "### Lyrics · " + ui.Trim(track.Info.Title, 100) + "\n" + ui.Trim(track.Info.Author, 100)
	var header discord.ContainerSubComponent = discord.NewTextDisplay(title)
	if artwork := ui.TrackArtwork(track); artwork != "" {
		header = discord.NewSection(discord.NewTextDisplay(title)).WithAccessory(discord.NewThumbnail(artwork))
	}
	components := []discord.ContainerSubComponent{header, discord.NewSmallSeparator()}

	webPlayer := ""
	if guildID != nil {
		webPlayer = c.WebPlayerURL(*guildID)
	}
	if lyrics == nil {
		components = append(components, discord.NewTextDisplay("Nobody has lyrics for this song."))
		return []discord.LayoutComponent{ui.Container(ui.PrimaryColor, components...)}
	}

	text, cut := lyricsText(lyrics.Text)
	components = append(components, discord.NewTextDisplay(text))
	var footer []string
	if source := lyricsSource(lyrics); source != "" {
		footer = append(footer, "Lyrics from "+source)
	}
	if cut {
		footer = append(footer, "cut short, the full lyrics are on the web player")
	}
	if len(footer) > 0 {
		components = append(components, discord.NewTextDisplay("-# "+strings.Join(footer, " · ")))
	}
	if webPlayer != "" {
		label := "Web player"
		if len(lyrics.Lines) > 0 {
			label = "Sing along on the web player"
		}
		// ?lyrics opens the web player with its lyrics showing.
		components = append(components, discord.NewActionRow(discord.NewLinkButton(label, webPlayer+"?lyrics")))
	}
	return []discord.LayoutComponent{ui.Container(ui.PrimaryColor, components...)}
}

// lyricsText fits the lyrics into a message, cut at a line when they're too long.
func lyricsText(text string) (string, bool) {
	if len(text) <= maxLyricsLength {
		return text, false
	}
	cut := text[:maxLyricsLength]
	if i := strings.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i]
	}
	for !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return strings.TrimSpace(cut) + "\n…", true
}

// lyricsSource names where the lyrics came from, like "Musixmatch via Spotify".
func lyricsSource(lyrics *botwire.Lyrics) string {
	source := lyrics.Source
	if source != "" {
		source = strings.ToUpper(source[:1]) + source[1:]
	}
	switch {
	case lyrics.Provider != "" && source != "" && !strings.EqualFold(lyrics.Provider, source):
		return lyrics.Provider + " via " + source
	case lyrics.Provider != "":
		return lyrics.Provider
	}
	return source
}
