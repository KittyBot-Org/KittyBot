package ui

import (
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/omit"
)

const (
	PrimaryColor = 0x5c5fea
	DangerColor  = 0xd43535
)

// componentsV2 marks a message as built only from components. Such messages can't carry content or embeds.
const componentsV2 = discord.MessageFlagIsComponentsV2

// Container wraps components in a container with the given accent color.
func Container(color int, components ...discord.ContainerSubComponent) discord.ContainerComponent {
	return discord.NewContainer(components...).WithAccentColor(color)
}

// CreateComponents builds a components v2 message.
func CreateComponents(components ...discord.LayoutComponent) discord.MessageCreate {
	return discord.MessageCreate{
		Components: components,
		Flags:      componentsV2,
	}
}

// UpdateComponents replaces a message's components with components v2 ones.
func UpdateComponents(components ...discord.LayoutComponent) discord.MessageUpdate {
	flags := componentsV2
	return discord.MessageUpdate{
		Components: omit.New(components),
		Flags:      &flags,
	}
}

func Create(content string) discord.MessageCreate {
	return CreateComponents(Container(PrimaryColor, discord.NewTextDisplay(content)))
}

func Createf(format string, a ...any) discord.MessageCreate {
	return Create(fmt.Sprintf(format, a...))
}

// CreateErr logs err and builds an ephemeral error message that includes it.
func CreateErr(message string, err error, a ...any) discord.MessageCreate {
	message = fmt.Sprintf(message, a...)
	logErr(message, err)
	return CreateError(message + ": " + err.Error())
}

// CreateError builds an ephemeral error message.
func CreateError(message string, a ...any) discord.MessageCreate {
	if len(a) > 0 {
		message = fmt.Sprintf(message, a...)
	}
	create := CreateComponents(Container(DangerColor, discord.NewTextDisplay(message)))
	create.Flags = create.Flags.Add(discord.MessageFlagEphemeral)
	return create
}

func Update(content string) discord.MessageUpdate {
	return UpdateComponents(Container(PrimaryColor, discord.NewTextDisplay(content)))
}

func Updatef(format string, a ...any) discord.MessageUpdate {
	return Update(fmt.Sprintf(format, a...))
}

// UpdateErr logs err and builds an error message update that includes it.
func UpdateErr(message string, err error, a ...any) discord.MessageUpdate {
	message = fmt.Sprintf(message, a...)
	logErr(message, err)
	return UpdateError(message + ": " + err.Error())
}

func UpdateError(message string, a ...any) discord.MessageUpdate {
	if len(a) > 0 {
		message = fmt.Sprintf(message, a...)
	}
	return UpdateComponents(Container(DangerColor, discord.NewTextDisplay(message)))
}
