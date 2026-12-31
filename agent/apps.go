// SPDX-License-Identifier: Apache-2.0
// Windows application names adapted from actions/windows_executor.py. See NOTICE.
package agent

import (
	"miniskydive-go/internal/prompts"
	"net/url"
	"strings"
)

var appAliases = map[string][]string{
	"Google Chrome": {"chrome", "谷歌浏览器"}, "Microsoft Edge": {"edge", "微软浏览器"}, "Firefox": {"火狐", "火狐浏览器"},
	"Browser": {"浏览器", "默认浏览器", "default browser", "web browser"},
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

// Friendly progress labels expose neither full URLs nor values typed into fields.
func actionProgress(a Action, f Frame) string {
	switch a.Op {
	case "open_app":
		if a.Value == "Browser" {
			if f.BrowserName != "" {
				return "已打开 " + f.BrowserName
			}
			return "已打开浏览器"
		}
		return "已打开 " + a.Value
	case "open_url":
		if u, err := url.Parse(a.Value); err == nil && u.Hostname() != "" {
			return "已打开 " + strings.TrimPrefix(u.Hostname(), "www.")
		}
		return "已打开网页"
	case "press", "hotkey":
		if strings.EqualFold(a.Value, "enter") {
			return "已按回车"
		}
		if strings.EqualFold(a.Value, "ctrl+a") {
			return "已全选"
		}
		return "已使用快捷键"
	}
	if title, ok := map[string]string{"click": "已点击", "double_click": "已双击", "right_click": "已右键点击", "type": "已输入文字", "select": "已选择选项", "scroll": "已滚动", "move": "已移动鼠标", "drag": "已拖动", "stroke": "已绘制", "clear": "已清除标记"}[a.Op]; ok {
		return title
	}
	return "已完成操作"
}
