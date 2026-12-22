package db

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/internal/filters"
)

const (
	// MaxFilterPresets is how many presets someone can save, which is how many fit in a Discord menu.
	MaxFilterPresets = 25
	// MaxFilterPresetName is the longest name of one.
	MaxFilterPresetName = 50
)

// What can be wrong with a preset to save. The messages are for the user.
var (
	ErrFilterPresetName    = errors.New("preset names are 1 to 50 characters")
	ErrFilterPresetEmpty   = errors.New("there are no filters on to save")
	ErrTooManyFilterPreset = errors.New("you can save up to 25 presets, delete one first")
)

// FilterPreset is a set of filters someone saved.
type FilterPreset struct {
	ID      int64            `json:"id"`
	Name    string           `json:"name"`
	Filters lavalink.Filters `json:"filters"`
}

func newFilterPreset(row dbsqlc.FilterPreset) (FilterPreset, error) {
	preset := FilterPreset{ID: row.ID, Name: row.Name}
	err := json.Unmarshal(row.Filters, &preset.Filters)
	return preset, err
}

// FilterPresets are the presets a user saved, by name.
func (d *DB) FilterPresets(ctx context.Context, userID snowflake.ID) ([]FilterPreset, error) {
	rows, err := d.ListFilterPresets(ctx, int64(userID))
	if err != nil {
		return nil, err
	}
	presets := make([]FilterPreset, len(rows))
	for i, row := range rows {
		if presets[i], err = newFilterPreset(row); err != nil {
			return nil, err
		}
	}
	return presets, nil
}

// FilterPreset is the saved preset with the id.
func (d *DB) FilterPreset(ctx context.Context, id int64) (FilterPreset, error) {
	row, err := d.GetFilterPreset(ctx, id)
	if err != nil {
		return FilterPreset{}, err
	}
	return newFilterPreset(row)
}

// AddFilterPreset saves filters under a name, replacing the user's preset with that name.
func (d *DB) AddFilterPreset(ctx context.Context, userID snowflake.ID, name string, wanted lavalink.Filters) (FilterPreset, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxFilterPresetName {
		return FilterPreset{}, ErrFilterPresetName
	}
	wanted = filters.Clean(wanted)
	if filters.Describe(wanted) == "" {
		return FilterPreset{}, ErrFilterPresetEmpty
	}
	presets, err := d.FilterPresets(ctx, userID)
	if err != nil {
		return FilterPreset{}, err
	}
	if len(presets) >= MaxFilterPresets && !slices.ContainsFunc(presets, func(preset FilterPreset) bool { return preset.Name == name }) {
		return FilterPreset{}, ErrTooManyFilterPreset
	}
	data, err := json.Marshal(wanted)
	if err != nil {
		return FilterPreset{}, err
	}
	row, err := d.SaveFilterPreset(ctx, dbsqlc.SaveFilterPresetParams{UserID: int64(userID), Name: name, Filters: data})
	if err != nil {
		return FilterPreset{}, err
	}
	return newFilterPreset(row)
}
