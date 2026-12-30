// SPDX-License-Identifier: Apache-2.0
// Go port of MiG-NJU/MiniSkydive audio/tts.py. See NOTICE.
package audio

import (
	"regexp"
	"strings"
)

var special = regexp.MustCompile(`(?i)</?(?:tool_call|tool_response|think|thought|im_start|im_end|asr_text)>|<\|[^|>]{1,24}\|>`)
var fence = regexp.MustCompile("(?s)```.*?```")
var inline = regexp.MustCompile("`([^`]+)`")
var link = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
var urlPattern = regexp.MustCompile(`https?://\S+`)

func DisplayText(s string) string {
	s = strings.TrimSpace(special.ReplaceAllString(s, ""))
	if len(s) > 1 && s[0] == s[len(s)-1] && (s[0] == '"' || s[0] == '\'') {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}
func Spoken(s string) string {
	s = fence.ReplaceAllString(DisplayText(s), " ")
	s = link.ReplaceAllString(s, "$1")
	s = urlPattern.ReplaceAllString(s, " ")
	s = inline.ReplaceAllString(s, "$1")
	s = strings.Join(strings.Fields(strings.NewReplacer("**", "", "__", "", "#", " ").Replace(s)), " ")
	chars := []rune(s)
	if len(chars) > 420 {
		s = string(chars[:420])
		if i := strings.LastIndexByte(s, ' '); i > 0 {
			s = s[:i]
		}
	}
	return s
}
