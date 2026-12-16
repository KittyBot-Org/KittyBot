// Package shards says which of Discord's shards a process handles. Discord splits a bot's guilds into shards by their
// id, so everything about a guild belongs to one shard.
package shards

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/sharding"
	"github.com/disgoorg/snowflake/v2"
)

// Of is the shard a guild is on when there are count shards.
func Of(guildID snowflake.ID, count int) int {
	return sharding.ShardIDByGuild(guildID, count)
}

// Set is the shards a process handles, written like "0-3, 7". The zero value is all of them, like "" and "all".
type Set struct {
	// ids are sorted and not repeated. nil is every shard.
	ids []int
}

// maxShard keeps a typo like "0-99999999" from filling the memory.
const maxShard = 1_000_000

// UnmarshalText reads a Set from a config.
func (s *Set) UnmarshalText(text []byte) error {
	s.ids = nil
	value := strings.TrimSpace(string(text))
	if value == "" || strings.EqualFold(value, "all") {
		return nil
	}
	var ids []int
	for part := range strings.SplitSeq(value, ",") {
		from, to, isRange := strings.Cut(part, "-")
		first, err := parseShard(from)
		if err != nil {
			return err
		}
		last := first
		if isRange {
			if last, err = parseShard(to); err != nil {
				return err
			}
		}
		if last < first {
			return fmt.Errorf("shards %q end before they start", strings.TrimSpace(part))
		}
		for id := first; id <= last; id++ {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	s.ids = slices.Compact(ids)
	return nil
}

func parseShard(text string) (int, error) {
	text = strings.TrimSpace(text)
	id, err := strconv.Atoi(text)
	if err != nil || id < 0 || id > maxShard {
		return 0, fmt.Errorf("%q isn't a shard, write them like \"0-3, 7\"", text)
	}
	return id, nil
}

// All is whether the set is every shard.
func (s Set) All() bool { return s.ids == nil }

// IDs are the shards in the set, nil for all of them.
func (s Set) IDs() []int { return slices.Clone(s.ids) }

// Has is whether the shard is in the set.
func (s Set) Has(id int) bool {
	if s.ids == nil {
		return true
	}
	_, ok := slices.BinarySearch(s.ids, id)
	return ok
}

// Validate checks the set against the number of shards. count is 0 when it isn't configured, which only works for all.
func (s Set) Validate(count int) error {
	if count < 0 {
		return fmt.Errorf("shard count can't be %d", count)
	}
	if s.All() {
		return nil
	}
	if count == 0 {
		return fmt.Errorf("shards %s need the shard count", s)
	}
	if last := s.ids[len(s.ids)-1]; last >= count {
		return fmt.Errorf("there is no shard %d, with a shard count of %d they are 0-%d", last, count, count-1)
	}
	return nil
}

// String writes the set the shortest way, so the same shards are always written the same.
func (s Set) String() string {
	if s.ids == nil {
		return "all"
	}
	var parts []string
	for i := 0; i < len(s.ids); {
		j := i
		for j+1 < len(s.ids) && s.ids[j+1] == s.ids[j]+1 {
			j++
		}
		if i == j {
			parts = append(parts, strconv.Itoa(s.ids[i]))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", s.ids[i], s.ids[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}
