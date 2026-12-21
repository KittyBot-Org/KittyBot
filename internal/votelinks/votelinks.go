// Package votelinks turns the configured vote pages of the bot lists into named links for buttons.
package votelinks

import (
	"fmt"
	"net/url"
	"strings"
)

// Link is a bot list's vote page.
type Link struct {
	// Name is the bot list's site, like top.gg.
	Name string `json:"name"`
	URL  string `json:"url"`
	// Widget is the image the bot list draws of the bot, empty for a bot list without one, see WithWidgets.
	Widget string `json:"widget,omitempty"`
}

// widgets are the bot lists' images of a bot, by site. They aren't documented, but are what the bot lists' pages offer.
var widgets = map[string]string{
	"top.gg":             "https://top.gg/api/v1/widgets/large/discord/bot/%s",
	"discordbotlist.com": "https://discordbotlist.com/api/v1/bots/%s/widget",
}

// WithWidgets adds the bot lists' widgets of the bot to the links.
func WithWidgets(links []Link, applicationID string) []Link {
	with := make([]Link, len(links))
	for i, link := range links {
		if pattern, ok := widgets[link.Name]; ok && applicationID != "" {
			link.Widget = fmt.Sprintf(pattern, applicationID)
		}
		with[i] = link
	}
	return with
}

// Parse names each vote page after its site.
func Parse(urls []string) []Link {
	links := make([]Link, 0, len(urls))
	for _, raw := range urls {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		name := raw
		if parsed, err := url.Parse(raw); err == nil && parsed.Hostname() != "" {
			name = strings.TrimPrefix(parsed.Hostname(), "www.")
		}
		links = append(links, Link{Name: name, URL: raw})
	}
	return links
}
