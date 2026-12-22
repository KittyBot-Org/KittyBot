package commands

import (
	"errors"
	"sync"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/omit"
)

// autoDeferAfter is how long after an interaction was created the bot defers it if the handler hasn't replied yet.
// Discord drops interactions that get no reply within three seconds, and the event takes a moment to reach the bot.
const autoDeferAfter = 2 * time.Second

// autoDeferMinWait is the least time a handler gets to reply before it is deferred.
const autoDeferMinWait = 500 * time.Millisecond

var errDeferredModal = errors.New("cannot open a modal after the interaction was deferred")

// autoDefer defers commands whose handler takes too long to reply, so a slow service doesn't leave the user without
// an answer. Once deferred, the handler's reply turns into an edit of the deferred response.
// Ephemeral replies after a deferral are sent as an ephemeral follow-up instead, so they stay private.
//
// Components are left alone: a button handler may defer an ephemeral reply itself and then edit it, and that edit
// would hit the button's message instead if this deferred it first.
func autoDefer(next handler.Handler) handler.Handler {
	return func(e *handler.InteractionEvent) error {
		if e.Type() != discord.InteractionTypeApplicationCommand {
			return next(e)
		}

		d := &deferrer{event: e, respond: e.Respond}
		e.Respond = d.Respond

		// Handlers that defer themselves do it right away, so give them a moment even if the event arrived late.
		timer := time.AfterFunc(max(time.Until(e.ID().Time().Add(autoDeferAfter)), autoDeferMinWait), d.deferNow)
		defer timer.Stop()
		return next(e)
	}
}

type deferrer struct {
	event   *handler.InteractionEvent
	respond func(discord.InteractionResponseType, discord.InteractionResponseData, ...rest.RequestOpt) error

	// mu is held while responding, so a reply that races the deferral waits for it and then edits the deferred response.
	mu        sync.Mutex
	responded bool
	deferred  bool
}

func (d *deferrer) deferNow() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.responded {
		return
	}
	d.responded = true
	if err := d.respond(discord.InteractionResponseTypeDeferredCreateMessage, nil); err == nil {
		d.deferred = true
	}
}

func (d *deferrer) Respond(responseType discord.InteractionResponseType, data discord.InteractionResponseData, opts ...rest.RequestOpt) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.deferred {
		d.responded = true
		return d.respond(responseType, data, opts...)
	}

	switch responseType {
	case discord.InteractionResponseTypeDeferredCreateMessage, discord.InteractionResponseTypeDeferredUpdateMessage:
		// Already deferred.
		return nil
	case discord.InteractionResponseTypeModal:
		return errDeferredModal
	}

	switch message := data.(type) {
	case discord.MessageCreate:
		// The deferred reply can't turn ephemeral, so replace it with an ephemeral follow-up.
		if message.Flags.Has(discord.MessageFlagEphemeral) {
			_ = d.event.DeleteInteractionResponse(opts...)
			_, err := d.event.CreateFollowupMessage(message, opts...)
			return err
		}
		_, err := d.event.UpdateInteractionResponse(createToUpdate(message), opts...)
		return err
	case discord.MessageUpdate:
		_, err := d.event.UpdateInteractionResponse(message, opts...)
		return err
	}
	return d.respond(responseType, data, opts...)
}

// createToUpdate turns a reply into an edit of the deferred response.
func createToUpdate(message discord.MessageCreate) discord.MessageUpdate {
	flags := message.Flags.Remove(discord.MessageFlagEphemeral)
	update := discord.MessageUpdate{
		Content:         &message.Content,
		Embeds:          omit.New(message.Embeds),
		Components:      omit.New(message.Components),
		Files:           message.Files,
		AllowedMentions: message.AllowedMentions,
		Flags:           &flags,
	}
	return update
}
