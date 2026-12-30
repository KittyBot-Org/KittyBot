package commands

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

func TestLyricsText(t *testing.T) {
	if text, cut := lyricsText("short"); text != "short" || cut {
		t.Fatalf("got %q, %v", text, cut)
	}
	long := strings.Repeat("a line of the song\n", 300)
	text, cut := lyricsText(long)
	if !cut || len(text) > maxLyricsLength+4 || !strings.HasSuffix(text, "song\n…") {
		t.Fatalf("got %d characters, cut %v, ending %q", len(text), cut, text[len(text)-10:])
	}
	// Without line breaks it still cuts between characters.
	text, _ = lyricsText(strings.Repeat("ä", maxLyricsLength))
	if !utf8.ValidString(text) {
		t.Fatal("cut in the middle of a character")
	}
}

func TestLyricsSource(t *testing.T) {
	tests := []struct {
		lyrics botwire.Lyrics
		want   string
	}{
		{botwire.Lyrics{Source: "spotify", Provider: "Musixmatch"}, "Musixmatch via Spotify"},
		{botwire.Lyrics{Source: "deezer", Provider: "Deezer"}, "Deezer"},
		{botwire.Lyrics{Source: "youtube"}, "Youtube"},
		{botwire.Lyrics{}, ""},
	}
	for _, tt := range tests {
		if got := lyricsSource(&tt.lyrics); got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}

func TestLiveLyricsText(t *testing.T) {
	var lines []botwire.LyricsLine
	for _, line := range []string{"one", "two", "", "four", "five", "six", "seven", "eight"} {
		lines = append(lines, botwire.LyricsLine{Line: line})
	}
	note := ui.Icon(ui.IconMusic)
	tests := []struct {
		current int
		want    string
	}{
		// Before the first line a note stands in for it.
		{-1, "### " + note + "\none\ntwo\n" + note + "\nfour"},
		{0, "### one\ntwo\n" + note + "\nfour\nfive"},
		{3, "-# two\n-# " + note + "\n### four\nfive\nsix\nseven\neight"},
		{7, "-# six\n-# seven\n### eight"},
	}
	for _, tt := range tests {
		if got := liveLyricsText(lines, tt.current); got != tt.want {
			t.Errorf("line %d: got %q, want %q", tt.current, got, tt.want)
		}
	}
}
