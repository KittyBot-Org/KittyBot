package commands

import (
	"testing"

	"github.com/disgoorg/disgo/discord"
)

func TestParsePosition(t *testing.T) {
	tests := []struct {
		input   string
		seconds int
		ok      bool
	}{
		{"90", 90, true},
		{"1:30", 90, true},
		{"1:02:30", 3750, true},
		{"0:05", 5, true},
		{"", 0, false},
		{"1:", 0, false},
		{"abc", 0, false},
		{"-5", 0, false},
	}
	for _, tt := range tests {
		seconds, ok := parsePosition(tt.input)
		if seconds != tt.seconds || ok != tt.ok {
			t.Errorf("parsePosition(%q) = %d, %v, want %d, %v", tt.input, seconds, ok, tt.seconds, tt.ok)
		}
	}
}

func choiceNames(choices []discord.AutocompleteChoice) []string {
	names := make([]string, len(choices))
	for i, choice := range choices {
		switch c := choice.(type) {
		case discord.AutocompleteChoiceInt:
			names[i] = c.Name
		case discord.AutocompleteChoiceFloat:
			names[i] = c.Name
		}
	}
	return names
}

func TestNumberChoices(t *testing.T) {
	presets := []numberPreset{{0.5, "half"}, {1, "normal"}, {1.5, ""}}
	tests := []struct {
		name    string
		input   string
		integer bool
		want    []string
	}{
		{"nothing typed shows the presets", "", false, []string{"0.5 (half)", "1 (normal)", "1.5"}},
		{"typed value first, then matching presets", "1", false, []string{"1 (normal)", "1.5"}},
		{"a new value comes first", "1.2", false, []string{"1.2"}},
		{"a typed preset shows once", "1.5", false, []string{"1.5"}},
		{"integers take no decimals", "2.5", true, []string{}},
		{"text is no value", "abc", false, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := choiceNames(numberChoices(tt.input, tt.integer, presets))
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}
