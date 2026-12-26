package ui

import (
	"strings"
	"sync"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
)

var (
	commandIDsMu sync.RWMutex
	commandIDs   = map[string]snowflake.ID{}
)

// SetCommandIDs remembers the IDs Discord gave the slash commands, which mentions need.
func SetCommandIDs(commands []discord.ApplicationCommand) {
	ids := make(map[string]snowflake.ID, len(commands))
	for _, command := range commands {
		if command.Type() != discord.ApplicationCommandTypeSlash {
			continue
		}
		// With commands in some guilds only, the first one's IDs win.
		if _, ok := ids[command.Name()]; !ok {
			ids[command.Name()] = command.ID()
		}
	}
	commandIDsMu.Lock()
	commandIDs = ids
	commandIDsMu.Unlock()
}

// Command mentions the slash command at path, like "play" or "player skip", so members can click it to use it.
// Without its ID, it writes the command as `/player skip`.
func Command(path string) string {
	name, _, _ := strings.Cut(path, " ")
	commandIDsMu.RLock()
	id, ok := commandIDs[name]
	commandIDsMu.RUnlock()
	if !ok {
		return "`/" + path + "`"
	}
	return "</" + path + ":" + id.String() + ">"
}
