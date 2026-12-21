// Package votelinks turns the configured vote pages of the bot lists into named links for buttons.
package votelinks

import (
	"net/url"
	"strings"
)

// Link is a bot list's vote page.
type Link struct {
	// Name is the bot list's site, like top.gg.
	Name string `json:"name"`
	URL  string `json:"url"`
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
