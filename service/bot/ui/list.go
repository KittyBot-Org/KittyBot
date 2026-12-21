package ui

import (
	"fmt"
	"strings"

	"github.com/disgoorg/disgo/discord"
)

// PageSize is how many entries a list page shows.
const PageSize = 10

// Paginate clamps page to the pages of total entries and returns it with the range of entries it shows. A page
// that no longer exists, because the list got shorter since the buttons were drawn, becomes the last one.
func Paginate(total int, page int) (current int, pages int, start int, end int) {
	pages = max(1, (total+PageSize-1)/PageSize)
	current = min(max(page, 0), pages-1)
	start = current * PageSize
	end = min(start+PageSize, total)
	return current, pages, start, end
}

// ListSelect is a select menu over the entries of a list page.
type ListSelect struct {
	CustomID    string
	Placeholder string
	Options     []discord.StringSelectMenuOption
}

// List is one page of a list message. Everything a click needs is in the custom ids, so the bot keeps no state
// between pages: each click loads the list again and draws the page it asks for.
type List struct {
	// Title is the heading, Notice an optional line under it, like the outcome of the last click.
	Title  string
	Notice string
	// Lines are the entries of this page, Empty is shown when there are none.
	Lines []string
	Empty string
	// Page and Pages place this page, PageID is the custom id that draws a page.
	Page   int
	Pages  int
	PageID func(page int) string
	// Selects and Buttons are shown under the entries, Accessory next to the title. More are the less used actions,
	// in an overflow menu at the end of the buttons.
	Selects   []ListSelect
	Buttons   []discord.ActionRowSubComponent
	More      []discord.MenuActionItemComponent
	Accessory discord.SectionAccessoryComponent
}

func (l List) components() []discord.LayoutComponent {
	heading := "## " + l.Title
	if l.Notice != "" {
		heading += "\n-# " + l.Notice
	}
	var head discord.ContainerSubComponent = discord.NewTextDisplay(heading)
	if l.Accessory != nil {
		head = discord.NewSection(discord.NewTextDisplay(heading)).WithAccessory(l.Accessory)
	}

	body := l.Empty
	if len(l.Lines) > 0 {
		body = strings.Join(l.Lines, "\n")
	}
	components := []discord.ContainerSubComponent{head, discord.NewSmallSeparator(), discord.NewTextDisplay(body)}

	for _, sel := range l.Selects {
		if len(sel.Options) == 0 {
			continue
		}
		components = append(components, discord.NewActionRow(
			discord.NewStringSelectMenu(sel.CustomID, sel.Placeholder, sel.Options...),
		))
	}

	buttons := l.Buttons
	if len(l.More) > 0 {
		buttons = append(buttons[:len(buttons):len(buttons)], More(l.More...))
	}
	if l.Pages > 1 || len(buttons) > 0 {
		components = append(components, discord.NewSmallSeparator())
	}
	if l.Pages > 1 {
		components = append(components, discord.NewActionRow(l.pager()...))
	}
	if len(buttons) > 0 {
		components = append(components, discord.NewActionRow(buttons...))
	}
	return []discord.LayoutComponent{Container(PrimaryColor, components...)}
}

// pager is ◀ page / pages ▶. The middle button draws the current page again, so it doubles as a refresh.
func (l List) pager() []discord.ActionRowSubComponent {
	previous := discord.NewSecondaryButton("◀", "/noop/previous").WithDisabled(true)
	if l.Page > 0 {
		previous = discord.NewSecondaryButton("◀", l.PageID(l.Page-1))
	}
	next := discord.NewSecondaryButton("▶", "/noop/next").WithDisabled(true)
	if l.Page < l.Pages-1 {
		next = discord.NewSecondaryButton("▶", l.PageID(l.Page+1))
	}
	return []discord.ActionRowSubComponent{
		previous,
		discord.NewSecondaryButton(fmt.Sprintf("%d / %d", l.Page+1, l.Pages), l.PageID(l.Page)),
		next,
	}
}

// CreateList builds a list message. Mentions in it don't ping anyone.
func CreateList(l List) discord.MessageCreate {
	create := CreateComponents(l.components()...)
	create.AllowedMentions = &discord.AllowedMentions{}
	return create
}

// UpdateList replaces a message with a list message. Mentions in it don't ping anyone.
func UpdateList(l List) discord.MessageUpdate {
	update := UpdateComponents(l.components()...)
	update.AllowedMentions = &discord.AllowedMentions{}
	return update
}

// Option builds a select menu option, trimmed to Discord's limits. Discord refuses blank labels, so a blank label
// becomes the value.
func Option(label string, value string, description string) discord.StringSelectMenuOption {
	label, description = strings.TrimSpace(label), strings.TrimSpace(description)
	if label == "" {
		label = value
	}
	option := discord.NewStringSelectMenuOption(Trim(label, 100), value)
	if description != "" {
		option = option.WithDescription(Trim(description, 100))
	}
	return option
}
