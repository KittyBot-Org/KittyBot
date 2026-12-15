package commands

import (
	"fmt"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"

	"github.com/kittybot-org/kittybot/internal/filters"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// The filter editor is one message: a menu of presets, and buttons that change one thing. Like the lists it keeps no
// state, each click starts from the filters the player has.

const (
	filterEditID   = "/filter/edit/"
	filterPresetID = "/filter/preset"
)

// OnFilterEditor shows the filter editor.
func (c *commands) OnFilterEditor(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return e.CreateMessage(ui.CreateComponents(filterEditor(c.Lavalink.Player(*e.GuildID()).Filters)...))
}

// OnFilterEdit changes the filters as the clicked button or picked preset says.
func (c *commands) OnFilterEdit(e *handler.ComponentEvent) error {
	player := c.Lavalink.Player(*e.GuildID())
	edited, ok := filters.Edit(player.Filters, filterEdit(e.Data))
	if !ok {
		return e.CreateMessage(ui.CreateError("That filter doesn't exist any more, open the editor again"))
	}
	if err := player.Update(e.Ctx, disgolink.WithFilters(edited)); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to set the filters", err))
	}
	return e.UpdateMessage(ui.UpdateComponents(filterEditor(edited)...))
}

// filterEdit is what a click in the editor does, see filters.Edit.
func filterEdit(data discord.ComponentInteractionData) string {
	if menu, ok := data.(discord.StringSelectMenuInteractionData); ok && len(menu.Values) > 0 {
		return menu.Values[0]
	}
	return strings.TrimPrefix(data.CustomID(), filterEditID)
}

func filterEditor(current lavalink.Filters) []discord.LayoutComponent {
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
	return []discord.LayoutComponent{ui.Container(ui.PrimaryColor,
		discord.NewSection(discord.NewTextDisplay("## Filters\nActive: **"+active+"**\n-# Changes take a few seconds until you hear them")).
			WithAccessory(discord.NewDangerButton("Reset", filterEditID+filters.EditReset).WithDisabled(filters.Describe(current) == "")),
		discord.NewActionRow(discord.NewStringSelectMenu(filterPresetID, "Pick a preset", options...)),
		discord.NewSmallSeparator(),
		step("Speed", fmt.Sprintf("%g×", speed), filters.EditSpeedDown, filters.EditSpeedUp, speed <= 0.5, speed >= 2),
		step("Pitch", fmt.Sprintf("%g×", pitch), filters.EditPitchDown, filters.EditPitchUp, pitch <= 0.5, pitch >= 2),
		step("Bass", bass, filters.EditBassDown, filters.EditBassUp, ok && level == 0, ok && level == filters.MaxBass),
		discord.NewSmallSeparator(),
		discord.NewActionRow(
			toggle("Karaoke", filters.EditKaraoke, current.Karaoke != nil),
			toggle("Tremolo", filters.EditTremolo, current.Tremolo != nil),
			toggle("Vibrato", filters.EditVibrato, current.Vibrato != nil),
			toggle("Rotation", filters.EditRotation, current.Rotation != nil),
			toggle("Muffled", filters.EditLowPass, current.LowPass != nil),
		),
	)}
}
