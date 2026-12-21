package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/db"
	"github.com/kittybot-org/kittybot/internal/filters"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// The filter editor is one message: menus of presets, and buttons that change one thing. Like the lists it keeps no
// state, each click starts from the filters the player has. The saved presets are those of whoever clicked last.

const (
	filterEditID   = "/filter/edit/"
	filterPresetID = "/filter/preset"
	filterSavedID  = "/filter/saved"
	filterSaveID   = "/filter/save"
)

// OnFilterEditor shows the filter editor.
func (c *commands) OnFilterEditor(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return e.CreateMessage(ui.CreateComponents(filterEditor(c.Lavalink.Player(*e.GuildID()).Filters, c.savedFilters(e.Ctx, e.User().ID), c.WebPlayerURL(*e.GuildID()))...))
}

// OnFilterEdit changes the filters as the clicked button or picked preset says.
func (c *commands) OnFilterEdit(e *handler.ComponentEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	edited, err := c.editFilters(e.Ctx, player.Filters, e.Data)
	if err != nil {
		var wireErr *botwire.Error
		if errors.As(err, &wireErr) {
			return e.CreateMessage(ui.CreateError(wireErr.Message))
		}
		return e.CreateMessage(ui.CreateErr("Failed to load the preset", err))
	}
	if err = c.SetFilters(e.Ctx, player, edited); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to set the filters", err))
	}
	return e.UpdateMessage(ui.UpdateComponents(filterEditor(edited, c.savedFilters(e.Ctx, e.User().ID), c.WebPlayerURL(*e.GuildID()))...))
}

// editFilters returns the filters after a click in the editor.
func (c *commands) editFilters(ctx context.Context, current lavalink.Filters, data discord.ComponentInteractionData) (lavalink.Filters, error) {
	gone := &botwire.Error{Code: botwire.ErrorNotFound, Message: "That filter doesn't exist any more, open the editor again"}
	edit := filterEdit(data)
	if data.CustomID() == filterSavedID {
		id, err := strconv.ParseInt(edit, 10, 64)
		if err != nil {
			return lavalink.Filters{}, gone
		}
		preset, err := c.Database.FilterPreset(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return lavalink.Filters{}, gone
		}
		return filters.Clean(preset.Filters), err
	}
	edited, ok := filters.Edit(current, edit)
	if !ok {
		return lavalink.Filters{}, gone
	}
	return edited, nil
}

// savedFilters are the presets a user saved. The editor works without them, so failing to load them is only logged.
func (c *commands) savedFilters(ctx context.Context, userID snowflake.ID) []db.FilterPreset {
	presets, err := c.Database.FilterPresets(ctx, userID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to get filter presets", tint.Err(err))
	}
	return presets
}

// OnFilterSave asks for a name to save the player's filters under.
func (c *commands) OnFilterSave(e *handler.ComponentEvent) error {
	return e.Modal(discord.NewModalCreate(filterSaveID, "Save as preset",
		discord.NewLabel("Name", discord.NewShortTextInput("name").WithMaxLength(db.MaxFilterPresetName)).
			WithDescription("A name you used already is replaced"),
	))
}

// OnFilterSaveModal saves the player's filters, and shows the editor with the new preset.
func (c *commands) OnFilterSaveModal(e *handler.ModalEvent) error {
	var current lavalink.Filters
	if player := c.Lavalink.ExistingPlayer(*e.GuildID()); player != nil {
		current = player.Filters
	}
	if _, err := c.Database.AddFilterPreset(e.Ctx, e.User().ID, e.Data.Text("name"), current); err != nil {
		for _, known := range []error{db.ErrFilterPresetName, db.ErrFilterPresetEmpty, db.ErrTooManyFilterPreset} {
			if errors.Is(err, known) {
				message := known.Error()
				return e.CreateMessage(ui.CreateError(strings.ToUpper(message[:1]) + message[1:]))
			}
		}
		return e.CreateMessage(ui.CreateErr("Failed to save the preset", err))
	}
	return e.UpdateMessage(ui.UpdateComponents(filterEditor(current, c.savedFilters(e.Ctx, e.User().ID), c.WebPlayerURL(*e.GuildID()))...))
}

// filterEdit is what a click in the editor does, see filters.Edit.
func filterEdit(data discord.ComponentInteractionData) string {
	if menu, ok := data.(discord.StringSelectMenuInteractionData); ok && len(menu.Values) > 0 {
		return menu.Values[0]
	}
	return strings.TrimPrefix(data.CustomID(), filterEditID)
}

// filterEditor draws the editor. webPlayer is the link to the web player, which has more filters, or empty.
func filterEditor(current lavalink.Filters, saved []db.FilterPreset, webPlayer string) []discord.LayoutComponent {
	current = filters.Clean(current)
	active := filters.Name(current)
	if active == "" {
		active = "none"
	}
	preset := filters.PresetOf(current)
	options := make([]discord.StringSelectMenuOption, len(filters.Presets))
	for i, p := range filters.Presets {
		options[i] = discord.NewStringSelectMenuOption(p.Name, filters.PresetEdit(p)).
			WithEmoji(discord.ComponentEmoji{Name: p.Emoji}).
			WithDefault(preset != nil && preset.ID == p.ID)
	}

	speed, pitch := 1.0, 1.0
	if current.Timescale != nil {
		speed, pitch = current.Timescale.Speed, current.Timescale.Pitch
	}
	bass := "custom"
	level, ok := filters.BassLevel(current.Equalizer)
	if ok {
		bass = fmt.Sprintf("%d / %d", level, filters.MaxBass)
	}

	// step is a row to turn something down or up. The button in the middle only shows its value.
	step := func(name string, value string, down string, up string, lowest bool, highest bool) discord.ActionRowComponent {
		return discord.NewActionRow(
			discord.NewSecondaryButton("−", filterEditID+down).WithDisabled(lowest),
			discord.NewSecondaryButton(name+" "+value, "/noop/"+down).WithDisabled(true),
			discord.NewSecondaryButton("+", filterEditID+up).WithDisabled(highest),
		)
	}
	toggle := func(name string, edit string, on bool) discord.ButtonComponent {
		if on {
			return discord.NewSuccessButton(name, filterEditID+edit)
		}
		return discord.NewSecondaryButton(name, filterEditID+edit)
	}
	// The less used actions share an overflow menu next to the heading, which saves the menu a row.
	unchanged := filters.Describe(current) == ""
	more := []discord.MenuActionItemComponent{
		discord.NewDefaultMenuActionItem("Save as preset", filterSaveID).
			WithDescription("Keeps these filters as one of your presets").
			WithDisabled(unchanged),
		discord.NewDangerMenuActionItem("Reset", filterEditID+filters.EditReset).
			WithDescription("Turns every filter off").
			WithDisabled(unchanged),
	}
	if webPlayer != "" {
		more = append(more, ui.WebPlayerItem(webPlayer))
	}
	components := []discord.ContainerSubComponent{
		discord.NewSection(discord.NewTextDisplay("## Filters\nActive: **" + active + "**\n-# Changes take a few seconds until you hear them")).
			WithAccessory(ui.More(more...)),
		discord.NewActionRow(discord.NewStringSelectMenu(filterPresetID, "Pick a preset", options...)),
	}
	if len(saved) > 0 {
		savedOptions := make([]discord.StringSelectMenuOption, len(saved))
		marked := false
		for i, p := range saved {
			// A menu takes one default, and two presets can be the same.
			same := !marked && filters.Same(p.Filters, current)
			marked = marked || same
			savedOptions[i] = discord.NewStringSelectMenuOption(p.Name, strconv.FormatInt(p.ID, 10)).WithDefault(same)
		}
		components = append(components, discord.NewActionRow(discord.NewStringSelectMenu(filterSavedID, "Pick one of your presets", savedOptions...)))
	}
	components = append(components,
		discord.NewSmallSeparator(),
		step("Speed", fmt.Sprintf("%g×", speed), filters.EditSpeedDown, filters.EditSpeedUp, speed <= filters.MinScale, speed >= filters.MaxScale),
		step("Pitch", fmt.Sprintf("%g×", pitch), filters.EditPitchDown, filters.EditPitchUp, pitch <= filters.MinScale, pitch >= filters.MaxScale),
		step("Bass", bass, filters.EditBassDown, filters.EditBassUp, ok && level == 0, ok && level == filters.MaxBass),
		discord.NewSmallSeparator(),
		discord.NewActionRow(
			toggle("Karaoke", filters.EditKaraoke, current.Karaoke != nil),
			toggle("Tremolo", filters.EditTremolo, current.Tremolo != nil),
			toggle("Vibrato", filters.EditVibrato, current.Vibrato != nil),
			toggle("Rotation", filters.EditRotation, current.Rotation != nil),
			toggle("Muffled", filters.EditLowPass, current.LowPass != nil),
		),
	)
	return []discord.LayoutComponent{ui.Container(ui.PrimaryColor, components...)}
}
