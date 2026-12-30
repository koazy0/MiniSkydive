//go:build windows

package desktop

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
	"miniskydive-go/agent"
)

// Launch targets are fixed system paths or validated web URLs. Never interpret
// a model-provided program path, arguments, shell syntax or protocol handler.
func launch(a agent.Action) error {
	var target string
	switch a.Op {
	case "open_app":
		path, err := applicationPath(a.Value)
		if err != nil {
			return err
		}
		target = path
	case "open_url":
		if !agent.WebURL(a.Value) {
			return agent.ErrDenied
		}
		target = a.Value
	default:
		return agent.ErrDenied
	}
	ptr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, ptr, nil, nil, windows.SW_SHOWNORMAL)
}

// Resolve only fixed installed targets. No PATH search, executable arguments,
// shell expansion, user-supplied paths, or downloads.
func applicationPath(app string) (string, error) {
	if name := map[string]string{"Paint": "mspaint.exe", "Calculator": "calc.exe", "Notepad": "notepad.exe"}[app]; name != "" {
		dir, err := windows.GetSystemDirectory()
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, name), nil
	}
	if app == "Explorer" {
		dir, err := windows.GetWindowsDirectory()
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "explorer.exe"), nil
	}
	if app == "Settings" {
		return "ms-settings:", nil
	}
	paths := map[string][]string{
		"Google Chrome":      {"Google/Chrome/Application/chrome.exe"},
		"Microsoft Edge":     {"Microsoft/Edge/Application/msedge.exe"},
		"Firefox":            {"Mozilla Firefox/firefox.exe"},
		"Visual Studio Code": {"Microsoft VS Code/Code.exe"},
		"WeChat":             {"Tencent/WeChat/WeChat.exe", "Tencent/Weixin/Weixin.exe"},
		"Lark":               {"Feishu/Feishu.exe", "Lark/Lark.exe"},
	}[app]
	if len(paths) == 0 {
		return "", agent.ErrDenied
	}
	for _, folder := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86} {
		root, err := windows.KnownFolderPath(folder, 0)
		if err != nil || !filepath.IsAbs(root) {
			continue
		}
		for _, relative := range paths {
			path := filepath.Join(root, filepath.FromSlash(relative))
			if st, e := os.Stat(path); e == nil && st.Mode().IsRegular() {
				return path, nil
			}
		}
	}
	return "", errors.New("未在系统程序目录找到已批准的应用")
}
