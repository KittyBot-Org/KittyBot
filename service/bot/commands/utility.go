package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/omit"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/service/bot/ui"
)

// webClient calls the hastebin and translate services. Its timeout keeps a hanging service from swallowing the reply.
var webClient = &http.Client{Timeout: 10 * time.Second}

var hastebinCommand = discord.SlashCommandCreate{
	Name:        "hastebin",
	Description: "Uploads text to hastebin",
}

var translateCommand = discord.SlashCommandCreate{
	Name:        "translate",
	Description: "Translates text",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionString{Name: "to", Description: "The target language, for example en", Required: true, Autocomplete: true},
		discord.ApplicationCommandOptionString{Name: "from", Description: "The source language, defaults to auto", Autocomplete: true},
	},
}

var stealEmoteCommand = discord.SlashCommandCreate{
	Name:                     "steal-emote",
	Description:              "Adds an emote to this server",
	Contexts:                 guildOnly,
	DefaultMemberPermissions: omit.NewPtr(discord.PermissionManageGuildExpressions),
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionString{Name: "name", Description: "The new emote name", Required: true},
		discord.ApplicationCommandOptionString{Name: "emote", Description: "An emote mention or name"},
		discord.ApplicationCommandOptionString{Name: "emote-id", Description: "An emote id"},
		discord.ApplicationCommandOptionString{Name: "url", Description: "A direct image URL"},
	},
}

// visibility carries a command's ephemeral option into the custom id of the modal it opens, since the modal's own
// interaction doesn't have the option.
func visibility(data discord.SlashCommandInteractionData) string {
	if ephemeral, _ := data.OptBool("ephemeral"); ephemeral {
		return "private"
	}
	return "public"
}

func (c *commands) OnHastebin(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	// The text can span lines, which a command option can't, so ask for it in a modal.
	return e.Modal(discord.NewModalCreate("/hastebin/"+visibility(data), "Upload to hastebin",
		discord.NewLabel("Text", discord.NewParagraphTextInput("text")),
	))
}

func (c *commands) OnHastebinModal(e *handler.ModalEvent) error {
	base := strings.TrimRight(c.Config.Links.HastebinURL, "/")
	if base == "" {
		base = "https://hastebin.com"
	}
	// The upload can take longer than the three seconds Discord waits for a reply.
	if err := e.DeferCreateMessage(e.Vars["visibility"] == "private"); err != nil {
		return err
	}
	response, err := webClient.Post(base+"/documents", "text/plain", strings.NewReader(e.Data.Text("text")))
	if err != nil {
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to upload the text", err))
		return err
	}
	defer response.Body.Close()
	var body struct {
		Key string `json:"key"`
	}
	if err = json.NewDecoder(response.Body).Decode(&body); err != nil || body.Key == "" {
		_, err = e.UpdateInteractionResponse(ui.UpdateError("Hastebin did not return a key"))
		return err
	}
	_, err = e.UpdateInteractionResponse(ui.Update(base + "/" + body.Key))
	return err
}

func (c *commands) OnTranslate(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	from, _ := data.OptString("from")
	if from == "" {
		from = "auto"
	}
	// The text can span lines, which a command option can't, so ask for it in a modal. The languages ride along in
	// the custom id, escaped so they stay one path segment each.
	customID := fmt.Sprintf("/translate/%s/%s/%s", visibility(data), url.PathEscape(from), url.PathEscape(data.String("to")))
	return e.Modal(discord.NewModalCreate(customID, "Translate to "+data.String("to"),
		discord.NewLabel("Text", discord.NewParagraphTextInput("text").WithMaxLength(2000)),
	))
}

func (c *commands) OnTranslateModal(e *handler.ModalEvent) error {
	from, _ := url.PathUnescape(e.Vars["from"])
	to, _ := url.PathUnescape(e.Vars["to"])
	endpoint := fmt.Sprintf("https://translate.google.com/translate_a/single?client=gtx&sl=%s&tl=%s&dt=t&q=%s&ie=UTF-8&oe=UTF-8", url.QueryEscape(from), url.QueryEscape(to), url.QueryEscape(e.Data.Text("text")))
	// The translation can take longer than the three seconds Discord waits for a reply.
	if err := e.DeferCreateMessage(e.Vars["visibility"] == "private"); err != nil {
		return err
	}
	response, err := webClient.Get(endpoint)
	if err != nil {
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to translate that text", err))
		return err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		_, err = e.UpdateInteractionResponse(ui.UpdateErr("Failed to read the translation", err))
		return err
	}
	text := googleTranslation(payload)
	if text == "" {
		_, err = e.UpdateInteractionResponse(ui.UpdateError("No translation was returned"))
		return err
	}
	_, err = e.UpdateInteractionResponse(ui.Update(text))
	return err
}

func googleTranslation(payload []byte) string {
	var root []any
	if err := json.Unmarshal(payload, &root); err != nil || len(root) == 0 {
		return ""
	}
	sentences, ok := root[0].([]any)
	if !ok {
		return ""
	}
	var text strings.Builder
	for _, sentence := range sentences {
		parts, ok := sentence.([]any)
		if !ok || len(parts) == 0 {
			continue
		}
		if part, ok := parts[0].(string); ok {
			text.WriteString(part)
		}
	}
	return text.String()
}

func (c *commands) OnStealEmote(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	if !hasPerm(e, discord.PermissionManageGuildExpressions) {
		return e.CreateMessage(ui.CreateError("You need the Manage Expressions permission"))
	}
	imageURL, _ := data.OptString("url")
	if imageURL == "" {
		if id, ok := data.OptString("emote-id"); ok && id != "" {
			parsed, err := snowflake.Parse(id)
			if err != nil {
				return e.CreateMessage(ui.CreateError("That emote id is not valid"))
			}
			imageURL = fmt.Sprintf("https://cdn.discordapp.com/emojis/%s.png", parsed)
		}
	}
	if imageURL == "" {
		if emote, ok := data.OptString("emote"); ok {
			imageURL = emojiURL(emote)
		}
	}
	if imageURL == "" {
		return e.CreateMessage(ui.CreateError("Provide an emote, an emote id, or a URL"))
	}
	response, err := webClient.Get(imageURL)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to download that emote", err))
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 256*1024))
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to read that emote", err))
	}
	icon, err := discord.ParseIconRaw(body)
	if err != nil {
		return e.CreateMessage(ui.CreateErr("That image is not a supported emote format", err))
	}
	emoji, err := c.Discord.Rest.CreateEmoji(*e.GuildID(), discord.EmojiCreate{Name: data.String("name"), Image: *icon})
	if err != nil {
		return e.CreateMessage(ui.CreateErr("Failed to create that emote", err))
	}
	return e.CreateMessage(ui.Createf("Added %s", emoji.Mention()))
}

func emojiURL(value string) string {
	value = strings.TrimSpace(value)
	start := strings.LastIndex(value, ":")
	end := strings.LastIndex(value, ">")
	if start == -1 || end == -1 || end <= start+1 {
		return ""
	}
	id, err := snowflake.Parse(value[start+1 : end])
	if err != nil {
		return ""
	}
	extension := "png"
	if strings.HasPrefix(value, "<a:") {
		extension = "gif"
	}
	return fmt.Sprintf("https://cdn.discordapp.com/emojis/%s.%s", id, extension)
}
