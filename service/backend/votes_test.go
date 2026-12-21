package backend

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func signTopGG(secret string, at time.Time, body string) http.Header {
	timestamp := fmt.Sprint(at.Unix())
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "." + body))
	header := http.Header{}
	header.Set("x-topgg-signature", "t="+timestamp+",v1="+hex.EncodeToString(mac.Sum(nil)))
	return header
}

func TestReadTopGGVote(t *testing.T) {
	const secret = "whs_secret"
	now := time.Unix(1_800_000_000, 0)
	voteBody := `{"type":"vote.create","data":{"id":"808","weight":2,"created_at":"2026-12-19T10:00:00Z","expires_at":"2026-12-19T22:00:00Z",` +
		`"project":{"id":"1","type":"bot","platform":"discord","platform_id":"42"},"query":{},` +
		`"user":{"id":"9","platform_id":"160105994217586689","name":"kitty","avatar_url":"https://cdn.example/a.png"}}}`

	v, err := readTopGGVote(signTopGG(secret, now, voteBody), []byte(voteBody), secret, now)
	if err != nil {
		t.Fatal(err)
	}
	if v.userID != 160105994217586689 || v.id != "808" || v.weight != 2 || v.test || v.ignore || v.name != "kitty" {
		t.Errorf("vote = %+v", v)
	}

	testBody := `{"type":"webhook.test","data":{"id":"1","weight":1,"user":{"platform_id":"160105994217586689"}}}`
	if v, err = readTopGGVote(signTopGG(secret, now, testBody), []byte(testBody), secret, now); err != nil || !v.test {
		t.Errorf("test event = %+v, %v", v, err)
	}

	otherBody := `{"type":"something.new","data":{}}`
	if v, err = readTopGGVote(signTopGG(secret, now, otherBody), []byte(otherBody), secret, now); err != nil || !v.ignore {
		t.Errorf("other event = %+v, %v", v, err)
	}

	unauthorized := map[string]http.Header{
		"wrong secret":    signTopGG("whs_other", now, voteBody),
		"too old":         signTopGG(secret, now.Add(-6*time.Minute), voteBody),
		"from the future": signTopGG(secret, now.Add(6*time.Minute), voteBody),
		"no signature":    {},
		"legacy":          {"Authorization": {secret}},
	}
	for name, header := range unauthorized {
		if _, err = readTopGGVote(header, []byte(voteBody), secret, now); !errors.Is(err, errUnauthorized) {
			t.Errorf("%s: err = %v, want unauthorized", name, err)
		}
	}
	// A changed body doesn't match the signature.
	if _, err = readTopGGVote(signTopGG(secret, now, voteBody), []byte(voteBody+" "), secret, now); !errors.Is(err, errUnauthorized) {
		t.Errorf("changed body: err = %v, want unauthorized", err)
	}
}

func TestReadDiscordBotListVote(t *testing.T) {
	body := []byte(`{"admin":false,"avatar":"abc","username":"kitty","id":"160105994217586689"}`)
	v, err := readDiscordBotListVote(http.Header{"Authorization": {"secret"}}, body, "secret", time.Now())
	if err != nil || v.userID != 160105994217586689 || v.weight != 1 || v.name != "kitty" {
		t.Errorf("vote = %+v, %v", v, err)
	}
	if _, err = readDiscordBotListVote(http.Header{"Authorization": {"wrong"}}, body, "secret", time.Now()); !errors.Is(err, errUnauthorized) {
		t.Errorf("wrong secret: err = %v, want unauthorized", err)
	}
}

func TestCountedVotes(t *testing.T) {
	var c countedVotes
	if c.has("top_gg:1") {
		t.Fatal("an empty list has a vote")
	}
	c.add("top_gg:1")
	if !c.has("top_gg:1") || c.has("top_gg:2") {
		t.Error("counted votes are wrong")
	}
	c.votes["top_gg:1"] = time.Now().Add(-countedVoteAge)
	if c.has("top_gg:1") {
		t.Error("an old vote is still counted")
	}
}
