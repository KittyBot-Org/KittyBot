package gatewaywire

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strconv"
	"time"

	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/snowflake/v2"
)

const (
	// SubjectAllEvents has the events of every shard, see EventsSubject.
	SubjectAllEvents = subjectEvents + "*"
	subjectEvents    = "kittybot.gateway.events."
	subjectSend      = "kittybot.gateway.send."
	// SubjectInfo is a request every gateway answers with its Info, see RequestInfo.
	SubjectInfo = "kittybot.gateway.info"
	// SubjectIdentify is where the gateways ask the one with the first shard when they may log a shard in.
	SubjectIdentify = "kittybot.gateway.identify"
)

// EventsSubject is the subject the gateway publishes a shard's events on. Each bot listens to the shards it handles.
func EventsSubject(shardID int) string {
	return subjectEvents + strconv.Itoa(shardID)
}

// SendSubject is the subject for a SendRequest. The gateway that has the shard answers it.
func SendSubject(shardID int) string {
	return subjectSend + strconv.Itoa(shardID)
}

// Event is one Discord dispatch, published to the bot that handles its shard.
type Event struct {
	Type     gateway.EventType `json:"type"`
	Sequence int               `json:"sequence"`
	ShardID  int               `json:"shard_id"`
	// ShardCount is how many shards there are. The bots need the same number, or they disagree about who has a guild.
	ShardCount int            `json:"shard_count"`
	Data       jsontext.Value `json:"data"`
}

// Decode decodes Data into the event data for Type. An event disgo doesn't know has the type gateway.EventTypeUnknown.
func (e Event) Decode() (gateway.EventType, gateway.EventData, error) {
	// disgo only picks the event data for a type while decoding a whole gateway message, so wrap the data in one.
	raw, err := json.Marshal(struct {
		Op gateway.Opcode    `json:"op"`
		T  gateway.EventType `json:"t"`
		D  jsontext.Value    `json:"d"`
	}{Op: gateway.OpcodeDispatch, T: e.Type, D: e.Data})
	if err != nil {
		return "", nil, err
	}
	var message gateway.Message
	if err = json.Unmarshal(raw, &message); err != nil {
		return "", nil, err
	}
	data, ok := message.D.(gateway.EventData)
	if !ok {
		return "", nil, fmt.Errorf("unexpected event data %T", message.D)
	}
	if _, ok = data.(gateway.EventUnknown); ok {
		return gateway.EventTypeUnknown, data, nil
	}
	return e.Type, data, nil
}

// SendRequest asks the gateway to send an opcode on the shard for GuildID.
type SendRequest struct {
	Opcode  gateway.Opcode `json:"opcode"`
	GuildID snowflake.ID   `json:"guild_id"`
	Data    jsontext.Value `json:"data"`
}

// SendResponse is the reply to a SendRequest.
type SendResponse struct {
	Error string `json:"error,omitempty"`
}

// IdentifyRequest asks to log a shard in, which Discord only allows every few seconds for the whole bot. With Done set it
// says that the shard is logged in, or failed to, and nobody answers.
type IdentifyRequest struct {
	ShardID int  `json:"shard_id"`
	Done    bool `json:"done,omitzero"`
}

// IdentifyResponse is the reply to an IdentifyRequest. The shard may log in when Wait is 0, otherwise the gateway asks
// again after that many milliseconds.
type IdentifyResponse struct {
	Wait int64 `json:"wait"`
}

// Info says which build of a gateway runs, since when, and how its shards are doing.
type Info struct {
	Version string    `json:"version"`
	Commit  string    `json:"commit"`
	Started time.Time `json:"started"`
	// Handles are the shards the gateway opens, empty for all of them.
	Handles []int `json:"handles,omitempty"`
	// ShardCount is how many shards there are, 0 while the gateway finds out.
	ShardCount int `json:"shard_count"`
	// Shards are the shards that are open or opening.
	Shards []ShardStatus `json:"shards"`
}

// ShardStatus is one shard owned by a gateway.
type ShardStatus struct {
	ID        int    `json:"id"`
	Status    string `json:"status"`
	LatencyMS int64  `json:"latency_ms"`
}
