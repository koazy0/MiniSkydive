package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"miniskydive-go/agent"
)

func TestRescueKeepsUserImageAndRoleOrder(t *testing.T) {
	c, _ := New("http://localhost:4321/v1", "mock", "")
	c.SetDialect("deepseek")
	calls := 0
	c.http.Transport = transport(func(req *http.Request) (*http.Response, error) {
		calls++
		b, _ := io.ReadAll(req.Body)
		var decoded struct {
			Messages []wireMessage
			Max      int `json:"max_tokens"`
			Stream   bool
			Options  struct {
				Mode string `json:"thinking_mode"`
			} `json:"chat_template_kwargs"`
		}
		if json.Unmarshal(b, &decoded) != nil || decoded.Stream || len(decoded.Messages) != 2 || decoded.Messages[1].Role != "user" || !strings.Contains(string(b), "data:image/jpeg;base64") {
			t.Fatal("unexpected request")
		}
		reply := `{"choices":[{"finish_reason":"length","message":{"reasoning_content":"almost finished","content":""}}]}`
		if calls == 1 {
			if decoded.Max != 16384 || decoded.Options.Mode != "thinking" {
				t.Fatal(decoded.Max)
			}
		} else {
			if decoded.Max != 16384 || decoded.Options.Mode != "chat" || !strings.Contains(string(b), "almost finished") {
				t.Fatal("invalid rescue")
			}
			reply = `{"choices":[{"message":{"content":"{\"task_completed\":true,\"need_continue\":false,\"next_step\":\"\"}"}}]}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	d, e := c.Review(t.Context(), agent.State{Page: agent.Frame{JPEG: []byte{1}}})
	if e != nil || !d.Complete || calls != 2 {
		t.Fatal(e, d, calls)
	}
}

func TestDualPrefill(t *testing.T) {
	c, _ := New("http://localhost:4321/v1", "mock", "")
	c.SetDialect("deepseek")
	var mu sync.Mutex
	var modes []string
	c.http.Transport = transport(func(req *http.Request) (*http.Response, error) {
		var p map[string]any
		if json.NewDecoder(req.Body).Decode(&p) != nil || p["stream"] != false || p["max_tokens"] != float64(1) || p["response_format"] != nil || p["stream_options"] != nil {
			t.Error("unexpected prefill")
		}
		mu.Lock()
		modes = append(modes, p["chat_template_kwargs"].(map[string]any)["thinking_mode"].(string))
		mu.Unlock()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	if e := c.Prefill(context.Background(), agent.State{Current: agent.Exchange{Query: "[PREFILL]"}}); e != nil || len(modes) != 2 || modes[0] == modes[1] {
		t.Fatal(e, modes)
	}
}

func TestCleanupAliasesAndRejectAmbiguous(t *testing.T) {
	c, e := parseCleanup(`{"completed_items":"下载","remaining_tasks":["编译"]}`)
	if e != nil || !c.Keep || c.Resolved[0] != "下载" || c.Remaining[0] != "编译" {
		t.Fatal(c, e)
	}
	for _, bad := range []string{`{}`, `{"remaining_tasks":["编译"],"should_keep_watching":false}`, `{"active_watches":123}`} {
		if _, e := parseCleanup(bad); e == nil {
			t.Fatal(bad)
		}
	}
}
