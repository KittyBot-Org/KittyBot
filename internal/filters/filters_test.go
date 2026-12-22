package filters

import (
	"encoding/json/v2"
	"testing"

	"github.com/disgoorg/disgolink/v4/lavalink"
)

func TestEdit(t *testing.T) {
	filters := lavalink.Filters{}
	edit := func(edits ...string) {
		t.Helper()
		for _, e := range edits {
			next, ok := Edit(filters, e)
			if !ok {
				t.Fatalf("unknown edit %q", e)
			}
			filters = next
		}
	}
	expect := func(want string) {
		t.Helper()
		if got := Describe(filters); got != want {
			t.Errorf("filters = %q, want %q", got, want)
		}
	}
	edit(EditSpeedUp, EditSpeedUp, EditBassUp, EditKaraoke)
	expect("speed 1.2×, bass 1 of 4, karaoke")
	// Steps don't pile up rounding errors, so going back is back to normal.
	edit(EditSpeedDown, EditSpeedDown, EditKaraoke, EditBassDown, EditBassDown)
	expect("")
	for range 50 {
		edit(EditSpeedUp, EditPitchDown, EditBassUp)
	}
	expect("speed 5×, pitch 0.2×, bass 4 of 4")
	for _, e := range []string{EditTremolo, EditVibrato, EditRotation, EditLowPass, EditReset} {
		edit(e)
	}
	expect("")
	for _, preset := range Presets {
		edit(EditTremolo, PresetEdit(preset))
		if got := PresetOf(filters); got == nil || got.ID != preset.ID {
			t.Errorf("preset %s reads as %v", preset.ID, got)
		}
	}
	if _, ok := Edit(filters, "nope"); ok {
		t.Error("took an unknown edit")
	}
}

func TestParse(t *testing.T) {
	// What the website gets is what it can send back.
	for _, preset := range Presets {
		data, err := json.Marshal(preset.Filters)
		if err != nil {
			t.Fatal(err)
		}
		filters, err := Parse(data)
		if err != nil || PresetOf(filters) == nil || PresetOf(filters).ID != preset.ID {
			t.Errorf("%s = %v, %v", preset.ID, filters, err)
		}
	}
	filters, err := Parse([]byte(`{"timescale":{"speed":99,"pitch":1},"tremolo":{"frequency":-5,"depth":7},"rotation":{"rotationHz":900},"lowPass":{"smoothing":0}}`))
	if err != nil || filters.Timescale.Speed != MaxScale || filters.Timescale.Rate != 1 || filters.Tremolo.Depth != 1 || filters.Rotation.RotationHz != MaxRotation || filters.LowPass != nil {
		t.Errorf("limits = %+v, %v", filters, err)
	}
	filters, err = Parse([]byte(`{"rotation":{"rotationHz":0.2},"distortion":{"sinScale":99,"scale":0.5},"channelMix":{"leftToLeft":3,"rightToRight":0.5}}`))
	if err != nil || filters.Rotation.RotationHz != 0.2 || *filters.Distortion != (lavalink.Distortion{SinScale: MaxDistortion, Scale: 0.5}) ||
		*filters.ChannelMix != (lavalink.ChannelMix{LeftToLeft: 1, RightToRight: 0.5}) {
		t.Errorf("distortion and channel mix = %+v, %v", filters, err)
	}
	// Neither does anything like this.
	filters, err = Parse([]byte(`{"distortion":{"sinScale":1,"cosScale":1,"tanScale":1,"scale":1},"channelMix":{"leftToLeft":1,"rightToRight":1}}`))
	if err != nil || filters.Distortion != nil || filters.ChannelMix != nil {
		t.Errorf("kept filters that do nothing: %+v, %v", filters, err)
	}
	for _, bad := range []string{`[]`, `{"equalizer":[{"band":99,"gain":1}]}`, `{"equalizer":[{"band":-1}]}`, `{"equalizer":[]}`} {
		if _, err = Parse([]byte(bad)); err == nil {
			t.Errorf("took %s", bad)
		}
	}
}
