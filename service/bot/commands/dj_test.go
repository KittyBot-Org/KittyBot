package commands

import (
	"errors"
	"testing"

	"github.com/disgoorg/disgo/discord"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/service/bot"
)

func TestProposalReply(t *testing.T) {
	proposal := botwire.Proposal{ID: "abc", UserID: 2, Description: "skip the song"}
	tests := []struct {
		name    string
		created bool
		err     error
		// asks is whether the reply is the question to the DJs, which everyone has to see.
		asks bool
	}{
		{"the reply asks", true, nil, true},
		{"asked already", false, nil, false},
		{"failed", false, errors.New("no"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			message := proposalReply(proposal, tt.created, tt.err, "https://example.com/player/1")
			if public := !message.Flags.Has(discord.MessageFlagEphemeral); public != tt.asks {
				t.Errorf("public = %t, want %t", public, tt.asks)
			}
			buttons := false
			for _, component := range message.Components {
				container, ok := component.(discord.ContainerComponent)
				if !ok {
					continue
				}
				for _, sub := range container.Components {
					if _, ok := sub.(discord.ActionRowComponent); ok {
						buttons = true
					}
				}
			}
			if buttons != tt.asks {
				t.Errorf("buttons = %t, want %t", buttons, tt.asks)
			}
		})
	}
}

func TestWithNote(t *testing.T) {
	asked := bot.ProposalMessage(botwire.Proposal{ID: "abc", UserID: 2, Description: "skip the song"}, "https://example.com/player/1").Components
	noted := withNote(asked, "Unmuted")
	if len(noted) != 1 {
		t.Fatalf("components = %#v", noted)
	}
	subs := noted[0].(discord.ContainerComponent).Components
	if len(subs) != 2 {
		t.Fatalf("expected the text and the note without buttons, got %#v", subs)
	}
	if text, ok := subs[1].(discord.TextDisplayComponent); !ok || text.Content != "-# Unmuted" {
		t.Errorf("note = %#v", subs[1])
	}
}
