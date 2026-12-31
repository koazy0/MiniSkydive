//go:build windows && integration

package browser

import (
	"context"
	"fmt"
	"github.com/coder/websocket"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Use the production launcher parameters but never the user's saved profile.
func TestOneClickIsolated(t *testing.T) {
	for _, kind := range []string{"chrome", "msedge"} {
		t.Run(kind, func(t *testing.T) {
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := l.Addr().(*net.TCPAddr).Port
			exe, flags, err := launchTarget(kind, port)
			l.Close()
			if err != nil {
				t.Skip(err)
			}
			profile := t.TempDir()
			flags[1] = "--remote-debugging-port=0"
			flags[2] = "--user-data-dir=" + profile
			flags = append([]string{"--headless=new", "--disable-extensions", "--disable-sync", "--disable-background-networking", "--disable-component-update"}, flags...)
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, flags...)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() { _ = cmd.Wait(); close(done) }()
			var socket string
			defer func() {
				if socket != "" {
					quit, stop := context.WithTimeout(context.Background(), 2*time.Second)
					c, _, err := websocket.Dial(quit, socket, &websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}})
					if err == nil {
						_ = c.Write(quit, websocket.MessageText, []byte(`{"id":1,"method":"Browser.close"}`))
						_, _, _ = c.Read(quit)
						_ = c.CloseNow()
					}
					stop()
				}
				select {
				case <-done:
				case <-time.After(3 * time.Second):
					cancel()
					<-done
				}
				time.Sleep(500 * time.Millisecond)
			}()
			for ctx.Err() == nil {
				buf, e := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
				lines := strings.Fields(string(buf))
				if e == nil && len(lines) == 2 {
					actual, err := strconv.Atoi(lines[0])
					if err != nil || actual < 1024 || actual > 65535 {
						t.Fatal("unexpected port")
					}
					port = actual
					socket, err = validatedSocket(port, fmt.Sprintf("ws://127.0.0.1:%d%s", port, lines[1]))
					if err != nil {
						t.Fatal(err)
					}
					break
				}
				time.Sleep(80 * time.Millisecond)
			}
			if socket == "" {
				t.Fatal("missing private socket")
			}
			if err := waitForBrowser(ctx, port); err != nil {
				t.Fatal(err)
			}
			if _, err := List(ctx, port); err != nil {
				t.Fatal(err)
			}
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/start" && r.URL.Query().Get("q") == "a+b & ? test" {
					fmt.Fprint(w, "<title>Wanted</title><button>OK</button>")
				} else {
					fmt.Fprint(w, "<title>Another</title>")
				}
			}))
			defer site.Close()
			other, err := OpenWebsite(ctx, kind, port, site.URL)
			if err != nil || other.Title != "Another" {
				t.Fatal("first tab", other, err)
			}
			wanted, err := OpenWebsite(ctx, kind, port, site.URL+"/start?q=a%2Bb%20%26%20%3F%20test#part")
			if err != nil || wanted.ID == other.ID || wanted.Title != "Wanted" || wanted.Origin != site.URL {
				t.Fatal("wrong tab", wanted, err)
			}
			summary, err := Inspect(ctx, port, wanted)
			if err != nil || summary.Buttons != 1 {
				t.Fatal("selected page unusable", summary, err)
			}
			t.Log("Opened and selected the requested tab, including on a busy port")
		})
	}
}
