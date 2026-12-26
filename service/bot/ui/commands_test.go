package ui

import (
	"encoding/json/v2"
	"testing"

	"github.com/disgoorg/disgo/discord"
)

func TestCommand(t *testing.T) {
	var commands []discord.ApplicationCommand
	if err := json.Unmarshal([]byte(`[
		{"id": "123", "type": 1, "name": "player", "description": "Controls the music player"},
		{"id": "456", "type": 3, "name": "Report message"}
	]`), &commands, discord.UnmarshalOptions); err != nil {
		t.Fatal(err)
	}
	SetCommandIDs(commands)
	t.Cleanup(func() { SetCommandIDs(nil) })

	for path, want := range map[string]string{
		"player":      "</player:123>",
		"player skip": "</player skip:123>",
		// Without an ID, the command is plain text.
		"play": "`/play`",
		// Message commands can't be mentioned.
		"Report message": "`/Report message`",
	} {
		if got := Command(path); got != want {
			t.Errorf("Command(%q) = %q, want %q", path, got, want)
		}
	}
}
