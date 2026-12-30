// SPDX-License-Identifier: Apache-2.0
// Windows application names adapted from actions/windows_executor.py. See NOTICE.
package agent

import (
	"miniskydive-go/internal/prompts"
	"strings"
)

var appAliases = map[string][]string{
	"Google Chrome": {"chrome", "谷歌浏览器"}, "Microsoft Edge": {"edge", "浏览器"}, "Firefox": {},
	"Notepad": {"记事本", "备忘录", "notes"}, "Calculator": {"calc", "计算器"},
	"Paint": {"画图", "画板", "白板", "mspaint", "freeform"}, "Explorer": {"finder", "访达", "文件资源管理器", "文件管理器"},
	"Visual Studio Code": {"vs code", "vscode", "code"}, "Settings": {"system settings", "系统设置", "设置"},
	"WeChat": {"微信"}, "Lark": {"飞书", "Feishu"},
}

func canonicalApp(s string) string {
	for name, aliases := range appAliases {
		if strings.EqualFold(s, name) {
			return name
		}
		for _, v := range aliases {
			if strings.EqualFold(s, v) {
				return name
			}
		}
	}
	return s
}
func knownApp(name string) bool   { _, ok := appAliases[name]; return ok || prompts.KnownApp(name) }
func windowsApp(name string) bool { _, ok := appAliases[name]; return ok }
