// Package cdplab starts one private, disposable Chrome for local CDP testing.
// There is no API for supplying a port, an existing profile or a remote URL.
package cdplab

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"miniskydive-go/internal/browser"
)

//go:embed fixture.html
var fixture []byte

const Title = "MiniSkydive · 本机测试工单"

type Lab struct {
	Port            int
	Tab             browser.Tab
	Origin          string
	chrome          *exec.Cmd
	server          *httptest.Server
	done            chan struct{}
	profile, socket string
	once            sync.Once
	closeErr        error
}

func Executable() (string, error) {
	if path := os.Getenv("MINI_CHROME"); path != "" {
		if filepath.IsAbs(path) {
			if f, e := os.Stat(path); e == nil && !f.IsDir() {
				return path, nil
			}
		}
		return "", errors.New("MINI_CHROME 需要指向已安装 Chrome 的完整路径")
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		root := os.Getenv(env)
		if !filepath.IsAbs(root) {
			continue
		}
		path := filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe")
		if info, e := os.Stat(path); e == nil && !info.IsDir() {
			return path, nil
		}
	}
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser"} {
		if path, e := exec.LookPath(name); e == nil {
			return path, nil
		}
	}
	return "", errors.New("未找到 Chrome，请设置 MINI_CHROME")
}

var privateSocket = regexp.MustCompile("^/devtools/browser/[A-Za-z0-9-]+$")

func Start(ctx context.Context, visible bool) (*Lab, error) {
	exe, err := Executable()
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	profile, err := os.MkdirTemp("", "miniskydive-cdp-")
	if err != nil {
		return nil, err
	}
	l := &Lab{profile: profile, done: make(chan struct{})}
	l.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		_, _ = w.Write(fixture)
	}))
	l.Origin = l.server.URL
	args := []string{"--no-first-run", "--no-default-browser-check", "--disable-background-networking", "--disable-sync", "--disable-extensions", "--disable-component-update", "--disable-background-mode", "--disable-default-apps", "--no-proxy-server", "--user-data-dir=" + profile, "--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0", "--window-size=1440,900"}
	if !visible {
		args = append(args, "--headless=new")
	}
	l.chrome = exec.Command(exe, append(args, l.Origin)...)
	if err = l.chrome.Start(); err != nil {
		l.Close()
		return nil, err
	}
	go func() { _ = l.chrome.Wait(); close(l.done) }()
	startup, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tick := time.NewTicker(80 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-startup.Done():
			l.Close()
			return nil, fmt.Errorf("等待独立 Chrome 测试页失败，%w", startup.Err())
		case <-l.done:
			l.Close()
			return nil, errors.New("独立 Chrome 提前退出，请检查本机调试策略")
		case <-tick.C:
		}
		if l.Port == 0 {
			b, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
			if err != nil {
				continue
			}
			lines := strings.Fields(string(b))
			if len(lines) != 2 || !privateSocket.MatchString(lines[1]) {
				continue
			}
			port, err := strconv.Atoi(lines[0])
			if err != nil || port < 1024 || port > 65535 {
				continue
			}
			l.Port = port
			l.socket = fmt.Sprintf("ws://127.0.0.1:%d%s", port, lines[1])
		}
		tabs, err := browser.List(startup, l.Port)
		if err != nil {
			continue
		}
		for _, tab := range tabs {
			if tab.Origin == l.Origin && tab.Title == Title {
				l.Tab = tab
				return l, nil
			}
		}
	}
}

func (l *Lab) Done() <-chan struct{} { return l.done }

func (l *Lab) shutdown() {
	if l.socket == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, l.socket, &websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}})
	if err != nil {
		return
	}
	defer c.CloseNow()
	_ = c.Write(ctx, websocket.MessageText, []byte(`{"id":1,"method":"Browser.close"}`))
	_, _, _ = c.Read(ctx)
}

func (l *Lab) Close() error {
	l.once.Do(func() {
		if l.chrome != nil && l.chrome.Process != nil {
			select {
			case <-l.done:
			default:
				l.shutdown()
			}
			select {
			case <-l.done:
			case <-time.After(2500 * time.Millisecond):
				_ = l.chrome.Process.Kill()
				<-l.done
			}
		}
		if l.server != nil {
			l.server.Close()
		}
		// Remove only this process's own empty-at-creation temporary directory.
		if l.profile != "" && filepath.Dir(l.profile) == filepath.Clean(os.TempDir()) && strings.HasPrefix(filepath.Base(l.profile), "miniskydive-cdp-") {
			for i := 0; i < 15; i++ {
				if l.closeErr = os.RemoveAll(l.profile); l.closeErr == nil {
					break
				}
				time.Sleep(120 * time.Millisecond)
			}
		}
	})
	return l.closeErr
}
