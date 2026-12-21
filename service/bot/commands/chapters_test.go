package commands

import (
	"strconv"
	"testing"

	"github.com/disgoorg/disgo/discord"

	"github.com/kittybot-org/kittybot/internal/botwire"
)

func TestChapterMenu(t *testing.T) {
	chapters := make([]botwire.Chapter, 40)
	for i := range chapters {
		chapters[i] = botwire.Chapter{Name: "c" + strconv.Itoa(i), Start: int64(i) * 1000}
	}
	for _, current := range []int{-1, 0, 20, 39} {
		menu := chapterMenu(chapters, current).Components[0].(discord.StringSelectMenuComponent)
		if len(menu.Options) != maxChapterOptions {
			t.Fatalf("current %d: %d options, want %d", current, len(menu.Options), maxChapterOptions)
		}
		if current < 0 {
			continue
		}
		found := false
		for _, option := range menu.Options {
			if option.Default {
				found = option.Value == strconv.FormatInt(chapters[current].Start, 10)
			}
		}
		if !found {
			t.Errorf("current %d: the playing chapter isn't picked in the menu", current)
		}
	}

	start, err := chapterStart(discord.StringSelectMenuInteractionData{Values: []string{"61000"}})
	if err != nil || start.Milliseconds() != 61000 {
		t.Errorf("chapterStart = %v, %v", start, err)
	}
	if _, err = chapterStart(discord.StringSelectMenuInteractionData{Values: []string{"-1"}}); err == nil {
		t.Error("a negative start passed")
	}
}
