package commands

import (
	"errors"
	"log/slog"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/handler/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/topi314/tint"

	"github.com/kittybot-org/kittybot/service/bot"
	"github.com/kittybot-org/kittybot/service/bot/ui"
)

var Commands = []discord.ApplicationCommandCreate{
	playCommand,
	withEphemeral(playerCommand, "status"),
	filterCommand,
	withEphemeral(queueCommand, "show", "history"),
	playlistsCommand,
	likedSongsCommand,
	withEphemeral(tagCommand),
	tagsCommand,
	reportUserCommand,
	reportMessageCommand,
	reportUserAppCommand,
	modCommand,
	settingsCommand,
	withEphemeral(botCommand),
	withEphemeral(hastebinCommand),
	withEphemeral(translateCommand),
	stealEmoteCommand,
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
	router.Use(cmds.ephemeralReplies)
	router.Use(autoDefer)
	router.Use(cmds.notifyPlayer)
	router.SlashCommand("/play", cmds.OnPlayerPlay)
	router.Autocomplete("/play", cmds.OnPlayerPlayAutocomplete)
	router.Route("/player", func(r handler.Router) {
		// DJ mode can be turned off and on without a player.
		r.SlashCommand("/dj-mode", cmds.OnPlayerDJMode)
		// So can looking at who DJs muted.
		r.SlashCommand("/muted", cmds.OnPlayerMuted)
		r.Component("/muted/{page}", cmds.OnMutedPage)
		r.Component("/unmute/{page}", cmds.OnUnmuteSelect)
		r.Group(func(r handler.Router) {
			r.Use(cmds.OnHasPlayer)
			r.Use(cmds.OnDJMode)
			r.SlashCommand("/status", cmds.OnPlayerStatus)
			r.SlashCommand("/pause", cmds.OnPlayerPause)
			r.SlashCommand("/resume", cmds.OnPlayerResume)
			r.SlashCommand("/stop", cmds.OnPlayerStop)
			r.SlashCommand("/skip", cmds.OnPlayerNext)
			r.SlashCommand("/previous", cmds.OnPlayerPrevious)
			r.SlashCommand("/volume", cmds.OnPlayerVolume)
			r.SlashCommand("/seek", cmds.OnPlayerSeek)
			r.SlashCommand("/forward", cmds.OnPlayerForward)
			r.SlashCommand("/rewind", cmds.OnPlayerRewind)
			r.SlashCommand("/timeout", cmds.OnPlayerTimeout)

			// The buttons of the now playing message.
			r.Component("/previous", cmds.OnPlayerPreviousButton)
			r.Component("/pause_play", cmds.OnPlayerPlayPauseButton)
			r.Component("/next", cmds.OnPlayerNextButton)
			r.Component("/stop", cmds.OnPlayerStopButton)
			r.Component("/shuffle", cmds.OnPlayerShuffleButton)
			r.Component("/repeat", cmds.OnPlayerRepeatButton)
			r.Component("/queue", cmds.OnPlayerQueueButton)
			r.Component("/filters", cmds.OnPlayerFiltersButton)
		})
	})
	// The approve and deny buttons of a proposal, which non-DJs make while DJ mode applies.
	router.Component("/dj/proposal/{id}/{decision}", cmds.OnProposalDecision)
	router.Component("/dj/unmute/{user}", cmds.OnUnmute)
	// Saving the filters changes nothing about the music, so DJ mode doesn't matter.
	router.Component("/filter/save", cmds.OnFilterSave)
	router.Modal("/filter/save", cmds.OnFilterSaveModal)
	router.Route("/filter", func(r handler.Router) {
		r.Use(cmds.OnHasPlayer)
		r.Use(cmds.OnDJMode)
		r.SlashCommand("/editor", cmds.OnFilterEditor)
		r.Component("/edit/{edit}", cmds.OnFilterEdit)
		r.Component("/preset", cmds.OnFilterEdit)
		r.Component("/saved", cmds.OnFilterEdit)
		r.SlashCommand("/bass-boost", cmds.OnPlayerBassBoost)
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
	router.Route("/queue", func(r handler.Router) {
		r.Use(cmds.OnHasPlayer)
		r.Use(cmds.OnDJMode)
		r.SlashCommand("/clear", cmds.OnQueueClear)
		r.SlashCommand("/remove", cmds.OnQueueRemove)
		r.Autocomplete("/remove", cmds.OnQueueAutocomplete)
		r.SlashCommand("/shuffle", cmds.OnQueueShuffle)
		r.SlashCommand("/show", cmds.OnQueueShow)
		r.SlashCommand("/repeat", cmds.OnQueueType)
		r.SlashCommand("/history", cmds.OnHistoryShow)
		r.SlashCommand("/clear-history", cmds.OnHistoryClear)

		// The queue and history menus.
		r.Component("/page/{page}", cmds.OnQueuePage)
		r.Component("/jump/{page}", cmds.OnQueueJump)
		r.Component("/remove/{page}", cmds.OnQueueRemoveSelect)
		r.Component("/shuffle/{page}", cmds.OnQueueShuffleButton)
		r.Component("/repeat/{page}", cmds.OnQueueRepeatButton)
		r.Component("/clear-ask/{page}", cmds.OnQueueClearAsk)
		r.Component("/clear-yes", cmds.OnQueueClearYes)
		r.Component("/history/{page}", cmds.OnHistoryPage)
		r.Component("/replay/{page}", cmds.OnHistoryReplay)
		r.Component("/history-clear/{page}", cmds.OnHistoryClearButton)
	})
	router.Route("/playlists", func(r handler.Router) {
		r.SlashCommand("/list", cmds.OnPlaylistsList)
		r.SlashCommand("/show", cmds.OnPlaylistShow)
		r.Autocomplete("/show", cmds.OnPlaylistAutocomplete)
		r.SlashCommand("/play", cmds.OnPlaylistPlay)
		r.Autocomplete("/play", cmds.OnPlaylistPlayAutocomplete)
		r.SlashCommand("/create", cmds.OnPlaylistCreate)
		r.SlashCommand("/delete", cmds.OnPlaylistDelete)
		r.Autocomplete("/delete", cmds.OnPlaylistAutocomplete)
		r.SlashCommand("/add", cmds.OnPlaylistAdd)
		r.Autocomplete("/add", cmds.OnPlaylistAutocomplete)
		r.SlashCommand("/remove", cmds.OnPlaylistRemove)
		r.Autocomplete("/remove", cmds.OnPlaylistRemoveAutocomplete)

		// The playlist menus.
		r.Component("/list/{page}", cmds.OnPlaylistsPage)
		r.Component("/open", cmds.OnPlaylistOpen)
		r.Component("/{playlist}/page/{page}", cmds.OnPlaylistPage)
		r.Component("/{playlist}/remove/{page}", cmds.OnPlaylistRemoveSelect)
		r.Component("/{playlist}/play", cmds.OnPlaylistPlayButton)
		r.Component("/{playlist}/delete-ask/{page}", cmds.OnPlaylistDeleteAsk)
		r.Component("/{playlist}/delete-yes", cmds.OnPlaylistDeleteYes)
	})
	router.Route("/liked-songs", func(r handler.Router) {
		r.SlashCommand("/show", cmds.OnLikedSongsShow)
		r.SlashCommand("/remove", cmds.OnLikedSongsRemove)
		r.Autocomplete("/remove", cmds.OnLikedSongsAutocomplete)
		r.SlashCommand("/clear", cmds.OnLikedSongsClear)
		r.Component("/add", cmds.OnLikedSongsAddButton)

		// The liked songs menu.
		r.Component("/page/{page}", cmds.OnLikedSongsPage)
		r.Component("/play", cmds.OnLikedSongsPlaySelect)
		r.Component("/play-all", cmds.OnLikedSongsPlayAll)
		r.Component("/remove/{page}", cmds.OnLikedSongsRemoveSelect)
		r.Component("/clear-ask/{page}", cmds.OnLikedSongsClearAsk)
		r.Component("/clear-yes", cmds.OnLikedSongsClearYes)
	})
	router.SlashCommand("/tag", cmds.OnTagSend)
	router.Autocomplete("/tag", cmds.OnTagAutocomplete)
	router.Route("/tags", func(r handler.Router) {
		r.SlashCommand("/create", cmds.OnTagCreate)
		r.Modal("/create/{name}", cmds.OnTagCreateModal)
		r.SlashCommand("/delete", cmds.OnTagDelete)
		r.Autocomplete("/delete", cmds.OnTagAutocomplete)
		r.SlashCommand("/edit", cmds.OnTagEdit)
		r.Modal("/edit/{name}", cmds.OnTagEditModal)
		r.Autocomplete("/edit", cmds.OnTagAutocomplete)
		r.SlashCommand("/info", cmds.OnTagInfo)
		r.Autocomplete("/info", cmds.OnTagAutocomplete)
		r.SlashCommand("/list", cmds.OnTagList)
		r.SlashCommand("/search", cmds.OnTagSearch)
		r.Autocomplete("/search", cmds.OnTagSearchAutocomplete)
		r.SlashCommand("/publish", cmds.OnTagPublish)
		r.Autocomplete("/publish", cmds.OnTagAutocomplete)
		r.Modal("/publish/{name}", cmds.OnTagPublishModal)
		r.SlashCommand("/unpublish", cmds.OnTagUnpublish)
		r.Autocomplete("/unpublish", cmds.OnTagAutocomplete)

		// The tag list and tag card menus.
		r.Component("/list/{page}", cmds.OnTagListPage)
		r.Component("/search/{page}/{query}", cmds.OnTagSearchPage)
		r.Component("/open", cmds.OnTagOpen)
		r.Component("/card/{name}/show", cmds.OnTagCardShow)
		r.Component("/card/{name}/send", cmds.OnTagCardSend)
		r.Component("/card/{name}/edit", cmds.OnTagCardEdit)
		r.Component("/card/{name}/publish", cmds.OnTagCardPublish)
		r.Component("/card/{name}/unpublish", cmds.OnTagCardUnpublish)
		r.Component("/card/{name}/delete-ask", cmds.OnTagCardDeleteAsk)
		r.Component("/card/{name}/delete-yes", cmds.OnTagCardDeleteYes)
	})
	router.SlashCommand("/report", cmds.OnReportUser)
	router.Modal("/report/{user}", cmds.OnReportUserModal)
	router.MessageCommand("/Report message", cmds.OnReportMessage)
	router.UserCommand("/Report user", cmds.OnReportUserApp)
	router.Route("/mod", func(r handler.Router) {
		r.SlashCommand("/ban", cmds.OnAdminBanAdd)
		r.SlashCommand("/unban", cmds.OnAdminBanRemove)
		r.SlashCommand("/bans", cmds.OnAdminBanList)
		r.SlashCommand("/kick", cmds.OnAdminKick)
		r.SlashCommand("/reports", cmds.OnModReports)
		r.Autocomplete("/reports", cmds.OnReportsAutocomplete)
		r.SlashCommand("/delete-reports", cmds.OnModDeleteReports)
		r.Autocomplete("/delete-reports", cmds.OnReportsAutocomplete)

		// The ban and report lists.
		r.Component("/bans/{page}", cmds.OnModBansPage)
		r.Component("/unban/{page}", cmds.OnModUnbanSelect)
		r.Component("/reports/{user}/{page}", cmds.OnModReportsPage)
		r.Component("/report-open/{user}/{page}", cmds.OnModReportOpen)
	})
	// The buttons, menu and modals of a report's log message. Their custom ids stay under /reports, so log messages
	// posted before /mod existed keep working.
	router.Route("/reports", func(r handler.Router) {
		r.Component("/{id}/confirm", cmds.OnReportConfirm)
		r.Component("/{id}/delete", cmds.OnReportDelete)
		r.SelectMenuComponent("/{id}/action", cmds.OnReportAction)
		r.Modal("/{id}/act/{action}", cmds.OnReportActionModal)
	})
	router.Route("/settings", func(r handler.Router) {
		r.SlashCommand("/", cmds.OnSettings)
		r.Component("/toggle/{column}", cmds.OnSettingsToggle)
		r.Component("/edit/{column}", cmds.OnSettingsEdit)
		r.Component("/channel/{column}", cmds.OnSettingsChannel)
		r.Component("/role/{column}", cmds.OnSettingsRole)
		r.Modal("/message/{column}", cmds.OnSettingsMessageModal)
	})
	router.Route("/bot", func(r handler.Router) {
		r.SlashCommand("/about", cmds.OnBotAbout)
		r.SlashCommand("/help", cmds.OnBotHelp)
		r.Component("/help", cmds.OnBotHelpSelect)
		r.SlashCommand("/ping", cmds.OnBotPing)
		r.SlashCommand("/uptime", cmds.OnBotUptime)
		r.SlashCommand("/vote", cmds.OnBotVote)
		r.SlashCommand("/privacy", cmds.OnBotPrivacy)
		r.SlashCommand("/dashboard", cmds.OnBotDashboard)
	})
	router.SlashCommand("/hastebin", cmds.OnHastebin)
	router.Modal("/hastebin/{visibility}", cmds.OnHastebinModal)
	router.SlashCommand("/translate", cmds.OnTranslate)
	router.Autocomplete("/translate", cmds.OnTranslateAutocomplete)

	// The music value autocompletes sit outside their routes: the player and DJ middlewares there answer with a
	// message, which an autocomplete can't show. A route only takes the interactions one of its own routes matches.
	router.Autocomplete("/player/volume", cmds.OnPlayerVolumeAutocomplete)
	router.Autocomplete("/player/seek", cmds.OnPlayerSeekAutocomplete)
	router.Autocomplete("/player/forward", cmds.OnPlayerSkipTimeAutocomplete)
	router.Autocomplete("/player/rewind", cmds.OnPlayerSkipTimeAutocomplete)
	for _, filter := range []string{"equalizer", "karaoke", "timescale", "tremolo", "vibrato", "rotation", "distortion", "channel-mix", "low-pass"} {
		router.Autocomplete("/filter/"+filter, cmds.OnFilterAutocomplete)
	}
	router.Modal("/translate/{visibility}/{from}/{to}", cmds.OnTranslateModal)
	router.SlashCommand("/steal-emote", cmds.OnStealEmote)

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
