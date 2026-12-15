package commands

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/json"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

var commandNamePattern = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

var tagsCommand = discord.SlashCommandCreate{
	Name:        "tags",
	Description: "Create and send saved messages",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionSubCommand{Name: "create", Description: "Creates a tag", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{Name: "name", Description: "The tag name", Required: true},
		}},
		discord.ApplicationCommandOptionSubCommand{Name: "delete", Description: "Deletes a tag", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{Name: "name", Description: "The tag name", Required: true, Autocomplete: true},
		}},
		discord.ApplicationCommandOptionSubCommand{Name: "edit", Description: "Edits a tag", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{Name: "name", Description: "The tag name", Required: true, Autocomplete: true},
		}},
		discord.ApplicationCommandOptionSubCommand{Name: "info", Description: "Shows information about a tag", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{Name: "name", Description: "The tag name", Required: true, Autocomplete: true},
		}},
		discord.ApplicationCommandOptionSubCommand{Name: "list", Description: "Lists tags in this server"},
		discord.ApplicationCommandOptionSubCommand{Name: "search", Description: "Searches tags", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{Name: "query", Description: "The search query", Required: true, MaxLength: json.Ptr(50), Autocomplete: true},
		}},
		discord.ApplicationCommandOptionSubCommand{Name: "publish", Description: "Publishes a tag as a server command", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{Name: "name", Description: "The tag name", Required: true, Autocomplete: true},
		}},
		discord.ApplicationCommandOptionSubCommand{Name: "unpublish", Description: "Removes a published tag command", Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{Name: "name", Description: "The tag name", Required: true, Autocomplete: true},
		}},
	},
}

// tagCommand sends a tag. It is its own command, so sending one, the thing members do most, is short to type.
var tagCommand = discord.SlashCommandCreate{
	Name:        "tag",
	Description: "Sends a tag",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionString{Name: "name", Description: "The tag name", Required: true, Autocomplete: true},
	},
}

func (c *commands) OnTagCreate(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	name := strings.ToLower(data.String("name"))
	if !commandNamePattern.MatchString(name) {
		return e.CreateMessage(ui.CreateError("Tag names must be 1-32 characters of a-z, 0-9, _ or -"))
	}
	if _, err := c.Database.GetTag(e.Ctx, dbsqlc.GetTagParams{GuildID: int64(*e.GuildID()), Name: name}); err == nil {
		return e.CreateMessage(ui.CreateError("A tag with that name already exists"))
	}
	// The content can span lines, which a command option can't, so ask for it in a modal.
	return e.Modal(tagContentModal("/tags/create/"+name, "Create tag "+name, ""))
}

func (c *commands) OnTagCreateModal(e *handler.ModalEvent) error {
	name := e.Vars["name"]
	if err := c.Database.CreateTag(e.Ctx, dbsqlc.CreateTagParams{
		Name:    name,
		GuildID: int64(*e.GuildID()),
		UserID:  int64(e.User().ID),
		Content: e.Data.Text("content"),
	}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to create that tag", err))
	}
	return e.CreateMessage(ui.Createf("Created tag `%s`", name))
}

// tagContentModal asks for a tag's content, filled with its current content when editing.
func tagContentModal(customID string, title string, content string) discord.ModalCreate {
	input := discord.NewParagraphTextInput("content").WithMaxLength(2000)
	if content != "" {
		input = input.WithValue(content)
	}
	return discord.NewModalCreate(customID, title, discord.NewLabel("Content", input))
}

func (c *commands) OnTagDelete(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if _, err := c.ownedTag(e.Ctx, *e.GuildID(), e.User().ID, e.Member(), data.String("name"), true); err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	tag, err := c.Database.DeleteTag(e.Ctx, dbsqlc.DeleteTagParams{GuildID: int64(*e.GuildID()), Name: data.String("name")})
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to delete that tag", err))
	}
	if tag.CommandID > 0 {
		_ = c.Discord.Rest.DeleteGuildCommand(c.Discord.ApplicationID, *e.GuildID(), snowflake.ID(tag.CommandID))
	}
	return e.CreateMessage(ui.Createf("Deleted tag `%s`", tag.Name))
}

func (c *commands) OnTagEdit(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	tag, err := c.ownedTag(e.Ctx, *e.GuildID(), e.User().ID, e.Member(), data.String("name"), true)
	if err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	return e.Modal(tagContentModal("/tags/edit/"+tag.Name, "Edit tag "+tag.Name, tag.Content))
}

func (c *commands) OnTagEditModal(e *handler.ModalEvent) error {
	// Check again, the tag may have changed hands while the modal was open.
	tag, err := c.ownedTag(e.Ctx, *e.GuildID(), e.User().ID, e.Member(), e.Vars["name"], true)
	if err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	if err = c.Database.UpdateTag(e.Ctx, dbsqlc.UpdateTagParams{
		GuildID: int64(*e.GuildID()),
		Name:    tag.Name,
		Content: e.Data.Text("content"),
	}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to edit that tag", err))
	}
	return c.tagModalReply(e, tag.Name, "Saved the content", ui.Createf("Updated tag `%s`", tag.Name))
}

func (c *commands) OnTagPublish(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if !hasPerm(e, discord.PermissionManageGuild) {
		return e.CreateMessage(ui.CreateError("You need the Manage Server permission to publish tags"))
	}
	tag, err := c.ownedTag(e.Ctx, *e.GuildID(), e.User().ID, e.Member(), data.String("name"), false)
	if err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	if !commandNamePattern.MatchString(tag.Name) {
		return e.CreateMessage(ui.CreateError("That tag name cannot be a slash command"))
	}
	if tag.CommandID > 0 {
		return e.CreateMessage(ui.CreateError("That tag is already published"))
	}
	// Ask for the command description in a modal, so it can be longer than a quick option and the name comes from autocomplete alone.
	return e.Modal(tagPublishModal(tag.Name))
}

// tagPublishModal asks for the description of the command a tag is published as.
func tagPublishModal(name string) discord.ModalCreate {
	return discord.NewModalCreate("/tags/publish/"+name, "Publish /"+name,
		discord.NewLabel("Command description", discord.NewShortTextInput("description").
			WithMaxLength(100).
			WithPlaceholder("Shows up under the command in Discord")),
	)
}

func (c *commands) OnTagPublishModal(e *handler.ModalEvent) error {
	if member := e.Member(); member == nil || !member.Permissions.Has(discord.PermissionManageGuild) {
		return e.CreateMessage(ui.CreateError("You need the Manage Server permission to publish tags"))
	}
	tag, err := c.Database.GetTag(e.Ctx, dbsqlc.GetTagParams{GuildID: int64(*e.GuildID()), Name: e.Vars["name"]})
	if err != nil {
		return e.CreateMessage(ui.CreateError("tag not found"))
	}
	if tag.CommandID > 0 {
		return e.CreateMessage(ui.CreateError("That tag is already published"))
	}
	description := strings.TrimSpace(e.Data.Text("description"))
	if description == "" {
		return e.CreateMessage(ui.CreateError("The command needs a description"))
	}
	command, err := c.Discord.Rest.CreateGuildCommand(c.Discord.ApplicationID, *e.GuildID(), discord.SlashCommandCreate{
		Name:        tag.Name,
		Description: description,
	})
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to publish that tag", err))
	}
	if err := c.Database.SetTagCommandID(e.Ctx, dbsqlc.SetTagCommandIDParams{ID: tag.ID, CommandID: int64(command.ID())}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to store the published command", err))
	}
	return c.tagModalReply(e, tag.Name, "Published as /"+tag.Name, ui.Createf("Published `/%s`", tag.Name))
}

func (c *commands) OnTagUnpublish(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if !hasPerm(e, discord.PermissionManageGuild) {
		return e.CreateMessage(ui.CreateError("You need the Manage Server permission to unpublish tags"))
	}
	tag, err := c.ownedTag(e.Ctx, *e.GuildID(), e.User().ID, e.Member(), data.String("name"), false)
	if err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	if tag.CommandID <= 0 {
		return e.CreateMessage(ui.CreateError("That tag is not published"))
	}
	if err := c.Discord.Rest.DeleteGuildCommand(c.Discord.ApplicationID, *e.GuildID(), snowflake.ID(tag.CommandID)); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to unpublish that tag", err))
	}
	if err := c.Database.SetTagCommandID(e.Ctx, dbsqlc.SetTagCommandIDParams{ID: tag.ID, CommandID: -1}); err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to update that tag", err))
	}
	return e.CreateMessage(ui.Createf("Unpublished `%s`", tag.Name))
}

func (c *commands) OnTagSend(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	tag, err := c.ownedTag(e.Ctx, *e.GuildID(), e.User().ID, e.Member(), data.String("name"), false)
	if err != nil {
		return e.CreateMessage(ui.CreateError(err.Error()))
	}
	return e.CreateMessage(discord.MessageCreate{Content: tag.Content})
}

func (c *commands) OnTagAutocomplete(e *handler.AutocompleteEvent) error {
	return c.tagNameChoices(e, e.Data.String("name"))
}

// tagNameChoices suggests the guild's tags closest to query.
func (c *commands) tagNameChoices(e *handler.AutocompleteEvent, query string) error {
	tags, err := c.Database.SearchTags(e.Ctx, dbsqlc.SearchTagsParams{
		GuildID: int64(*e.GuildID()),
		Query:   pgtype.Text{String: query, Valid: true},
	})
	if err != nil {
		return e.AutocompleteResult(nil)
	}
	var choices []discord.AutocompleteChoice
	for _, tag := range tags {
		choices = append(choices, discord.AutocompleteChoiceString{Name: tag.Name, Value: tag.Name})
	}
	return e.AutocompleteResult(choices)
}

// ownedTag loads a tag. With ownerOnly, only its creator or members with Manage Server get it.
func (c *commands) ownedTag(ctx context.Context, guildID snowflake.ID, userID snowflake.ID, member *discord.ResolvedMember, name string, ownerOnly bool) (dbsqlc.GuildTag, error) {
	tag, err := c.Database.GetTag(ctx, dbsqlc.GetTagParams{GuildID: int64(guildID), Name: name})
	if err != nil {
		return dbsqlc.GuildTag{}, errors.New("tag not found")
	}
	if ownerOnly && tag.UserID != int64(userID) && (member == nil || !member.Permissions.Has(discord.PermissionManageGuild)) {
		return dbsqlc.GuildTag{}, fmt.Errorf("you do not own that tag")
	}
	return tag, nil
}
