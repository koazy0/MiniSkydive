// SPDX-License-Identifier: Apache-2.0
// Adapted from actions/parser.py. See NOTICE.
package prompts

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
)

var clear = regexp.MustCompile(`(?i)^(?:请?(?:帮我)?(?:(?:清除|清空|清屏|擦掉|清掉|删掉)(?:一下)?(?:这朵花|这幅画|屏幕上的画|画笔|涂鸦|字幕|标注|画)|擦掉画)(?:一下)?|(?:please\s+)?clear\s+(?:the\s+)?(?:ink|drawing|overlay|captions|flower))[\s。.!！]*$`)
var destructive = regexp.MustCompile(`(?i)(?:删|清空|卸载|发送|发出|提交|付款|支付|关闭|退出|重启|关机|\b(?:delete|remove|rm|send|submit|pay|purchase|close|quit|exit|kill|shutdown)\b)`)
var open = regexp.MustCompile(`(?i)(?:打开|启动|切到|切换|进入|回到|进一下|开一下|\b(?:open|launch|start|go to|visit|switch to)\b)`)

//go:embed instant.json
var instantData []byte

type matcher struct {
	pattern *regexp.Regexp
	value   string
}

var apps = map[string][]matcher{}
var sites []matcher

func init() {
	var src struct {
		Apps  map[string][][2]string
		Sites [][2]string
	}
	if err := json.Unmarshal(instantData, &src); err != nil {
		panic(err)
	}
	compile := func(rows [][2]string) []matcher {
		var out []matcher
		for _, row := range rows {
			if row[1] == "QQ" {
				row[0] = `(?:^|[^a-z])qq(?:$|[^a-z音]|音(?:$|[^乐]))`
			}
			out = append(out, matcher{regexp.MustCompile("(?i)" + row[0]), row[1]})
		}
		return out
	}
	sites = compile(src.Sites)
	for platform, rows := range src.Apps {
		apps[platform] = compile(rows)
	}
}

func Instant(text, target string, partial bool) (string, string) {
	text = strings.TrimSpace(text)
	if clear.MatchString(text) {
		return "clear", ""
	}
	if !partial || destructive.MatchString(text) || !open.MatchString(text) {
		return "", ""
	}
	if target == "windows" {
		if browser, site := DirectOpen(text); site != "" {
			return "open_url", site
		} else if browser != "" {
			return "open_app", browser
		}
	}
	for _, m := range sites {
		if m.pattern.MatchString(text) {
			return "open_url", m.value
		}
	}
	for _, m := range apps[target] {
		if m.pattern.MatchString(text) {
			return "open_app", m.value
		}
	}
	return "", ""
}
func KnownApp(name string) bool {
	for _, platform := range apps {
		for _, m := range platform {
			if name == m.value {
				return true
			}
		}
	}
	return false
}
func Destructive(s string) bool { return destructive.MatchString(s) }
