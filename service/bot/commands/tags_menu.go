package commands

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// The tag list and the tag card. A list's custom ids carry the page and, for a search, the query; a card's carry the
// tag's name, which can't contain a slash.

func (c *commands) OnTagList(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	list, err := c.tagsList(e.Ctx, *e.GuildID(), "", 0, "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to list tags", err))
	}
	return e.CreateMessage(ui.CreateList(list))
}

// tagsList draws a page of the guild's tags, only those whose name contains query when it's set.
func (c *commands) tagsList(ctx context.Context, guildID snowflake.ID, query string, page int, notice string) (ui.List, error) {
	tags, err := c.Database.ListTags(ctx, int64(guildID))
	if err != nil {
		return ui.List{}, err
	}
	title := fmt.Sprintf("Tags · %d", len(tags))
	empty := "No tags yet. Make one with New tag in the menu."
	pageID := func(page int) string { return fmt.Sprintf("/tags/list/%d", page) }
	if query != "" {
		lower := strings.ToLower(query)
		matching := tags[:0]
		for _, tag := range tags {
			if strings.Contains(tag.Name, lower) {
				matching = append(matching, tag)
			}
		}
		tags = matching
		title = fmt.Sprintf("Tags matching %q · %d", query, len(tags))
		empty = "No tags match that."
		pageID = func(page int) string { return fmt.Sprintf("/tags/search/%d/%s", page, url.PathEscape(query)) }
	}

	page, pages, start, end := ui.Paginate(len(tags), page)
	list := ui.List{Title: title, Notice: notice, Empty: empty, Page: page, Pages: pages, PageID: pageID}
	var options []discord.StringSelectMenuOption
	for _, tag := range tags[start:end] {
		line := fmt.Sprintf("`%s` · %s", tag.Name, discord.UserMention(snowflake.ID(tag.UserID)))
		if tag.CommandID > 0 {
			line += " · `/" + tag.Name + "`"
		}
		list.Lines = append(list.Lines, line)
		options = append(options, ui.Option(tag.Name, tag.Name, strings.ReplaceAll(tag.Content, "\n", " ")))
	}
	list.Selects = []ui.ListSelect{{CustomID: "/tags/open", Placeholder: "Open a tag", Options: options}}
	if query != "" {
		list.Buttons = []discord.ActionRowSubComponent{discord.NewSecondaryButton("All tags", "/tags/list/0")}
	}
	list.More = []discord.MenuActionItemComponent{
		discord.NewDefaultMenuActionItem("New tag", tagNewID).
			WithDescription("Makes a tag and opens it").
			WithEmoji(ui.Emoji(ui.IconAdd)),
		discord.NewDefaultMenuActionItem("Search", tagFindID).
			WithDescription("Shows only the tags whose name contains a word"),
	}
	return list, nil
}

// The tag list's actions that open a modal. The modal's custom id is the action's, so its submit lands next to it.
const (
	tagNewID  = "/tags/new"
	tagFindID = "/tags/find"
)

// OnTagNew asks for a new tag's name and content.
func (c *commands) OnTagNew(e *handler.ComponentEvent) error {
	return e.Modal(discord.NewModalCreate(tagNewID, "New tag",
		discord.NewLabel("Name", discord.NewShortTextInput("name").WithMaxLength(32)).
			WithDescription("1 to 32 of a-z, 0-9, _ and -, so it can become a command"),
		discord.NewLabel("Content", discord.NewParagraphTextInput("content").WithMaxLength(2000)),
	))
}

// OnTagNewModal makes the tag and opens its card.
func (c *commands) OnTagNewModal(e *handler.ModalEvent) error {
	name := strings.ToLower(strings.TrimSpace(e.Data.Text("name")))
	if !commandNamePattern.MatchString(name) {
		return e.CreateMessage(ui.CreateError("Tag names must be 1-32 characters of a-z, 0-9, _ or -"))
	}
	if _, err := c.Database.GetTag(e.Ctx, dbsqlc.GetTagParams{GuildID: int64(*e.GuildID()), Name: name}); err == nil {
		return e.CreateMessage(ui.CreateError("A tag with that name already exists"))
	}
	if err := c.Database.CreateTag(e.Ctx, dbsqlc.CreateTagParams{
		Name:    name,
		GuildID: int64(*e.GuildID()),
		UserID:  int64(e.User().ID),
		Content: e.Data.Text("content"),
	}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to create that tag", err))
	}
	return c.tagModalReply(e, name, "Created the tag", ui.Createf("Created tag `%s`", name))
}

// OnTagFind asks what to search the tags for.
func (c *commands) OnTagFind(e *handler.ComponentEvent) error {
	return e.Modal(discord.NewModalCreate(tagFindID, "Search tags",
		discord.NewLabel("Name contains", discord.NewShortTextInput("query").WithMaxLength(50)),
	))
}

func (c *commands) OnTagFindModal(e *handler.ModalEvent) error {
	list, err := c.tagsList(e.Ctx, *e.GuildID(), strings.TrimSpace(e.Data.Text("query")), 0, "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to search tags", err))
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

func (c *commands) OnTagListPage(e *handler.ComponentEvent) error {
	list, err := c.tagsList(e.Ctx, *e.GuildID(), "", pageVar(e.Vars), "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to list tags", err))
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

func (c *commands) OnTagSearchPage(e *handler.ComponentEvent) error {
	query, _ := url.PathUnescape(e.Vars["query"])
	list, err := c.tagsList(e.Ctx, *e.GuildID(), query, pageVar(e.Vars), "")
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to search tags", err))
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

func (c *commands) OnTagOpen(e *handler.ComponentEvent) error {
	return c.updateTagCard(e, selected(e), "")
}

// updateTagCard redraws the card the click came from, or the list when the tag is gone.
func (c *commands) updateTagCard(e *handler.ComponentEvent, name string, notice string) error {
	tag, err := c.Database.GetTag(e.Ctx, dbsqlc.GetTagParams{GuildID: int64(*e.GuildID()), Name: name})
	if err != nil {
		list, err := c.tagsList(e.Ctx, *e.GuildID(), "", 0, "That tag doesn't exist any more")
		if err != nil {
			return e.CreateMessage(ui.CreateErr("Failed to list tags", err))
		}
		return e.UpdateMessage(ui.UpdateList(list))
	}
	update := ui.UpdateComponents(tagCard(tag, e.User().ID, e.Member(), notice, false)...)
	update.AllowedMentions = &discord.AllowedMentions{}
	return e.UpdateMessage(update)
}

// tagCard shows a tag with what the user may do with it: its owner and server managers edit and delete it, only
// server managers publish it as a command. confirmDelete swaps the buttons for a delete confirmation.
func tagCard(tag dbsqlc.GuildTag, userID snowflake.ID, member *discord.ResolvedMember, notice string, confirmDelete bool) []discord.LayoutComponent {
	manager := member != nil && member.Permissions.Has(discord.PermissionManageGuild)
	owner := tag.UserID == int64(userID) || manager

	heading := "## " + tag.Name
	if notice != "" {
		heading += "\n-# " + notice
	}
	meta := fmt.Sprintf("-# By %s · created <t:%d:R>", discord.UserMention(snowflake.ID(tag.UserID)), tag.CreatedAt.Time.Unix())
	if tag.CommandID > 0 {
		meta += " · published as `/" + tag.Name + "`"
	}
	id := "/tags/card/" + tag.Name

	var buttons []discord.ActionRowSubComponent
	if confirmDelete {
		heading += "\n-# Delete this tag? This can't be undone."
		buttons = []discord.ActionRowSubComponent{
			discord.NewDangerButton("Yes, delete it", id+"/delete-yes"),
			discord.NewSecondaryButton("Cancel", id+"/show"),
		}
	} else {
		buttons = append(buttons,
			discord.NewPrimaryButton("Send", id+"/send"),
			discord.NewSecondaryButton("All tags", "/tags/list/0"),
		)
		// Managing the tag is in an overflow menu, so Send stays the obvious click.
		var more []discord.MenuActionItemComponent
		if owner {
			more = append(more, discord.NewDefaultMenuActionItem("Edit", id+"/edit").
				WithDescription("Changes what the tag says"))
		}
		if manager && commandNamePattern.MatchString(tag.Name) {
			if tag.CommandID > 0 {
				more = append(more, discord.NewDefaultMenuActionItem("Unpublish", id+"/unpublish").
					WithDescription("Removes the /"+tag.Name+" command"))
			} else {
				more = append(more, discord.NewDefaultMenuActionItem("Publish", id+"/publish").
					WithDescription(ui.Trim("Adds it as the /"+tag.Name+" command", 100)))
			}
		}
		if owner {
			more = append(more, discord.NewDangerMenuActionItem("Delete", id+"/delete-ask").
				WithDescription("Asks first, a deleted tag can't be brought back"))
		}
		if len(more) > 0 {
			buttons = append(buttons, ui.More(more...))
		}
	}

	return []discord.LayoutComponent{ui.Container(ui.PrimaryColor,
		discord.NewTextDisplay(heading),
		discord.NewSmallSeparator(),
		discord.NewTextDisplay(ui.Trim(tag.Content, 3000)),
		discord.NewTextDisplay(meta),
		discord.NewSmallSeparator(),
		discord.NewActionRow(buttons...),
	)}
}

func (c *commands) OnTagCardShow(e *handler.ComponentEvent) error {
	return c.updateTagCard(e, e.Vars["name"], "")
}

// OnTagCardSend posts the tag in the channel for everyone, like /tag.
func (c *commands) OnTagCardSend(e *handler.ComponentEvent) error {
	tag, err := c.Database.GetTag(e.Ctx, dbsqlc.GetTagParams{GuildID: int64(*e.GuildID()), Name: e.Vars["name"]})
	if err != nil {
		return e.CreateMessage(ui.CreateError("tag not found"))
	}
	return e.CreateMessage(discord.MessageCreate{Content: tag.Content})
}

func (c *commands) OnTagCardEdit(e *handler.ComponentEvent) error {
	tag, err := c.ownedTag(e.Ctx, *e.GuildID(), e.User().ID, e.Member(), e.Vars["name"], true)
	if err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	return e.Modal(tagContentModal("/tags/edit/"+tag.Name, "Edit tag "+tag.Name, tag.Content))
}

func (c *commands) OnTagCardPublish(e *handler.ComponentEvent) error {
	if member := e.Member(); member == nil || !member.Permissions.Has(discord.PermissionManageGuild) {
		return e.CreateMessage(ui.CreateError("You need the Manage Server permission to publish tags"))
	}
	return e.Modal(tagPublishModal(e.Vars["name"]))
}

func (c *commands) OnTagCardUnpublish(e *handler.ComponentEvent) error {
	if member := e.Member(); member == nil || !member.Permissions.Has(discord.PermissionManageGuild) {
		return e.CreateMessage(ui.CreateError("You need the Manage Server permission to unpublish tags"))
	}
	tag, err := c.Database.GetTag(e.Ctx, dbsqlc.GetTagParams{GuildID: int64(*e.GuildID()), Name: e.Vars["name"]})
	if err != nil {
		return c.updateTagCard(e, e.Vars["name"], "")
	}
	if tag.CommandID > 0 {
		if err = c.Discord.Rest.DeleteGuildCommand(c.Discord.ApplicationID, *e.GuildID(), snowflake.ID(tag.CommandID)); err != nil {
			return e.CreateMessage(ui.CreateErr("Failed to unpublish that tag", err))
		}
		if err = c.Database.SetTagCommandID(e.Ctx, dbsqlc.SetTagCommandIDParams{ID: tag.ID, CommandID: -1}); err != nil {
			return e.CreateMessage(ui.CreateErr("Failed to update that tag", err))
		}
	}
	return c.updateTagCard(e, tag.Name, "Unpublished")
}

// OnTagCardDeleteAsk asks before deleting, since a tag can't be brought back.
func (c *commands) OnTagCardDeleteAsk(e *handler.ComponentEvent) error {
	tag, err := c.ownedTag(e.Ctx, *e.GuildID(), e.User().ID, e.Member(), e.Vars["name"], true)
	if err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	update := ui.UpdateComponents(tagCard(tag, e.User().ID, e.Member(), "", true)...)
	update.AllowedMentions = &discord.AllowedMentions{}
	return e.UpdateMessage(update)
}

func (c *commands) OnTagCardDeleteYes(e *handler.ComponentEvent) error {
	if _, err := c.ownedTag(e.Ctx, *e.GuildID(), e.User().ID, e.Member(), e.Vars["name"], true); err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	tag, err := c.Database.DeleteTag(e.Ctx, dbsqlc.DeleteTagParams{GuildID: int64(*e.GuildID()), Name: e.Vars["name"]})
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to delete that tag", err))
	}
	if tag.CommandID > 0 {
		_ = c.Discord.Rest.DeleteGuildCommand(c.Discord.ApplicationID, *e.GuildID(), snowflake.ID(tag.CommandID))
	}
	list, err := c.tagsList(e.Ctx, *e.GuildID(), "", 0, "Deleted tag "+tag.Name)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to list tags", err))
	}
	return e.UpdateMessage(ui.UpdateList(list))
}

// tagModalReply answers the edit and publish modals. Opened from a tag card, they redraw the card; opened from a
// command, they reply with reply.
func (c *commands) tagModalReply(e *handler.ModalEvent, name string, notice string, reply discord.MessageCreate) error {
	if e.Message == nil {
		return e.CreateMessage(reply)
	}
	tag, err := c.Database.GetTag(e.Ctx, dbsqlc.GetTagParams{GuildID: int64(*e.GuildID()), Name: name})
	if err != nil {
		return e.CreateMessage(reply)
	}
	update := ui.UpdateComponents(tagCard(tag, e.User().ID, e.Member(), notice, false)...)
	update.AllowedMentions = &discord.AllowedMentions{}
	return e.UpdateMessage(update)
}
