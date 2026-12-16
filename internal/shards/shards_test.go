package shards

import "testing"

func TestSet(t *testing.T) {
	for text, want := range map[string]string{
		"": "all", "All": "all", "0": "0", "0-3": "0-3", " 7, 0-2 ,1-3": "0-3,7", "5,3,4,9": "3-5,9",
	} {
		var set Set
		if err := set.UnmarshalText([]byte(text)); err != nil || set.String() != want {
			t.Errorf("%q = %s, %v, want %s", text, set, err, want)
		}
	}
	for _, text := range []string{"a", "3-1", "-1", "1,", "0-99999999999", "1-2-3"} {
		if err := new(Set).UnmarshalText([]byte(text)); err == nil {
			t.Errorf("took %q", text)
		}
	}
	var some, all Set
	_ = some.UnmarshalText([]byte("0-1,3"))
	if !some.Has(3) || some.Has(2) || !all.Has(99) {
		t.Error("has the wrong shards")
	}
	for count, ok := range map[int]bool{0: false, 3: false, 4: true} {
		if err := some.Validate(count); (err == nil) != ok {
			t.Errorf("%s of %d: %v", some, count, err)
		}
	}
	if all.Validate(0) != nil {
		t.Error("all shards need a count")
	}
}
