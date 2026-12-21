package bot

import (
	"testing"

	"github.com/disgoorg/snowflake/v2"
)

func TestChannelAllowed(t *testing.T) {
	tests := []struct {
		name     string
		allowed  []int64
		channel  snowflake.ID
		parent   snowflake.ID
		expected bool
	}{
		{"empty list allows all", nil, 1, 0, true},
		{"listed", []int64{1, 2}, 2, 0, true},
		{"not listed", []int64{1, 2}, 3, 0, false},
		{"thread of a listed channel", []int64{1}, 5, 1, true},
		{"thread of another channel", []int64{1}, 5, 4, false},
	}
	for _, test := range tests {
		if got := channelAllowed(test.allowed, test.channel, test.parent); got != test.expected {
			t.Errorf("%s: got %v, want %v", test.name, got, test.expected)
		}
	}
}

func TestMentionChannels(t *testing.T) {
	tests := map[string][]int64{
		"<#1>":               {1},
		"<#1> or <#2>":       {1, 2},
		"<#1>, <#2> or <#3>": {1, 2, 3},
	}
	for want, ids := range tests {
		if got := MentionChannels(ids); got != want {
			t.Errorf("MentionChannels(%v) = %q, want %q", ids, got, want)
		}
	}
}
