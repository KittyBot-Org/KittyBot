package commands

import (
	"errors"
	"log/slog"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/handler/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybotgo/service/bot"
	"github.com/kittybot-org/kittybotgo/service/bot/ui"
)

var Commands = []discord.ApplicationCommandCreate{
	pingCommand,
	playerCommand,
	queueCommand,
	historyCommand,
	playlistsCommand,
	likedSongsCommand,
	settingsCommand,
	adminCommand,
	tagsCommand,
	notificationCommand,
	nekoCommand,
	utilityCommand,
	infoCommand,
}

type commands struct {
	*bot.Bot
}

func New(b *bot.Bot) handler.Router {
	cmds := &commands{b}

	router := handler.New()
	router.Error(onInteractionError)
	router.NotFound(cmds.onInteractionNotFound)
	router.Use(middleware.Go)
	router.Use(autoDefer)
	router.SlashCommand("/ping", cmds.OnPing)
	router.Route("/music", func(r handler.Router) {
		r.SlashCommand("/play", cmds.OnPlayerPlay)
		r.Autocomplete("/play", cmds.OnPlayerPlayAutocomplete)
		r.Group(func(r handler.Router) {
			r.Use(cmds.OnHasPlayer)
			r.Use(cmds.OnDJ)
			r.SlashCommand("/status", cmds.OnPlayerStatus)
			r.SlashCommand("/pause", cmds.OnPlayerPause)
			r.SlashCommand("/resume", cmds.OnPlayerResume)
			r.SlashCommand("/stop", cmds.OnPlayerStop)
			r.SlashCommand("/next", cmds.OnPlayerNext)
			r.SlashCommand("/previous", cmds.OnPlayerPrevious)
			r.SlashCommand("/volume", cmds.OnPlayerVolume)
			r.SlashCommand("/bass-boost", cmds.OnPlayerBassBoost)
			r.SlashCommand("/seek", cmds.OnPlayerSeek)
			r.SlashCommand("/forward", cmds.OnPlayerForward)
			r.SlashCommand("/rewind", cmds.OnPlayerRewind)
			r.Route("/filter", func(r handler.Router) {
				r.SlashCommand("/equalizer", cmds.OnFilterEqualizer)
				r.SlashCommand("/karaoke", cmds.OnFilterKaraoke)
				r.SlashCommand("/timescale", cmds.OnFilterTimescale)
				r.SlashCommand("/tremolo", cmds.OnFilterTremolo)
				r.SlashCommand("/vibrato", cmds.OnFilterVibrato)
				r.SlashCommand("/rotation", cmds.OnFilterRotation)
				r.SlashCommand("/distortion", cmds.OnFilterDistortion)
				r.SlashCommand("/channel-mix", cmds.OnFilterChannelMix)
				r.SlashCommand("/low-pass", cmds.OnFilterLowPass)
				r.SlashCommand("/clear", cmds.OnFilterClear)
			})

			r.Component("/previous", cmds.OnPlayerPreviousButton)
			r.Component("/pause_play", cmds.OnPlayerPlayPauseButton)
			r.Component("/next", cmds.OnPlayerNextButton)
			r.Component("/stop", cmds.OnPlayerStopButton)
		})
	})
	router.Route("/queue", func(r handler.Router) {
		r.Use(cmds.OnHasPlayer)
		r.SlashCommand("/clear", cmds.OnQueueClear)
		r.SlashCommand("/remove", cmds.OnQueueRemove)
		r.Autocomplete("/remove", cmds.OnQueueAutocomplete)
		r.SlashCommand("/shuffle", cmds.OnQueueShuffle)
		r.SlashCommand("/show", cmds.OnQueueShow)
		r.SlashCommand("/type", cmds.OnQueueType)
	})
	router.Route("/history", func(r handler.Router) {
		r.Use(cmds.OnHasPlayer)
		r.SlashCommand("/clear", cmds.OnHistoryClear)
		r.SlashCommand("/show", cmds.OnHistoryShow)
	})
	router.Route("/playlists", func(r handler.Router) {
		r.SlashCommand("/list", cmds.OnPlaylistsList)
		r.SlashCommand("/show", cmds.OnPlaylistShow)
		r.Autocomplete("/show", cmds.OnPlaylistAutocomplete)
		r.SlashCommand("/play", cmds.OnPlaylistPlay)
		r.Autocomplete("/play", cmds.OnPlaylistAutocomplete)
		r.SlashCommand("/create", cmds.OnPlaylistCreate)
		r.SlashCommand("/delete", cmds.OnPlaylistDelete)
		r.Autocomplete("/delete", cmds.OnPlaylistAutocomplete)
		r.SlashCommand("/add", cmds.OnPlaylistAdd)
		r.Autocomplete("/add", cmds.OnPlaylistAutocomplete)
		r.SlashCommand("/remove", cmds.OnPlaylistRemove)
		r.Autocomplete("/remove", cmds.OnPlaylistRemoveAutocomplete)
	})
	router.Route("/liked-songs", func(r handler.Router) {
		r.SlashCommand("/show", cmds.OnLikedSongsShow)
		// r.SlashCommand("/add", cmds.OnLikedSongsAdd)
		r.SlashCommand("/remove", cmds.OnLikedSongsRemove)
		r.Autocomplete("/remove", cmds.OnLikedSongsAutocomplete)
		r.SlashCommand("/clear", cmds.OnLikedSongsClear)
		r.Component("/add", cmds.OnLikedSongsAddButton)
	})
	router.Route("/settings", func(r handler.Router) {
		r.SlashCommand("/list", cmds.OnSettingsList)
		r.SlashCommand("/joinmessage", cmds.OnSettingsJoin)
		r.SlashCommand("/leavemessage", cmds.OnSettingsLeave)
		r.SlashCommand("/announcementchannel", cmds.OnSettingsAnnouncement)
		r.SlashCommand("/djrole", cmds.OnSettingsDJRole)
		r.SlashCommand("/nsfw", cmds.OnSettingsNSFW)
		r.SlashCommand("/rolesaver", cmds.OnSettingsRoleSaver)
	})
	router.Route("/admin", func(r handler.Router) {
		r.Route("/ban", func(r handler.Router) {
			r.SlashCommand("/add", cmds.OnAdminBanAdd)
			r.SlashCommand("/remove", cmds.OnAdminBanRemove)
			r.SlashCommand("/list", cmds.OnAdminBanList)
		})
		r.SlashCommand("/kick", cmds.OnAdminKick)
	})
	router.Route("/tags", func(r handler.Router) {
		r.SlashCommand("/create", cmds.OnTagCreate)
		r.SlashCommand("/delete", cmds.OnTagDelete)
		r.Autocomplete("/delete", cmds.OnTagAutocomplete)
		r.SlashCommand("/edit", cmds.OnTagEdit)
		r.Autocomplete("/edit", cmds.OnTagAutocomplete)
		r.SlashCommand("/info", cmds.OnTagInfo)
		r.Autocomplete("/info", cmds.OnTagAutocomplete)
		r.SlashCommand("/list", cmds.OnTagList)
		r.SlashCommand("/search", cmds.OnTagSearch)
		r.SlashCommand("/publish", cmds.OnTagPublish)
		r.Autocomplete("/publish", cmds.OnTagAutocomplete)
		r.SlashCommand("/unpublish", cmds.OnTagUnpublish)
		r.Autocomplete("/unpublish", cmds.OnTagAutocomplete)
		r.SlashCommand("/send", cmds.OnTagSend)
		r.Autocomplete("/send", cmds.OnTagAutocomplete)
	})
	router.Route("/notification", func(r handler.Router) {
		r.SlashCommand("/create", cmds.OnNotificationCreate)
		r.SlashCommand("/delete", cmds.OnNotificationDelete)
		r.SlashCommand("/list", cmds.OnNotificationList)
	})
	router.Route("/neko", func(r handler.Router) {
		for _, name := range []string{"bite", "cuddle", "feed", "hug", "kiss", "lick", "neko", "pat", "poke", "slap", "tickle"} {
			r.SlashCommand("/"+name, cmds.OnNeko)
		}
	})
	router.Route("/utility", func(r handler.Router) {
		r.SlashCommand("/hastebin", cmds.OnHastebin)
		r.SlashCommand("/translate", cmds.OnTranslate)
		r.SlashCommand("/steal-emote", cmds.OnStealEmote)
	})
	router.Route("/info", func(r handler.Router) {
		r.SlashCommand("/help", cmds.OnInfoHelp)
		r.SlashCommand("/info", cmds.OnInfoInfo)
		r.SlashCommand("/avatar", cmds.OnInfoAvatar)
		r.SlashCommand("/servericon", cmds.OnInfoServerIcon)
		r.SlashCommand("/serverbanner", cmds.OnInfoServerBanner)
		r.SlashCommand("/uptime", cmds.OnInfoUptime)
		r.SlashCommand("/vote", cmds.OnInfoVote)
		r.SlashCommand("/privacy", cmds.OnInfoPrivacy)
		r.SlashCommand("/commands", cmds.OnInfoCommands)
		r.SlashCommand("/dashboard", cmds.OnInfoDashboard)
	})

	return router
}

// onInteractionError logs errors returned by interaction handlers with enough context to find the failing command.
func onInteractionError(e *handler.InteractionEvent, err error) {
	attrs := []any{
		slog.Int("type", int(e.Type())),
		slog.String("user_id", e.User().ID.String()),
		tint.Err(err),
	}
	if guildID := e.GuildID(); guildID != nil {
		attrs = append(attrs, slog.String("guild_id", guildID.String()))
	}
	switch i := e.Interaction.(type) {
	case discord.ApplicationCommandInteraction:
		if data, ok := i.Data.(discord.SlashCommandInteractionData); ok {
			attrs = append(attrs, slog.String("command", data.CommandPath()))
		} else {
			attrs = append(attrs, slog.String("command", i.Data.CommandName()))
		}
	case discord.AutocompleteInteraction:
		attrs = append(attrs, slog.String("autocomplete", i.Data.CommandPath()))
	case discord.ComponentInteraction:
		attrs = append(attrs, slog.String("custom_id", i.Data.CustomID()))
	case discord.ModalSubmitInteraction:
		attrs = append(attrs, slog.String("custom_id", i.Data.CustomID))
	}
	slog.Error("error handling interaction", attrs...)
}

// onInteractionNotFound answers published tags, which are guild commands without a route of their own.
// Other interactions without a matching route are logged, and the user is told instead of letting them time out.
func (c *commands) onInteractionNotFound(e *handler.InteractionEvent) error {
	var route string
	switch i := e.Interaction.(type) {
	case discord.ApplicationCommandInteraction:
		if tag, err := c.Database.GetTagByCommandID(e.Ctx, int64(i.Data.CommandID())); err == nil && tag.CommandID > 0 {
			return e.Respond(discord.InteractionResponseTypeCreateMessage, discord.MessageCreate{
				Content:         tag.Content,
				AllowedMentions: &discord.AllowedMentions{},
			})
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			slog.Error("failed to load published tag", slog.String("command_id", i.Data.CommandID().String()), tint.Err(err))
		}
		route = i.Data.CommandName()
		if data, ok := i.Data.(discord.SlashCommandInteractionData); ok {
			route = data.CommandPath()
		}
	case discord.ComponentInteraction:
		route = i.Data.CustomID()
	case discord.ModalSubmitInteraction:
		route = i.Data.CustomID
	case discord.AutocompleteInteraction:
		slog.Warn("no handler for interaction", slog.Int("type", int(e.Type())), slog.String("route", i.Data.CommandPath()))
		return e.Respond(discord.InteractionResponseTypeAutocompleteResult, discord.AutocompleteResult{Choices: []discord.AutocompleteChoice{}})
	}
	slog.Warn("no handler for interaction", slog.Int("type", int(e.Type())), slog.String("route", route))
	return e.Respond(discord.InteractionResponseTypeCreateMessage, ui.CreateError("This interaction is not supported anymore."))
}
