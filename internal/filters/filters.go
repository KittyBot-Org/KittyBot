// Package filters has what the filter editors on the website and in Discord share: presets, limits, and how to say what
// a set of filters does.
package filters

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/disgoorg/disgolink/v4/lavalink"
)

// Preset is a ready set of filters. It replaces all the others.
type Preset struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Emoji is what the website shows. Icon names the bot's application emoji for it, see service/bot/ui/emojis.go.
	Emoji   string           `json:"emoji"`
	Icon    string           `json:"-"`
	Filters lavalink.Filters `json:"filters"`
}

// MaxBass is the strongest bass level, see Bass.
const MaxBass = 4

// Lavalink has no upper limits for these, but past them there is nothing left to listen to.
const (
	// MinScale and MaxScale limit the speed, pitch and rate, where 1 is normal.
	MinScale = 0.2
	MaxScale = 5
	// MaxRotation is the fastest rotation per second, in either direction.
	MaxRotation = 20
	// MaxDistortion limits the distortion's scales and offsets, in either direction.
	MaxDistortion = 10
)

// Presets are the presets the editors offer.
var Presets = []Preset{
	{ID: "bass", Name: "Bass boost", Emoji: "🔊", Icon: "kb_i_volume", Filters: lavalink.Filters{Equalizer: Bass(2)}},
	{ID: "strong-bass", Name: "Strong bass", Emoji: "💥", Icon: "kb_i_boom", Filters: lavalink.Filters{Equalizer: Bass(MaxBass)}},
	{ID: "nightcore", Name: "Nightcore", Emoji: "🌙", Icon: "kb_i_moon", Filters: lavalink.Filters{Timescale: &lavalink.Timescale{Speed: 1.2, Pitch: 1.2, Rate: 1}}},
	{ID: "vaporwave", Name: "Vaporwave", Emoji: "🌴", Icon: "kb_i_palm", Filters: lavalink.Filters{Timescale: &lavalink.Timescale{Speed: 0.85, Pitch: 0.8, Rate: 1}}},
	{ID: "8d", Name: "8D audio", Emoji: "🎧", Icon: "kb_i_headphones", Filters: lavalink.Filters{Rotation: defaultRotation()}},
	{ID: "karaoke", Name: "Karaoke", Emoji: "🎤", Icon: "kb_i_mic", Filters: lavalink.Filters{Karaoke: defaultKaraoke()}},
	{ID: "soft", Name: "Soft", Emoji: "☁️", Icon: "kb_i_cloud", Filters: lavalink.Filters{LowPass: defaultLowPass()}},
}

func defaultKaraoke() *lavalink.Karaoke {
	return &lavalink.Karaoke{Level: 1, MonoLevel: 1, FilterBand: 220, FilterWidth: 100}
}

func defaultTremolo() *lavalink.Tremolo   { return &lavalink.Tremolo{Frequency: 4, Depth: 0.5} }
func defaultVibrato() *lavalink.Vibrato   { return &lavalink.Vibrato{Frequency: 4, Depth: 0.5} }
func defaultRotation() *lavalink.Rotation { return &lavalink.Rotation{RotationHz: 0.2} }
func defaultLowPass() *lavalink.LowPass   { return &lavalink.LowPass{Smoothing: 20} }

// Bass is the equalizer for a bass level from 0, which is none, to MaxBass.
func Bass(level int) *lavalink.Equalizer {
	level = min(max(level, 0), MaxBass)
	if level == 0 {
		return nil
	}
	full := lavalink.Equalizer{0.4, 0.3, 0.2, 0.1, 0, -0.1, -0.2, -0.2, -0.2, -0.2, -0.2, -0.2, -0.2, -0.2, -0.2}
	for band := range full {
		full[band] *= float32(level) / MaxBass
	}
	return &full
}

// BassLevel is the bass level of an equalizer, see Bass. ok is false when it is set some other way.
func BassLevel(equalizer *lavalink.Equalizer) (level int, ok bool) {
	for level = range MaxBass + 1 {
		if sameEqualizer(equalizer, Bass(level)) {
			return level, true
		}
	}
	return 0, false
}

func sameEqualizer(a *lavalink.Equalizer, b *lavalink.Equalizer) bool {
	var x, y lavalink.Equalizer
	if a != nil {
		x = *a
	}
	if b != nil {
		y = *b
	}
	for band := range x {
		if math.Abs(float64(x[band]-y[band])) > 0.001 {
			return false
		}
	}
	return true
}

// Parse reads filters someone sent, in Lavalink's format, and cleans them, see Clean.
func Parse(data []byte) (lavalink.Filters, error) {
	// lavalink.Equalizer trusts its bands, so look at them first.
	var check struct {
		Equalizer []struct {
			Band int `json:"band"`
		} `json:"equalizer"`
	}
	if err := json.Unmarshal(data, &check); err != nil {
		return lavalink.Filters{}, err
	}
	if check.Equalizer != nil {
		if len(check.Equalizer) != len(lavalink.Equalizer{}) {
			return lavalink.Filters{}, errors.New("the equalizer needs all of its bands")
		}
		for i, band := range check.Equalizer {
			if band.Band != i {
				return lavalink.Filters{}, errors.New("the equalizer's bands are out of order")
			}
		}
	}
	var filters lavalink.Filters
	if err := json.Unmarshal(data, &filters); err != nil {
		return lavalink.Filters{}, err
	}
	return Clean(filters), nil
}

// Clean keeps the filters within what Lavalink takes and what is bearable to listen to, and drops those that do nothing.
func Clean(filters lavalink.Filters) lavalink.Filters {
	var clean lavalink.Filters
	if filters.Equalizer != nil && !sameEqualizer(filters.Equalizer, nil) {
		equalizer := *filters.Equalizer
		for band := range equalizer {
			equalizer[band] = clamp(equalizer[band], -0.25, 1)
		}
		clean.Equalizer = &equalizer
	}
	if t := filters.Timescale; t != nil {
		scale := lavalink.Timescale{Speed: clampScale(t.Speed), Pitch: clampScale(t.Pitch), Rate: clampScale(t.Rate)}
		if scale != (lavalink.Timescale{Speed: 1, Pitch: 1, Rate: 1}) {
			clean.Timescale = &scale
		}
	}
	if t := filters.Tremolo; t != nil && t.Depth > 0 {
		clean.Tremolo = &lavalink.Tremolo{Frequency: clamp(t.Frequency, 0.1, 20), Depth: clamp(t.Depth, 0.01, 1)}
	}
	if v := filters.Vibrato; v != nil && v.Depth > 0 {
		clean.Vibrato = &lavalink.Vibrato{Frequency: clamp(v.Frequency, 0.1, 14), Depth: clamp(v.Depth, 0.01, 1)}
	}
	if r := filters.Rotation; r != nil && r.RotationHz != 0 {
		clean.Rotation = &lavalink.Rotation{RotationHz: clamp(r.RotationHz, -MaxRotation, MaxRotation)}
	}
	// With scales of 1 and no offsets Lavalink turns the distortion off.
	if d := filters.Distortion; d != nil && *d != (lavalink.Distortion{SinScale: 1, CosScale: 1, TanScale: 1, Scale: 1}) {
		distortion := *d
		for _, value := range []*float32{
			&distortion.SinOffset, &distortion.SinScale, &distortion.CosOffset, &distortion.CosScale,
			&distortion.TanOffset, &distortion.TanScale, &distortion.Offset, &distortion.Scale,
		} {
			*value = clamp(*value, -MaxDistortion, MaxDistortion)
		}
		clean.Distortion = &distortion
	}
	if m := filters.ChannelMix; m != nil && *m != (lavalink.ChannelMix{LeftToLeft: 1, RightToRight: 1}) {
		clean.ChannelMix = &lavalink.ChannelMix{
			LeftToLeft:   clamp(m.LeftToLeft, 0, 1),
			LeftToRight:  clamp(m.LeftToRight, 0, 1),
			RightToLeft:  clamp(m.RightToLeft, 0, 1),
			RightToRight: clamp(m.RightToRight, 0, 1),
		}
	}
	if k := filters.Karaoke; k != nil && (k.Level != 0 || k.MonoLevel != 0) {
		clean.Karaoke = &lavalink.Karaoke{
			Level:       clamp(k.Level, 0, 1),
			MonoLevel:   clamp(k.MonoLevel, 0, 1),
			FilterBand:  clamp(k.FilterBand, 0, 20000),
			FilterWidth: clamp(k.FilterWidth, 0, 20000),
		}
	}
	// A smoothing of 1 or less is off.
	if l := filters.LowPass; l != nil && l.Smoothing > 1 {
		clean.LowPass = &lavalink.LowPass{Smoothing: clamp(l.Smoothing, 1, 100)}
	}
	return clean
}

func clamp[T float32 | float64](value T, low T, high T) T {
	return min(max(value, low), high)
}

// clampScale limits a speed or pitch. 0, when it wasn't set, is the normal one.
func clampScale(value float64) float64 {
	if value == 0 {
		return 1
	}
	return clamp(math.Round(value*100)/100, MinScale, MaxScale)
}

// Same is whether two sets of filters sound the same.
func Same(a lavalink.Filters, b lavalink.Filters) bool {
	x, errX := json.Marshal(Clean(a))
	y, errY := json.Marshal(Clean(b))
	return errX == nil && errY == nil && string(x) == string(y)
}

// PresetOf is the preset the filters are, nil when they are something else.
func PresetOf(filters lavalink.Filters) *Preset {
	current := Clean(filters)
	for i, preset := range Presets {
		if Describe(current) == Describe(preset.Filters) && sameEqualizer(current.Equalizer, preset.Filters.Equalizer) {
			return &Presets[i]
		}
	}
	return nil
}

// Name is the name of the filters' preset, or what they do. It is empty when there are none.
func Name(filters lavalink.Filters) string {
	if preset := PresetOf(filters); preset != nil {
		return preset.Name
	}
	return Describe(filters)
}

// Describe says what the filters do, like "speed 1.2×, karaoke". It is empty when they do nothing.
func Describe(filters lavalink.Filters) string {
	filters = Clean(filters)
	var parts []string
	if t := filters.Timescale; t != nil {
		for _, scale := range []struct {
			name  string
			value float64
		}{{"speed", t.Speed}, {"pitch", t.Pitch}, {"rate", t.Rate}} {
			if scale.value != 1 {
				parts = append(parts, fmt.Sprintf("%s %g×", scale.name, scale.value))
			}
		}
	}
	if filters.Equalizer != nil {
		if level, ok := BassLevel(filters.Equalizer); ok {
			parts = append(parts, fmt.Sprintf("bass %d of %d", level, MaxBass))
		} else {
			parts = append(parts, "a custom equalizer")
		}
	}
	if r := filters.Rotation; r != nil {
		parts = append(parts, fmt.Sprintf("rotation %g/s", r.RotationHz))
	}
	for _, filter := range []struct {
		on   bool
		name string
	}{
		{filters.Karaoke != nil, "karaoke"},
		{filters.Tremolo != nil, "tremolo"},
		{filters.Vibrato != nil, "vibrato"},
		{filters.LowPass != nil, "low pass"},
		{filters.Distortion != nil, "distortion"},
		{filters.ChannelMix != nil, "channel mix"},
	} {
		if filter.on {
			parts = append(parts, filter.name)
		}
	}
	return strings.Join(parts, ", ")
}

// The edits of the Discord editor's buttons.
const (
	EditReset     = "reset"
	EditSpeedDown = "speed-down"
	EditSpeedUp   = "speed-up"
	EditPitchDown = "pitch-down"
	EditPitchUp   = "pitch-up"
	EditBassDown  = "bass-down"
	EditBassUp    = "bass-up"
	EditKaraoke   = "karaoke"
	EditTremolo   = "tremolo"
	EditVibrato   = "vibrato"
	EditRotation  = "rotation"
	EditLowPass   = "low-pass"
)

// Edit returns the filters after an edit, which is one of the buttons' or a PresetEdit. ok is false for an unknown one.
func Edit(current lavalink.Filters, edit string) (lavalink.Filters, bool) {
	if i := slices.IndexFunc(Presets, func(preset Preset) bool { return PresetEdit(preset) == edit }); i >= 0 {
		return Clean(Presets[i].Filters), true
	}
	filters := Clean(current)
	scale := lavalink.Timescale{Speed: 1, Pitch: 1, Rate: 1}
	if filters.Timescale != nil {
		scale = *filters.Timescale
	}
	// A custom equalizer starts over at the first bass level.
	bass, _ := BassLevel(filters.Equalizer)
	switch edit {
	case EditReset:
		return lavalink.Filters{}, true
	case EditSpeedDown:
		scale.Speed -= 0.1
	case EditSpeedUp:
		scale.Speed += 0.1
	case EditPitchDown:
		scale.Pitch -= 0.1
	case EditPitchUp:
		scale.Pitch += 0.1
	case EditBassDown:
		filters.Equalizer = Bass(bass - 1)
	case EditBassUp:
		filters.Equalizer = Bass(bass + 1)
	case EditKaraoke:
		filters.Karaoke = toggle(filters.Karaoke, defaultKaraoke)
	case EditTremolo:
		filters.Tremolo = toggle(filters.Tremolo, defaultTremolo)
	case EditVibrato:
		filters.Vibrato = toggle(filters.Vibrato, defaultVibrato)
	case EditRotation:
		filters.Rotation = toggle(filters.Rotation, defaultRotation)
	case EditLowPass:
		filters.LowPass = toggle(filters.LowPass, defaultLowPass)
	default:
		return lavalink.Filters{}, false
	}
	filters.Timescale = &scale
	return Clean(filters), true
}

// PresetEdit is the edit that picks the preset.
func PresetEdit(preset Preset) string { return "preset-" + preset.ID }

func toggle[T any](current *T, on func() *T) *T {
	if current != nil {
		return nil
	}
	return on()
}
