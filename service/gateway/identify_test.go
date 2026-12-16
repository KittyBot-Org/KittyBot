package gateway

import (
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func TestIdentifySlots(t *testing.T) {
	s := newIdentifySlots(2)
	s.interval, s.timeout = 50*time.Millisecond, 200*time.Millisecond
	if wait := s.take(0); wait != 0 {
		t.Fatalf("first login waits %s", wait)
	}
	if wait := s.take(1); wait != 0 {
		t.Errorf("another bucket waits %s", wait)
	}
	if wait := s.take(2); wait <= 50*time.Millisecond {
		t.Errorf("same bucket waits %s during a login", wait)
	}
	s.done(0)
	if wait := s.take(2); wait <= 0 || wait > 50*time.Millisecond {
		t.Errorf("same bucket waits %s after a login", wait)
	}
	time.Sleep(60 * time.Millisecond)
	if wait := s.take(2); wait != 0 {
		t.Errorf("waits %s after the pause", wait)
	}
	// Nobody says that shard 2 is done, so its turn runs out.
	time.Sleep(210 * time.Millisecond)
	if wait := s.take(4); wait != 0 {
		t.Errorf("waits %s for a gateway that is gone", wait)
	}
}

func TestIdentifyWithoutLeader(t *testing.T) {
	// There is no NATS server there, so nobody ever answers.
	nc, err := nats.Connect("nats://127.0.0.1:1", nats.RetryOnFailedConnect(true))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	l := &identifyLimiter{slots: newIdentifySlots(1), nats: nc, grace: 0}
	if err := l.Wait(context.Background(), 3); err != nil {
		t.Fatal(err)
	}
	l.grace = time.Hour
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := l.Wait(ctx, 4); err == nil {
		t.Error("logged in before the grace was over")
	}
}
