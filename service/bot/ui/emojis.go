package ui

import (
	"embed"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"sync"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
)

//go:embed emojis/*.png
var emojiFiles embed.FS

// Names of the application emojis in emojis/, which SyncEmojis uploads.
// They are solid KittyBot brand color, for message text and secondary buttons. Only IconKitty is the logo in its own colors.
const (
	IconPrevious  = "previous"
	IconPlay      = "play"
	IconMusic     = "music"
	IconPause     = "pause"
	IconStop      = "stop"
	IconAdd       = "add"
	IconNext      = "next"
	IconSeek      = "seek"
	IconVolume    = "volume"
	IconFilter    = "filter"
	IconRepeat    = "repeat"
	IconRepeatOne = "repeat_one"
	IconShuffle   = "shuffle"
	IconClear     = "clear"
	IconLike      = "like"
	IconUnlike    = "unlike"
	IconBell      = "bell"
	IconKnob      = "knob"
	IconHourglass = "hourglass"
	IconLive      = "live"
	IconKitty     = "kitty"
	IconList      = "list"
	IconMoon      = "moon"
	IconPalm      = "palm"
	IconCloud     = "cloud"
	IconMic       = "mic"
	IconBoom      = "boom"

	// The website's link previews use these, by name (see service/backend/linkpreview.go).
	IconDashboard  = "dashboard"
	IconCommands   = "commands"
	IconHeadphones = "headphones"
	IconStatus     = "status"
	IconLock       = "lock"
	IconChat       = "chat"
	IconCode       = "code"
	IconShield     = "shield"
	IconTag        = "tag"
	IconDoor       = "door"
	IconSparkle    = "sparkle"
	IconOnline     = "online"
	IconOffline    = "offline"
	IconWarning    = "warning"
	IconUser       = "user"
	IconHome       = "home"
	IconBlock      = "block"
	IconSettings   = "settings"
	IconPlaylist   = "playlist"
)

// Icon returns the application emoji with the given name as message markup.
func Icon(name string) string {
	emoji := Emoji(name)
	return fmt.Sprintf("<:%s:%s>", emoji.Name, emoji.ID)
}

// StartsWithIcon is whether the text starts with one of the application emojis, also when Discord only left its name.
// An emoji of a server with the same name has another ID and doesn't count.
func StartsWithIcon(text string) bool {
	for name := range emojiFileNames {
		if strings.HasPrefix(text, Icon(name)) || strings.HasPrefix(text, ":"+name+":") {
			return true
		}
	}
	return false
}

// emojiFileNames are the files in emojis/ by the name of their emoji.
var emojiFileNames = func() map[string]string {
	files, err := emojiFiles.ReadDir("emojis")
	if err != nil {
		panic(err)
	}
	names := make(map[string]string, len(files))
	for _, file := range files {
		names[strings.TrimSuffix(file.Name(), path.Ext(file.Name()))] = file.Name()
	}
	return names
}()

var (
	emojisMu sync.RWMutex
	emojis   = map[string]snowflake.ID{}
)

// Emoji returns the application emoji with the given name. SyncEmojis must have run first.
func Emoji(name string) discord.ComponentEmoji {
	emojisMu.RLock()
	defer emojisMu.RUnlock()

	return discord.ComponentEmoji{ID: emojis[name], Name: name}
}

// SyncEmojis uploads the embedded emojis the application doesn't have yet and remembers all their IDs. Only the bot manages
// the application's emojis, so it deletes all others.
func SyncEmojis(client rest.Applications, applicationID snowflake.ID) error {
	existing, err := client.GetApplicationEmojis(applicationID)
	if err != nil {
		return fmt.Errorf("get application emojis: %w", err)
	}
	ids := make(map[string]snowflake.ID, len(existing))
	for _, emoji := range existing {
		ids[emoji.Name] = emoji.ID
	}

	// Remove emojis that were dropped or renamed, so they don't count against the application's emoji limit.
	for name, id := range ids {
		if _, ok := emojiFileNames[name]; ok {
			continue
		}
		if err = client.DeleteApplicationEmoji(applicationID, id); err != nil {
			return fmt.Errorf("delete application emoji %s: %w", name, err)
		}
		slog.Info("deleted application emoji", slog.String("name", name), slog.String("id", id.String()))
		delete(ids, name)
	}

	for name, file := range emojiFileNames {
		if _, ok := ids[name]; ok {
			continue
		}
		data, err := emojiFiles.ReadFile("emojis/" + file)
		if err != nil {
			return err
		}
		emoji, err := client.CreateApplicationEmoji(applicationID, discord.EmojiCreate{
			Name:  name,
			Image: *discord.NewIconRaw(discord.IconTypePNG, data),
		})
		if err != nil {
			return fmt.Errorf("create application emoji %s: %w", name, err)
		}
		slog.Info("created application emoji", slog.String("name", name), slog.String("id", emoji.ID.String()))
		ids[name] = emoji.ID
	}

	emojisMu.Lock()
	emojis = ids
	emojisMu.Unlock()
	return nil
}
