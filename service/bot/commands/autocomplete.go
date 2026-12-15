package commands

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"

	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// These autocompletes suggest values for options that would otherwise be a blank box: numbers get presets with what
// they do, and the value being typed comes first, so any value still works.

// typed is what the user has typed into the focused option so far. Number options send it as text while typing.
func typed(e *handler.AutocompleteEvent) string {
	return strings.TrimSpace(strings.Trim(string(e.Data.Focused().Value), `"`))
}

// numberPreset is a suggested value with what it means, like "1 (normal)".
type numberPreset struct {
	value float64
	label string
}

// numberChoices suggests the typed number first, then the presets that start with what was typed.
func numberChoices(input string, integer bool, presets []numberPreset) []discord.AutocompleteChoice {
	choices := make([]discord.AutocompleteChoice, 0, len(presets)+1)
	add := func(value float64, label string) {
		if integer {
			choices = append(choices, discord.AutocompleteChoiceInt{Name: ui.Trim(label, 100), Value: int(value)})
		} else {
			choices = append(choices, discord.AutocompleteChoiceFloat{Name: ui.Trim(label, 100), Value: value})
		}
	}
	formatted := func(value float64) string { return strconv.FormatFloat(value, 'f', -1, 64) }

	exact := false
	for _, preset := range presets {
		if input != "" && formatted(preset.value) == input {
			exact = true
		}
	}
	if value, err := strconv.ParseFloat(input, 64); err == nil && !exact && (!integer || value == float64(int(value))) {
		add(value, formatted(value))
	}
	for _, preset := range presets {
		if input != "" && !strings.HasPrefix(formatted(preset.value), input) {
			continue
		}
		label := formatted(preset.value)
		if preset.label != "" {
			label += " (" + preset.label + ")"
		}
		add(preset.value, label)
	}
	return choices
}

// OnPlayerVolumeAutocomplete suggests common volumes and marks the current one.
func (c *commands) OnPlayerVolumeAutocomplete(e *handler.AutocompleteEvent) error {
	current := -1
	if player := c.Lavalink.ExistingPlayer(*e.GuildID()); player != nil {
		current = player.Volume
	}
	presets := make([]numberPreset, 0, 9)
	for _, volume := range []int{10, 25, 50, 75, 100, 125, 150, 175, 200} {
		label := ""
		switch {
		case volume == current:
			label = "now"
		case volume == 100:
			label = "normal"
		}
		presets = append(presets, numberPreset{value: float64(volume), label: label})
	}
	return e.AutocompleteResult(numberChoices(typed(e), true, presets))
}

// OnPlayerSeekAutocomplete takes positions like 1:30 and suggests points in the playing song. The suggestions are in
// seconds, the default time unit; with another unit chosen it only offers the typed number.
func (c *commands) OnPlayerSeekAutocomplete(e *handler.AutocompleteEvent) error {
	input := typed(e)
	if unit, ok := e.Data.OptInt("time-unit"); ok && unit != int(time.Second) {
		return e.AutocompleteResult(numberChoices(input, true, nil))
	}

	choices := make([]discord.AutocompleteChoice, 0, 6)
	if seconds, ok := parsePosition(input); ok {
		choices = append(choices, discord.AutocompleteChoiceInt{Name: ui.FormatDuration(lavalink.Duration(seconds) * lavalink.Second), Value: seconds})
	}
	if player := c.Lavalink.ExistingPlayer(*e.GuildID()); player != nil && player.Track != nil && !player.Track.Info.IsStream {
		length := int(player.Track.Info.Length / lavalink.Second)
		for _, point := range []struct {
			name    string
			seconds int
		}{
			{"Start", 0},
			{"Quarter", length / 4},
			{"Middle", length / 2},
			{"Three quarters", length * 3 / 4},
		} {
			choices = append(choices, discord.AutocompleteChoiceInt{
				Name:  fmt.Sprintf("%s · %s", ui.FormatDuration(lavalink.Duration(point.seconds)*lavalink.Second), point.name),
				Value: point.seconds,
			})
		}
	}
	return e.AutocompleteResult(choices)
}

// parsePosition reads seconds, or a position like 1:30 or 1:02:30.
func parsePosition(input string) (int, bool) {
	if input == "" {
		return 0, false
	}
	seconds := 0
	for _, part := range strings.Split(input, ":") {
		value, err := strconv.Atoi(part)
		if err != nil || value < 0 {
			return 0, false
		}
		seconds = seconds*60 + value
	}
	return seconds, true
}

// OnPlayerSkipTimeAutocomplete suggests how far /player forward and /player rewind jump.
func (c *commands) OnPlayerSkipTimeAutocomplete(e *handler.AutocompleteEvent) error {
	presets := []numberPreset{{5, "seconds"}, {10, "seconds"}, {15, "seconds"}, {30, "seconds"}, {60, "a minute"}, {120, "two minutes"}}
	return e.AutocompleteResult(numberChoices(typed(e), true, presets))
}

// equalizerBands are the frequencies of Lavalink's 15 equalizer bands.
var equalizerBands = []string{"25 Hz", "40 Hz", "63 Hz", "100 Hz", "160 Hz", "250 Hz", "400 Hz", "630 Hz", "1 kHz", "1.6 kHz", "2.5 kHz", "4 kHz", "6.3 kHz", "10 kHz", "16 kHz"}

// filterPresets are suggested values for the /filter options, by subcommand and option. The defaults are Lavalink's.
var filterPresets = map[string]map[string][]numberPreset{
	"equalizer": {
		"multiplier": {{-0.25, "quietest"}, {0, "unchanged"}, {0.25, "louder"}, {0.5, ""}, {1, "loudest"}},
	},
	"karaoke": {
		"level":        {{0, "off"}, {0.5, ""}, {1, "default"}},
		"mono-level":   {{0, "off"}, {0.5, ""}, {1, "default"}},
		"filter-band":  {{110, ""}, {220, "default"}, {440, ""}},
		"filter-width": {{50, ""}, {100, "default"}, {200, ""}},
	},
	"timescale": {
		"speed": {{0.5, "half"}, {0.75, ""}, {1, "normal"}, {1.25, ""}, {1.5, ""}, {2, "double"}},
		"pitch": {{0.5, "lower"}, {0.8, "nightcore off"}, {1, "normal"}, {1.2, "nightcore"}, {1.5, "higher"}},
		"rate":  {{0.5, "half"}, {0.75, ""}, {1, "normal"}, {1.25, ""}, {1.5, ""}, {2, "double"}},
	},
	"tremolo": {
		"frequency": {{1, ""}, {2, "default"}, {4, ""}, {8, "fast"}},
		"depth":     {{0.25, ""}, {0.5, "default"}, {0.75, ""}, {1, "strongest"}},
	},
	"vibrato": {
		"frequency": {{1, ""}, {2, "default"}, {5, ""}, {14, "fastest"}},
		"depth":     {{0.25, ""}, {0.5, "default"}, {0.75, ""}, {1, "strongest"}},
	},
	"rotation": {
		"hertz": {{0.2, "8D audio"}, {0.5, ""}, {1, ""}, {5, "fast"}, {20, "fastest"}},
	},
	"distortion": {
		"sin-offset": {{0, "default"}, {0.5, ""}, {1, ""}},
		"sin-scale":  {{0.5, ""}, {1, "default"}, {2, ""}},
		"cos-offset": {{0, "default"}, {0.5, ""}, {1, ""}},
		"cos-scale":  {{0.5, ""}, {1, "default"}, {2, ""}},
		"tan-offset": {{0, "default"}, {0.5, ""}, {1, ""}},
		"tan-scale":  {{0.5, ""}, {1, "default"}, {2, ""}},
		"offset":     {{0, "default"}, {0.5, ""}, {1, ""}},
		"scale":      {{0.5, ""}, {1, "default"}, {2, ""}},
	},
	"channel-mix": {
		"left-to-left":   {{0, ""}, {0.5, "mono"}, {1, "default"}},
		"left-to-right":  {{0, "default"}, {0.5, "mono"}, {1, ""}},
		"right-to-left":  {{0, "default"}, {0.5, "mono"}, {1, ""}},
		"right-to-right": {{0, ""}, {0.5, "mono"}, {1, "default"}},
	},
	"low-pass": {
		"smoothing": {{1, "off"}, {10, ""}, {20, "default"}, {50, ""}, {100, "muffled"}},
	},
}

// OnFilterAutocomplete suggests values for every /filter option; the equalizer band shows its frequency.
func (c *commands) OnFilterAutocomplete(e *handler.AutocompleteEvent) error {
	subcommand := ""
	if e.Data.SubCommandName != nil {
		subcommand = *e.Data.SubCommandName
	}
	focused := e.Data.Focused()
	input := typed(e)

	if subcommand == "equalizer" && focused.Name == "band" {
		choices := make([]discord.AutocompleteChoice, 0, len(equalizerBands))
		for band, frequency := range equalizerBands {
			name := fmt.Sprintf("%d · %s", band, frequency)
			if input != "" && !strings.HasPrefix(strconv.Itoa(band), input) && !strings.Contains(strings.ToLower(frequency), strings.ToLower(input)) {
				continue
			}
			choices = append(choices, discord.AutocompleteChoiceInt{Name: name, Value: band})
		}
		return e.AutocompleteResult(choices)
	}
	// Rotation takes whole hertz; the other filter values are decimals.
	return e.AutocompleteResult(numberChoices(input, subcommand == "rotation", filterPresets[subcommand][focused.Name]))
}

// OnTagSearchAutocomplete suggests tag names for /tags search.
func (c *commands) OnTagSearchAutocomplete(e *handler.AutocompleteEvent) error {
	return c.tagNameChoices(e, e.Data.String("query"))
}

// languages are the languages /translate offers, by Google Translate's code.
var languages = []struct{ code, name string }{
	{"auto", "Detect the language"},
	{"en", "English"}, {"de", "German"}, {"fr", "French"}, {"es", "Spanish"}, {"it", "Italian"}, {"pt", "Portuguese"},
	{"nl", "Dutch"}, {"pl", "Polish"}, {"sv", "Swedish"}, {"da", "Danish"}, {"no", "Norwegian"}, {"fi", "Finnish"},
	{"cs", "Czech"}, {"sk", "Slovak"}, {"hu", "Hungarian"}, {"ro", "Romanian"}, {"bg", "Bulgarian"}, {"el", "Greek"},
	{"uk", "Ukrainian"}, {"ru", "Russian"}, {"tr", "Turkish"}, {"ar", "Arabic"}, {"he", "Hebrew"}, {"fa", "Persian"},
	{"hi", "Hindi"}, {"bn", "Bengali"}, {"ur", "Urdu"}, {"th", "Thai"}, {"vi", "Vietnamese"}, {"id", "Indonesian"},
	{"ms", "Malay"}, {"tl", "Filipino"}, {"zh-CN", "Chinese (Simplified)"}, {"zh-TW", "Chinese (Traditional)"},
	{"ja", "Japanese"}, {"ko", "Korean"}, {"hr", "Croatian"}, {"sr", "Serbian"}, {"sl", "Slovenian"},
	{"lt", "Lithuanian"}, {"lv", "Latvian"}, {"et", "Estonian"}, {"is", "Icelandic"}, {"ga", "Irish"},
	{"la", "Latin"}, {"eo", "Esperanto"}, {"sw", "Swahili"}, {"af", "Afrikaans"},
}

// OnTranslateAutocomplete suggests languages by name or code. Only "from" can detect the language.
func (c *commands) OnTranslateAutocomplete(e *handler.AutocompleteEvent) error {
	input := strings.ToLower(typed(e))
	from := e.Data.Focused().Name == "from"
	var exact, starts, contains []discord.AutocompleteChoice
	for _, language := range languages {
		if language.code == "auto" && !from {
			continue
		}
		choice := discord.AutocompleteChoiceString{Name: fmt.Sprintf("%s (%s)", language.name, language.code), Value: language.code}
		name, code := strings.ToLower(language.name), strings.ToLower(language.code)
		switch {
		case input == "" || code == input:
			exact = append(exact, choice)
		case strings.HasPrefix(name, input) || strings.HasPrefix(code, input):
			starts = append(starts, choice)
		case strings.Contains(name, input):
			contains = append(contains, choice)
		}
	}
	choices := slices.Concat(exact, starts, contains)
	return e.AutocompleteResult(choices[:min(len(choices), 25)])
}
