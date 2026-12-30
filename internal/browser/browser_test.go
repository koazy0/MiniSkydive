package browser

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLoopbackOnly(t *testing.T) {
	if _, err := validatedSocket(9222, "ws://127.0.0.1:9222/devtools/browser/abc-123"); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{
		"ws://example.com:9222/devtools/browser/token",
		"ws://127.0.0.1:9223/devtools/browser/1",
		"ws://127.0.0.1:9222/devtools/page/1",
		"ws://127.0.0.1:9222/devtools/browser/../one",
	} {
		if _, err := validatedSocket(9222, endpoint); err == nil {
			t.Fatal(endpoint)
		}
	}
	if _, err := List(t.Context(), 0); err == nil {
		t.Fatal("accepted invalid port")
	}
}

func TestFilterAndChangedOrigin(t *testing.T) {
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/list" {
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, `[{"type":"page","id":"test","url":"https://example.org/private?q=1","title":"Tab"},
        {"type":"worker","id":"w","url":"https://example.org"},
        {"type":"page","id":"internal","url":"chrome://settings"}]`)
	}))
	defer h.Close()
	port := h.Listener.Addr().(*net.TCPAddr).Port
	pages, err := List(t.Context(), port)
	if err != nil || len(pages) != 1 || pages[0].Origin != "https://example.org" {
		t.Fatal(pages, err)
	}
	pages[0].Origin = "https://previous.example"
	if _, err := Inspect(t.Context(), port, pages[0]); err != ErrChanged {
		t.Fatal(err)
	}
}
