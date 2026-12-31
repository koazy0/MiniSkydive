//go:build windows

package browser

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestLaunchTarget(t *testing.T) {
	for _, kind := range []string{"", "chrome.exe", "chrome --other", "msedge /unsafe", "../chrome"} {
		if _, _, e := launchTarget(kind, 9222); e == nil {
			t.Fatal("invalid browser accepted")
		}
	}
	for _, port := range []int{-10, 0, 80, 65536} {
		if _, _, e := launchTarget("chrome", port); e == nil {
			t.Fatal("invalid port")
		}
	}
	for _, kind := range []string{"chrome", "msedge"} {
		exe, args, e := launchTarget(kind, 9222)
		if e != nil {
			continue
		}
		if !filepath.IsAbs(exe) || filepath.Base(exe) != kind+".exe" || args[0] != "--remote-debugging-address=127.0.0.1" || args[1] != "--remote-debugging-port=9222" || !strings.HasSuffix(args[2], filepath.Join("MiniSkydive-Go", kind+"-9222")) || args[len(args)-1] != "about:blank" {
			t.Fatal("unexpected launch target")
		}
	}
}
func TestWaitForBrowser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/version" {
			t.Error("unexpected path")
		}
		fmt.Fprintf(w, `{"webSocketDebuggerUrl":"ws://%s/devtools/browser/abc-def"}`, r.Host)
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	if e := waitForBrowser(t.Context(), port); e != nil {
		t.Fatal(e)
	}
	if Launch(t.Context(), "chrome", port) == nil {
		t.Fatal("busy port should not launch")
	}
}
func TestWebsiteAddress(t *testing.T) {
	u, err := websiteAddress(" youtube.com ")
	if err != nil || u.String() != "https://youtube.com" || !sameWebsite(u, "https://www.youtube.com") {
		t.Fatal(u, err)
	}
	for _, origin := range []string{"https://www.youtube.com.evil.invalid", "http://youtube.com", "https://youtube.com:8000", "https://accounts.example.org"} {
		if sameWebsite(u, origin) {
			t.Error(origin)
		}
	}
	for _, raw := range []string{"", "file:///C:/example", "chrome://newtab", "javascript:alert(1)", "https://user:pass@host", "http://", "abc def", "--flag value", "https://host:65536", "data:text/html,abc", "https://host\nX:abc"} {
		if _, err := websiteAddress(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestOpenWebsiteChecksBrowserBeforeCreatingTab(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/json/version" {
			t.Error("contacted an unverified listener")
		}
		fmt.Fprint(w, `{"webSocketDebuggerUrl":"ws://example.org:9222/devtools/browser/no"}`)
	}))
	defer srv.Close()
	if _, err := OpenWebsite(t.Context(), "chrome", srv.Listener.Addr().(*net.TCPAddr).Port, "https://example.com"); err == nil {
		t.Fatal("bad version accepted")
	}
}
