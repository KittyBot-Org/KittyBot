package commands

import (
	"testing"
	"time"

	"github.com/kittybot-org/kittybot/internal/moderation"
)

// Each choice's value must read back as its own duration, within what Discord allows, or the modal can't be submitted.
func TestDurationChoices(t *testing.T) {
	for name, tt := range map[string]struct {
		choices []durationChoice
		limit   time.Duration
		picked  time.Duration
	}{
		"timeout":    {timeoutChoices, moderation.MaxTimeout, time.Hour},
		"ban delete": {banDeleteChoices, moderation.MaxBanDeleteMessages, 0},
	} {
		t.Run(name, func(t *testing.T) {
			group := durationChoices("id", tt.choices, tt.picked)
			if n := len(group.Options); n < 2 || n > 10 {
				t.Fatalf("got %d options, a radio group takes 2 to 10", n)
			}
			defaults := 0
			for i, option := range group.Options {
				want := tt.choices[i].duration
				got, err := moderation.ParseDuration(option.Value)
				if option.Value == "0" {
					got, err = 0, nil
				}
				if err != nil || got != want {
					t.Errorf("option %q reads as %v (%v), want %v", option.Value, got, err, want)
				}
				if want > tt.limit {
					t.Errorf("option %q is over the limit %v", option.Value, tt.limit)
				}
				if option.Default {
					defaults++
					if want != tt.picked {
						t.Errorf("option %q is selected, want %v", option.Value, tt.picked)
					}
				}
			}
			if defaults != 1 {
				t.Errorf("%d options are selected, want 1", defaults)
			}
		})
	}
}
