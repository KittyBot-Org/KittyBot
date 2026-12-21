package bot

import (
	"context"
	"testing"

	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/lavalyrics-plugin"
)

func track(id string, author string, title string) lavalink.Track {
	return lavalink.Track{Info: lavalink.TrackInfo{Identifier: id, Author: author, Title: title}}
}

func TestPickNew(t *testing.T) {
	history := []lavalink.Track{track("a", "Artist", "One"), track("b", "Artist", "Two")}
	stream := track("s", "Radio", "Live")
	stream.Info.IsStream = true
	found := []lavalink.Track{
		track("b", "Artist", "Two"),   // played already
		track("x", "artist ", "one"),  // the same song from another source
		stream,                        // never ends, so autoplay would never get a turn again
		track("c", "Artist", "Three"), // new
		track("c", "Artist", "Three"), // twice in the mix
		track("d", "Other", "Four"),   // new
		track("e", "Other", "Five"),   // over the count
	}
	picked := pickNew(found, history, 2)
	if len(picked) != 2 || picked[0].Info.Identifier != "c" || picked[1].Info.Identifier != "d" {
		t.Fatalf("got %+v, want c and d", picked)
	}
}

func TestRecommendationQuery(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"spotify", "sprec:seed_tracks=abc"},
		{"deezer", "dzrec:abc"},
		{"youtube", "https://www.youtube.com/watch?v=abc&list=RDabc"},
	}
	for _, tt := range tests {
		seed := track("abc", "Artist", "Song")
		seed.Info.SourceName = tt.source
		// These sources need no lookup, so no node either.
		got, err := recommendationQuery(context.Background(), nil, seed)
		if err != nil || got != tt.want {
			t.Errorf("%s: got %q, %v, want %q", tt.source, got, err, tt.want)
		}
	}
}

func TestWireLyrics(t *testing.T) {
	if wireLyrics(nil) != nil || wireLyrics(&lavalyrics.Lyrics{SourceName: "spotify"}) != nil {
		t.Fatal("want nil for no lyrics")
	}
	synced := wireLyrics(&lavalyrics.Lyrics{
		SourceName: "spotify",
		Provider:   "Musixmatch",
		Lines: []lavalyrics.Line{
			{Timestamp: 1500 * lavalink.Millisecond, Duration: 2 * lavalink.Second, Line: "first"},
			{Timestamp: 3500 * lavalink.Millisecond, Line: "second"},
		},
	})
	if synced == nil || synced.Text != "first\nsecond" || len(synced.Lines) != 2 || synced.Lines[0].Start != 1500 || synced.Lines[0].Duration != 2000 {
		t.Fatalf("got %+v", synced)
	}
	static := wireLyrics(&lavalyrics.Lyrics{SourceName: "youtube", Text: "  la la la \n"})
	if static == nil || static.Text != "la la la" || static.Lines == nil || len(static.Lines) != 0 {
		t.Fatalf("got %+v", static)
	}
}
