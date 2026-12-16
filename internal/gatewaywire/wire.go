package gatewaywire

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/snowflake/v2"
)

const (
	// SubjectAllEvents has the events of every shard, see EventsSubject.
	SubjectAllEvents = subjectEvents + "*"
	subjectEvents    = "kittybot.gateway.events."
	SubjectSend      = "kittybot.gateway.send"
	SubjectShards    = "kittybot.gateway.shards"
	SubjectInfo      = "kittybot.gateway.info"
)

// EventsSubject is the subject the gateway publishes a shard's events on. Each bot listens to the shards it handles.
func EventsSubject(shardID int) string {
	return subjectEvents + strconv.Itoa(shardID)
}

// Event is one Discord dispatch, published to the bot that handles its shard.
type Event struct {
	Type     gateway.EventType `json:"type"`
	Sequence int               `json:"sequence"`
	ShardID  int               `json:"shard_id"`
	// ShardCount is how many shards there are. The bots need the same number, or they disagree about who has a guild.
	ShardCount int             `json:"shard_count"`
	Data       json.RawMessage `json:"data"`
}

// SendRequest asks the gateway process to send an opcode on the shard for GuildID.
type SendRequest struct {
	Opcode  gateway.Opcode  `json:"opcode"`
	GuildID snowflake.ID    `json:"guild_id"`
	Data    json.RawMessage `json:"data"`
}

// SendResponse is the reply to a SendRequest.
type SendResponse struct {
	Error string `json:"error,omitempty"`
}

// Info says which build of the gateway process runs and since when, the reply on SubjectInfo.
type Info struct {
	Version string    `json:"version"`
	Commit  string    `json:"commit"`
	Started time.Time `json:"started"`
	// ShardCount is how many shards there are, 0 while the gateway finds out.
	ShardCount int `json:"shard_count"`
}

// ShardStatus is one shard owned by the gateway process.
type ShardStatus struct {
	ID        int    `json:"id"`
	Status    string `json:"status"`
	LatencyMS int64  `json:"latency_ms"`
	SessionID string `json:"session_id"`
}
