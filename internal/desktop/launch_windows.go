//go:build windows

package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"miniskydive-go/agent"
	"miniskydive-go/internal/prompts"
)

// Only fixed application identities may be launched. There is no PATH search,
// command string, shell parser or program path supplied by the model.
var locations = map[string][]string{
	"Google Chrome":      {"Google/Chrome/Application/chrome.exe"},
	"Microsoft Edge":     {"Microsoft/Edge/Application/msedge.exe"},
	"Firefox":            {"Mozilla Firefox/firefox.exe", "Programs/Mozilla Firefox/firefox.exe"},
	"Visual Studio Code": {"Microsoft VS Code/Code.exe", "Programs/Microsoft VS Code/Code.exe"},
	"WeChat":             {"Tencent/WeChat/WeChat.exe", "Tencent/Weixin/Weixin.exe", "Programs/Tencent/Weixin/Weixin.exe"},
	"Lark":               {"Feishu/Feishu.exe", "Lark/Lark.exe", "Programs/Feishu/Feishu.exe"},
}
var systemApps = map[string]string{"Paint": "mspaint.exe", "Calculator": "calc.exe", "Notepad": "notepad.exe"}
var browserNames = []string{"Google Chrome", "Microsoft Edge", "Firefox"}

func usableExecutable(path, base string) bool {
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 || !strings.EqualFold(filepath.Base(path), base) || strings.ContainsAny(path, "\x00\r\n\"") {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func readDefault(root registry.Key, sub, name string) string {
	k, e := registry.OpenKey(root, sub, registry.QUERY_VALUE)
	if e != nil {
		return ""
	}
	defer k.Close()
	val, typ, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	if typ == registry.EXPAND_SZ {
		val, _ = registry.ExpandString(val)
	}
	return strings.Trim(strings.TrimSpace(val), "\"")
}

func installedPath(app string) (string, error) {
	if name := systemApps[app]; name != "" {
		if dir, err := windows.GetSystemDirectory(); err == nil {
			p := filepath.Join(dir, name)
			if usableExecutable(p, name) {
				return p, nil
			}
		}
	} else if app == "Explorer" {
		if dir, err := windows.GetWindowsDirectory(); err == nil {
			p := filepath.Join(dir, "explorer.exe")
			if usableExecutable(p, "explorer.exe") {
				return p, nil
			}
		}
	} else if app == "Settings" {
		return "ms-settings:", nil
	} else if paths := locations[app]; len(paths) > 0 {
		for _, folder := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86, windows.FOLDERID_LocalAppData} {
			root, err := windows.KnownFolderPath(folder, 0)
			if err != nil || !filepath.IsAbs(root) {
				continue
			}
			for _, rel := range paths {
				p := filepath.Join(root, filepath.FromSlash(rel))
				if usableExecutable(p, filepath.Base(rel)) {
					return p, nil
				}
			}
		}
		// App Paths default value is an absolute executable, never a command line.
		for _, rel := range paths {
			base := filepath.Base(rel)
			for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
				p := readDefault(root, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+base, "")
				if usableExecutable(p, base) {
					return p, nil
				}
			}
		}
	} else {
		return "", agent.ErrDenied
	}
	return "", fmt.Errorf("没找到%s。你可以先手动打开它，再让我继续。", DisplayName(app))
}

func DisplayName(app string) string {
	if v := map[string]string{"Browser": "默认浏览器", "Calculator": "计算器", "Notepad": "记事本", "Explorer": "文件资源管理器", "Settings": "系统设置", "Paint": "画图", "WeChat": "微信", "Lark": "飞书"}[app]; v != "" {
		return v
	}
	return app
}

func defaultBrowser() string {
	id := strings.ToLower(readDefault(registry.CURRENT_USER, `Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\UserChoice`, "ProgId"))
	name := ""
	switch {
	case strings.HasPrefix(id, "chrome"):
		name = "Google Chrome"
	case strings.HasPrefix(id, "msedge"):
		name = "Microsoft Edge"
	case strings.HasPrefix(id, "firefox"):
		name = "Firefox"
	}
	if name != "" {
		if _, err := installedPath(name); err == nil {
			return name
		}
	}
	for _, name := range browserNames {
		if _, e := installedPath(name); e == nil {
			return name
		}
	}
	return ""
}

func applicationPath(app string) (string, error) {
	if app == "Browser" {
		app = defaultBrowser()
		if app == "" {
			return "", errors.New("没找到可用的浏览器。请先打开一个网页，再让我继续。")
		}
	}
	return installedPath(app)
}
func AvailableApps() []string {
	names := []string{"Settings", "Explorer"}
	for app := range systemApps {
		names = append(names, app)
	}
	for app := range locations {
		names = append(names, app)
	}
	var available []string
	for _, app := range names {
		if _, e := installedPath(app); e == nil {
			available = append(available, app)
		}
	}
	sort.Strings(available)
	return available
}
func (n *native) configureLaunch(goal string) ([]string, string) {
	explicit, _ := prompts.DirectOpen(goal)
	if explicit == "Browser" {
		explicit = ""
	}
	n.browser = explicit
	browser := explicit
	if browser == "" {
		browser = defaultBrowser()
	}
	return AvailableApps(), browser
}

func (n *native) launch(ctx context.Context, a agent.Action) error {
	var dest string
	var args *uint16
	var err error
	switch a.Op {
	case "open_app":
		dest, err = applicationPath(a.Value)
		if err != nil {
			return err
		}
	case "open_url":
		if !agent.WebURL(a.Value) {
			return agent.ErrDenied
		}
		dest = a.Value
		// Keep Windows' HTTP(S) handler unless the user named a browser.
		if n.browser != "" {
			dest, err = applicationPath(n.browser)
			if err != nil {
				return err
			}
			args, err = windows.UTF16PtrFromString(windows.EscapeArg(a.Value))
			if err != nil {
				return agent.ErrDenied
			}
		}
	default:
		return agent.ErrDenied
	}
	ptr, err := windows.UTF16PtrFromString(dest)
	if err != nil {
		return agent.ErrDenied
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := windows.ShellExecute(0, nil, ptr, args, nil, windows.SW_SHOWNORMAL); err != nil {
		if a.Op == "open_url" {
			return errors.New("没能打开网页。请检查默认浏览器设置，或指定一个浏览器。")
		}
		return fmt.Errorf("没能启动%s。可以手动打开后继续。", DisplayName(a.Value))
	}
	return nil
}
