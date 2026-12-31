//go:build windows

package assistant

import (
	"bytes"
	"encoding/json"
	"io"
	"miniskydive-go/internal/modelconfig"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditAndReopen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "profile", "config.yaml")
	t.Setenv("MINISKYDIVE_CONFIG", p)
	t.Setenv("MINISKYDIVE_BASE_URL", "")
	t.Setenv("MINISKYDIVE_MODEL", "")
	t.Setenv("MINISKYDIVE_REALTIME_DESKTOP", "")
	s := WithWindow(func(Update) {}, nil)
	if v := s.ModelSettings(); v.FastMaxTokens != 4096 || v.ReflectMaxTokens != 16384 {
		t.Fatal("missing token defaults")
	}
	const secret = "only-test-credential"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer "+secret || r.URL.Path != "/v1/responses" || bytes.Contains(b, []byte("input_image")) {
			t.Error("wrong credentials, path, or content")
		}
		if bytes.Contains(b, []byte(`"stream":true`)) {
			io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"OK\"}\n\ndata: {\"type\":\"response.completed\"}\n\n")
		} else {
			io.WriteString(w, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"task_completed\":true,\"should_continue\":false,\"next_action_plan\":\"\"}"}]}]}`)
		}
	}))
	defer server.Close()
	in := ModelEdit{Protocol: "responses", BaseURL: server.URL + "/v1", Name: "fast", Reflect: "review", Secret: secret}
	in.FastMaxTokens, in.ReflectMaxTokens = 3584, 9876
	if _, err := s.CheckModel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("probe persisted settings")
	}
	if _, err := s.SaveModel(in); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveModel(in); err == nil {
		t.Fatal("stale edit")
	}
	buf, _ := os.ReadFile(p)
	if bytes.Contains(buf, []byte(secret)) || !bytes.Contains(buf, []byte("api_key_dpapi")) {
		t.Fatal("plaintext or missing key")
	}
	other := WithWindow(func(Update) {}, nil)
	v := other.ModelSettings()
	if v.FastMaxTokens != 3584 || v.ReflectMaxTokens != 9876 {
		t.Fatal("lost token limits after restart")
	}
	in.FastMaxTokens, in.ReflectMaxTokens = 0, 0
	encoded, _ := json.Marshal(v)
	if v.Problem != "" || !v.HasKey || other.ModelName() != "fast / review" || bytes.Contains(encoded, []byte(secret)) {
		t.Fatal("profile reload", v.Problem)
	}
	in.Secret = ""
	if _, err := other.CheckModel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	in.BaseURL = "https://different.invalid/v1"
	if _, err := other.SaveModel(in); err == nil {
		t.Fatal("key reuse")
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(buf), server.URL, "https://different.invalid", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, e := modelconfig.Load(p); e == nil {
		t.Fatal("tampered address")
	}
	in.ClearKey = true
	if _, err := other.SaveModel(in); err != nil {
		t.Fatal(err)
	}
	clean, e := modelconfig.Load(p)
	if clean.FastMaxTokens != 3584 || clean.ReflectMaxTokens != 9876 {
		t.Fatal("changing endpoint reset output limits")
	}
	if e != nil || clean.Key != "" {
		t.Fatal("key clearing", e)
	}
}
