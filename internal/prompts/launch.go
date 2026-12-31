// SPDX-License-Identifier: Apache-2.0
package prompts

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

var openLead = regexp.MustCompile(`(?i)^\s*(?:(?:请|麻烦|帮忙|帮我|给我|你|先)\s*)*(?:打开|启动|进入|访问|开一下|(?:please\s+)?(?:open|visit|launch|go to)\s+)(?:一下)?\s*`)
var viaBrowser = regexp.MustCompile(`(?i)^\s*(?:(?:请|麻烦|帮我|你|先)\s*)*(?:用|使用|在|using\s+|in\s+)\s*`)
var namedBrowser = regexp.MustCompile(`(?i)^(?:google\s*chrome|chrome|谷歌浏览器|microsoft\s*edge|edge|微软浏览器|firefox|火狐浏览器|火狐|默认浏览器|浏览器|(?:default\s+)?browser)(?:浏览器)?`)
var webAddress = regexp.MustCompile(`(?i)^(?:(?:https?://)[^\s，。！？、；“”\"<>]+|(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,24}(?::\d+)?(?:[/?#][^\s，。！？、；“”\"<>]*)?)`)
var connector = regexp.MustCompile(`(?i)^(?:里|中|上|然后|再|去|在|到|打开|访问|进入|and\s+|go to\s+|open\s+|visit\s+|on\s+|[\s,.，。:：、])+\s*`)

func boundary(rest string) bool {
	if rest == "" {
		return true
	}
	first := []rune(rest)[0]
	return first > unicode.MaxASCII || unicode.IsSpace(first) || strings.ContainsRune(",.!?:;", first)
}

func browserName(raw string) string {
	s := strings.ToLower(raw)
	switch {
	case strings.Contains(s, "chrome") || strings.Contains(s, "谷歌"):
		return "Google Chrome"
	case strings.Contains(s, "edge") || strings.Contains(s, "微软"):
		return "Microsoft Edge"
	case strings.Contains(s, "firefox") || strings.Contains(s, "火狐"):
		return "Firefox"
	default:
		return "Browser"
	}
}

// DirectOpen recognises an explicit opening clause, not a keyword anywhere in
// the user's message. It never derives a URL from an arbitrary search term.
// The remaining free-form goal is left to the model.
func DirectOpen(text string) (browser, site string) {
	text = strings.TrimSpace(text)
	if text == "" || destructive.MatchString(text) {
		return "", ""
	}
	lead := openLead.FindString(text)
	via := false
	if lead == "" {
		lead = viaBrowser.FindString(text)
		via = true
	}
	if lead == "" {
		return "", ""
	}
	rest := text[len(lead):]
	if name := namedBrowser.FindString(rest); name != "" && !webAddress.MatchString(rest) && boundary(rest[len(name):]) {
		browser = browserName(name)
		rest = strings.TrimSpace(rest[len(name):])
		if via && !open.MatchString(rest) && !strings.HasPrefix(rest, "访问") {
			return "", ""
		}
		rest = connector.ReplaceAllString(rest, "")
	} else if via {
		return "", ""
	}
	if raw := webAddress.FindString(rest); raw != "" && boundary(rest[len(raw):]) {
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		if u, e := url.Parse(raw); e == nil && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "\\\"<>") {
			return browser, raw
		}
		return browser, ""
	}
	// A malformed or unsupported address must not turn into an alias launch.
	if head := strings.Fields(rest); len(head) > 0 && strings.ContainsAny(head[0], "/@\\") {
		return browser, ""
	}
	for _, matcher := range sites {
		ix := matcher.pattern.FindStringIndex(rest)
		if ix != nil && ix[0] == 0 && boundary(rest[ix[1]:]) {
			return browser, matcher.value
		}
	}
	return browser, ""
}
