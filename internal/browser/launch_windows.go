//go:build windows

package browser

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// Only a user click in the settings panel can start a browser. The model
// and web pages cannot provide paths, URLs, profiles or command-line flags.
func launchTarget(kind string, port int) (string, []string, error) {
	var suffix string
	switch kind {
	case "chrome":
		suffix = "Google/Chrome/Application/chrome.exe"
	case "msedge":
		suffix = "Microsoft/Edge/Application/msedge.exe"
	default:
		return "", nil, errors.New("请选择 Chrome 或 Edge。")
	}
	if port < 1024 || port > 65535 {
		return "", nil, errors.New("请检查高级设置里的端口。")
	}
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil || !filepath.IsAbs(local) {
		return "", nil, errors.New("找不到浏览器的配置目录。")
	}
	profile := filepath.Join(local, "MiniSkydive-Go", fmt.Sprintf("%s-%d", kind, port))
	args := []string{"--remote-debugging-address=127.0.0.1", fmt.Sprintf("--remote-debugging-port=%d", port), "--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check", "--disable-background-mode", "--new-window", "about:blank"}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86, windows.FOLDERID_LocalAppData} {
		root, e := windows.KnownFolderPath(id, 0)
		if e != nil || !filepath.IsAbs(root) {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(suffix))
		if st, e := os.Stat(path); e == nil && st.Mode().IsRegular() {
			return path, args, nil
		}
	}
	return "", nil, errors.New("没找到这个浏览器，请换一个试试。")
}

func Launch(ctx context.Context, kind string, port int) error {
	exe, args, e := launchTarget(kind, port)
	if e != nil {
		return e
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Do not open another profile on top of another listener or take it over.
	l, e := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if e != nil {
		return errors.New("这个端口已被其他程序占用，请在高级设置里换个端口。")
	}
	l.Close()
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return errors.New("浏览器没能启动。请试试另一款浏览器。")
	}
	// The user owns this window even after the assistant is closed.
	go func() { _ = cmd.Wait() }()
	return waitForBrowser(ctx, port)
}

func waitForBrowser(parent context.Context, port int) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return errors.New("浏览器还没准备好，请稍后重试。")
		case <-ticker.C:
			var v struct{ WebSocketDebuggerURL string }
			if err := get(ctx, port, "version", &v); err != nil {
				continue
			}
			if _, err := validatedSocket(port, v.WebSocketDebuggerURL); err == nil {
				return nil
			}
			return errors.New("无法确认浏览器窗口，请换一个端口。")
		}
	}
}
