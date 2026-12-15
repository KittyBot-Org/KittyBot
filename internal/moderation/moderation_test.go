package moderation

import (
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	tests := []struct {
		text string
		want time.Duration
		err  bool
	}{
		{text: "10m", want: 10 * time.Minute},
		{text: "1h30m", want: 90 * time.Minute},
		{text: "2d", want: 48 * time.Hour},
		{text: " 1D12h ", want: 36 * time.Hour},
		{text: "28d", want: MaxTimeout},
		{text: "soon", err: true},
		{text: "d", err: true},
		{text: "", err: true},
	}
	for _, test := range tests {
		got, err := ParseDuration(test.text)
		if test.err {
			if err == nil {
				t.Errorf("ParseDuration(%q) = %v, want an error", test.text, got)
			}
			continue
		}
		if err != nil || got != test.want {
			t.Errorf("ParseDuration(%q) = %v, %v, want %v", test.text, got, err, test.want)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	tests := map[time.Duration]string{
		0:                                "0s",
		45 * time.Second:                 "45s",
		10 * time.Minute:                 "10m",
		90 * time.Minute:                 "1h30m",
		50*time.Hour + 5*time.Second:     "2d2h5s",
		7 * 24 * time.Hour:               "7d",
		24*time.Hour + time.Minute + 999: "1d1m",
	}
	for duration, want := range tests {
		if got := FormatDuration(duration); got != want {
			t.Errorf("FormatDuration(%v) = %q, want %q", duration, got, want)
		}
		if duration%time.Second == 0 {
			// FormatDuration writes what ParseDuration reads.
			if parsed, err := ParseDuration(FormatDuration(duration)); err != nil || parsed != duration {
				t.Errorf("ParseDuration(FormatDuration(%v)) = %v, %v", duration, parsed, err)
			}
		}
	}
}

func TestActionPermissions(t *testing.T) {
	for _, action := range Actions {
		if !action.Valid() {
			t.Errorf("%s is not valid", action)
		}
		if action.Permission() == 0 {
			t.Errorf("%s needs no permission", action)
		}
	}
	if Action("explode").Valid() {
		t.Error("an unknown action is valid")
	}
}
