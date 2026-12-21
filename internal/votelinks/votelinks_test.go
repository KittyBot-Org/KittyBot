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

	widgets := WithWidgets(append(want, Link{Name: "other.example", URL: "https://other.example/vote"}), "42")
	if widgets[0].Widget != "https://top.gg/api/v1/widgets/large/discord/bot/42" ||
		widgets[1].Widget != "https://discordbotlist.com/api/v1/bots/42/widget" || widgets[2].Widget != "" {
		t.Errorf("widgets = %+v", widgets)
	}
	if want[0].Widget != "" {
		t.Error("WithWidgets changed the links it got")
	}

	if got = Parse(nil); got == nil || len(got) != 0 {
		t.Errorf("no links = %#v, want an empty list", got)
	}
}
