package votelinks

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	got := Parse([]string{"https://top.gg/bot/1/vote", " ", "https://www.discordbotlist.com/bots/kittybot/upvote"})
	want := []Link{
		{Name: "top.gg", URL: "https://top.gg/bot/1/vote"},
		{Name: "discordbotlist.com", URL: "https://www.discordbotlist.com/bots/kittybot/upvote"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse = %+v, want %+v", got, want)
	}

	if got = Parse(nil); got == nil || len(got) != 0 {
		t.Errorf("no links = %#v, want an empty list", got)
	}
}
