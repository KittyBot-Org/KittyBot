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
// They are solid KittyBot brand color, for message text and secondary buttons.
const (
	// emojiPrefix marks the application emojis SyncEmojis manages. Any of them without an embedded file are deleted.
	emojiPrefix = "kb_"

	IconPrevious  = "kb_i_previous"
	IconPlay      = "kb_i_play"
	IconMusic     = "kb_i_music"
	IconPause     = "kb_i_pause"
	IconStop      = "kb_i_stop"
	IconAdd       = "kb_i_add"
	IconNext      = "kb_i_next"
	IconSeek      = "kb_i_seek"
	IconVolume    = "kb_i_volume"
	IconFilter    = "kb_i_filter"
	IconRepeat    = "kb_i_repeat"
	IconRepeatOne = "kb_i_repeat_one"
	IconShuffle   = "kb_i_shuffle"
	IconClear     = "kb_i_clear"
	IconLike      = "kb_i_like"
	IconUnlike    = "kb_i_unlike"
	IconBell      = "kb_i_bell"
	IconKnob      = "kb_i_knob"
	IconHourglass = "kb_i_hourglass"
	IconLive      = "kb_i_live"
	IconKitty     = "kb_i_kitty"
	IconList      = "kb_i_list"
	IconMoon      = "kb_i_moon"
	IconPalm      = "kb_i_palm"
	IconCloud     = "kb_i_cloud"
	IconMic       = "kb_i_mic"
	IconBoom      = "kb_i_boom"

	// The website's link previews use these, by name (see service/backend/linkpreview.go).
	IconDashboard  = "kb_i_dashboard"
	IconCommands   = "kb_i_commands"
	IconHeadphones = "kb_i_headphones"
	IconStatus     = "kb_i_status"
	IconLock       = "kb_i_lock"
	IconChat       = "kb_i_chat"
	IconCode       = "kb_i_code"
	IconShield     = "kb_i_shield"
	IconTag        = "kb_i_tag"
	IconDoor       = "kb_i_door"
	IconSparkle    = "kb_i_sparkle"
	IconOnline     = "kb_i_online"
	IconOffline    = "kb_i_offline"
	IconWarning    = "kb_i_warning"
	IconUser       = "kb_i_user"
	IconHome       = "kb_i_home"
	IconBlock      = "kb_i_block"
	IconSettings   = "kb_i_settings"
	IconPlaylist   = "kb_i_playlist"
)

// Icon returns the application emoji with the given name as message markup.
func Icon(name string) string {
	emoji := Emoji(name)
	return fmt.Sprintf("<:%s:%s>", emoji.Name, emoji.ID)
}

// StartsWithIcon is whether the text starts with one of the application emojis, also when Discord only left its name.
func StartsWithIcon(text string) bool {
	return strings.HasPrefix(strings.TrimPrefix(text, "<"), ":"+emojiPrefix)
}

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

// SyncEmojis uploads the embedded emojis the application doesn't have yet and remembers all their IDs.
func SyncEmojis(client rest.Applications, applicationID snowflake.ID) error {
	existing, err := client.GetApplicationEmojis(applicationID)
	if err != nil {
		return fmt.Errorf("get application emojis: %w", err)
	}
	ids := make(map[string]snowflake.ID, len(existing))
	for _, emoji := range existing {
		ids[emoji.Name] = emoji.ID
	}

	files, err := emojiFiles.ReadDir("emojis")
	if err != nil {
		return err
	}
	embedded := make(map[string]struct{}, len(files))
	for _, file := range files {
		embedded[strings.TrimSuffix(file.Name(), path.Ext(file.Name()))] = struct{}{}
	}

	// Remove our emojis that were dropped or renamed, so they don't count against the application's emoji limit.
	for name, id := range ids {
		if _, ok := embedded[name]; ok || !strings.HasPrefix(name, emojiPrefix) {
			continue
		}
		if err = client.DeleteApplicationEmoji(applicationID, id); err != nil {
			return fmt.Errorf("delete application emoji %s: %w", name, err)
		}
		slog.Info("deleted application emoji", slog.String("name", name), slog.String("id", id.String()))
		delete(ids, name)
	}

	for _, file := range files {
		name := strings.TrimSuffix(file.Name(), path.Ext(file.Name()))
		if _, ok := ids[name]; ok {
			continue
		}
		data, err := emojiFiles.ReadFile("emojis/" + file.Name())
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
