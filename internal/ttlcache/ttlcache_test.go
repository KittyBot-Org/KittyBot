package ttlcache

import (
	"errors"
	"testing"
	"time"
)

func TestLoadsOnce(t *testing.T) {
	cache := New[string, int](0)
	calls := 0
	load := func() (int, error) {
		calls++
		return 42, nil
	}
	for range 3 {
		if value, err := cache.Get("answer", load); err != nil || value != 42 {
			t.Fatalf("get = %d, %v", value, err)
		}
	}
	// A zero TTL expires at once, so every get loads again.
	if calls != 3 {
		t.Fatalf("loaded %d times with a zero TTL, want 3", calls)
	}

	cache = New[string, int](1 << 62)
	calls = 0
	for range 3 {
		_, _ = cache.Get("answer", load)
	}
	if calls != 1 {
		t.Fatalf("loaded %d times, want 1", calls)
	}
}

func TestGetStale(t *testing.T) {
	cache := NewStale[string, int](time.Millisecond, time.Hour)
	if value, err := cache.GetStale("answer", func() (int, error) { return 1, nil }); value != 1 || err != nil {
		t.Fatalf("first get = %d, %v", value, err)
	}
	time.Sleep(5 * time.Millisecond)

	// The old value comes right away, and the new one loads once however many ask.
	finish := make(chan struct{})
	loads := make(chan struct{}, 5)
	slow := func() (int, error) {
		loads <- struct{}{}
		<-finish
		return 2, nil
	}
	for range 3 {
		if value, err := cache.GetStale("answer", slow); value != 1 || err != nil {
			t.Errorf("stale get = %d, %v", value, err)
		}
	}
	close(finish)
	// Get never answers with an old value.
	if value, err := cache.Get("answer", slow); value != 2 || err != nil {
		t.Errorf("get = %d, %v", value, err)
	}
	if len(loads) > 2 {
		t.Errorf("loaded %d times", len(loads))
	}

	// After a failure there is no old value to fall back on.
	time.Sleep(5 * time.Millisecond)
	failed := errors.New("failed")
	if _, err := cache.Get("answer", func() (int, error) { return 0, failed }); !errors.Is(err, failed) {
		t.Errorf("err = %v", err)
	}
	if value, err := cache.GetStale("answer", func() (int, error) { return 3, nil }); value != 3 || err != nil {
		t.Errorf("get after a failure = %d, %v", value, err)
	}

	short := NewStale[string, int](time.Millisecond, time.Millisecond)
	_, _ = short.GetStale("answer", func() (int, error) { return 1, nil })
	time.Sleep(10 * time.Millisecond)
	if value, _ := short.GetStale("answer", func() (int, error) { return 2, nil }); value != 2 {
		t.Errorf("a value that is too old came back: %d", value)
	}
}
