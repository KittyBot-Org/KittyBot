package cacheclient

import (
	"slices"
	"sync"
	"time"

	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/shards"
)

// shardsAge is how long to trust which shards a gateway has. It only changes when the gateway gets another config.
const shardsAge = 30 * time.Second

// Shards says whose guilds a gateway's cache has.
type Shards struct {
	// IDs are the shards of the gateway, empty for all of them.
	IDs []int `json:"ids,omitempty"`
	// Count is how many shards there are in total.
	Count int `json:"count"`
}

func (s Shards) has(guildID snowflake.ID) bool {
	return len(s.IDs) == 0 || slices.Contains(s.IDs, shards.Of(guildID, s.Count))
}

// source is one gateway's cache.
type source struct {
	base string

	mu sync.Mutex
	// shards has a count of 0 until the gateway told.
	shards  Shards
	checked time.Time
	// checking is set while one request asks the gateway, so the others go on with what is known.
	checking bool
}

// mayHave is whether to ask the gateway about the guild. A gateway that never told its shards may have any guild.
func (c *Client) mayHave(gateway *source, guildID snowflake.ID) bool {
	gateway.mu.Lock()
	known := gateway.shards
	check := !gateway.checking && time.Since(gateway.checked) > shardsAge
	if check {
		gateway.checking = true
	}
	gateway.mu.Unlock()

	if check {
		var current Shards
		ok := c.get(gateway, "/api/shards", &current) && current.Count > 0
		gateway.mu.Lock()
		gateway.checking = false
		// While it is gone, what it said last still counts, but a gateway that just starts is asked again right away.
		if ok {
			gateway.shards = current
			gateway.checked = time.Now()
		} else if known.Count > 0 {
			gateway.checked = time.Now()
		}
		known = gateway.shards
		gateway.mu.Unlock()
	}
	return known.Count == 0 || known.has(guildID)
}
