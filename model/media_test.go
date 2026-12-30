package model

import (
	"encoding/json"
	"io"
	"miniskydive-go/agent"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImageProxyRetryAndIsolation(t *testing.T) {
	var session, key string
	count := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_dedup_health":
			if r.Header.Get("Authorization") != "" {
				t.Error("token leaked to health probe")
			}
			io.WriteString(w, `{"image_dedup":true}`)
			return
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"unrelated","max_model_len":8192},{"id":"mock","max_model_len":32768}]}`)
			return
		case "/v1/chat/completions":
		default:
			t.Error("unexpected path")
			w.WriteHeader(404)
			return
		}
		count++
		var p struct{ Messages []wireMessage }
		if e := json.NewDecoder(r.Body).Decode(&p); e != nil {
			t.Error(e)
			return
		}
		sid := r.Header.Get("X-SkyDive-Session-Id")
		if count == 1 {
			session = sid
		}
		if sid == "" || (count <= 3) != (sid == session) {
			t.Error("incorrect session")
		}
		parts := p.Messages[1].Content.([]any)
		image := parts[1].(map[string]any)["image_url"].(map[string]any)
		if count == 2 {
			if image["url"] != "cache://"+key {
				t.Error("missing cache hit")
			}
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"missing_keys":["`+key+`"]}`)
			return
		}
		if !strings.HasPrefix(image["url"].(string), "data:image/jpeg") || len(image["cache_key"].(string)) != 24 {
			t.Error("missing full image")
		}
		key = image["cache_key"].(string)
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	c, _ := New(srv.URL+"/v1", "mock", "test-token")
	if c.ContextLimit(t.Context()) != 32768 || !c.ImageDedup(t.Context()) {
		t.Fatal("negotiation")
	}
	s := agent.State{Media: agent.NewMediaCache(), Page: agent.Frame{JPEG: []byte{1, 2}}}
	for i := 0; i < 3; i++ {
		if i == 2 {
			s.Media = agent.NewMediaCache()
		}
		if err := c.Stream(t.Context(), s, func(string) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if count != 4 {
		t.Fatal(count)
	}
}
func TestProxyCleanup(t *testing.T) {
	calls := 0
	key := agent.NewMediaCache().ID
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/_dedup_session/"+key || r.Method != "DELETE" || r.Header.Get("X-SkyDive-Session-Id") != key || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("wrong cleanup request")
		}
		w.WriteHeader(204)
	}))
	defer srv.Close()
	c, _ := New(srv.URL+"/v1", "local", "test-token")
	g := &Gateway{FastModel: c, Reflector: c}
	g.ReleaseMedia(t.Context(), "../other")
	g.ReleaseMedia(t.Context(), key)
	if calls != 1 {
		t.Fatal(calls)
	}
}
