//go:build integration

package cdplab

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Run the same restricted local browser scenario against the two non-Chat
// transports. No production URL or credential is used by these tests.
func TestNativeProtocolBrowser(t *testing.T) {
	for _, protocol := range []string{"responses", "anthropic"} {
		t.Run(protocol, func(t *testing.T) {
			var count atomic.Int32
			mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Model, Instructions, System string
					Stream                      bool
					Messages, Input             []struct{ Content string }
				}
				reject := func() { http.Error(w, "unexpected test request", 422) }
				if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "cdp-fixture" {
					reject()
					return
				}
				messages := body.Messages
				if protocol == "responses" {
					if r.URL.Path != "/v1/responses" || body.Instructions == "" {
						reject()
						return
					}
					messages = body.Input
				} else if r.URL.Path != "/v1/messages" || body.System == "" {
					reject()
					return
				}
				if len(messages) == 0 {
					reject()
					return
				}
				last := messages[len(messages)-1].Content
				i := int(count.Add(1)) - 1
				expected := []string{heading + "尚未填写", heading + "已填写标题", heading + "已选择紧急", saved, saved}
				if i >= len(expected) || !strings.Contains(last, expected[i]) || strings.Contains(last, "private-") {
					reject()
					return
				}
				if !body.Stream {
					if i != 4 || !strings.Contains(last, "LOW_THINK_REFLECT") {
						reject()
						return
					}
					msg, _ := json.Marshal(`{"task_completed":true,"should_continue":false,"next_action_plan":"say \"已核对本机测试工单\""}`)
					if protocol == "responses" {
						fmt.Fprintf(w, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%s}]}]}`, msg)
					} else {
						fmt.Fprintf(w, `{"stop_reason":"end_turn","content":[{"type":"text","text":%s}]}`, msg)
					}
					return
				}
				if i >= len(commands) {
					reject()
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				cmd := commands[i] + "\n"
				for _, s := range []string{cmd[:2], cmd[2:]} {
					b, _ := json.Marshal(s)
					if protocol == "responses" {
						fmt.Fprintf(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":%s}\n\n", b)
					} else {
						fmt.Fprintf(w, "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":%s}}\n\n", b)
					}
					w.(http.Flusher).Flush()
				}
				if protocol == "responses" {
					io.WriteString(w, "data: {\"type\":\"response.completed\"}\n\n")
				} else {
					io.WriteString(w, "data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n")
				}
			}))
			defer mock.Close()
			p := filepath.Join(t.TempDir(), "config.yaml")
			data := fmt.Sprintf("model:\n  protocol: %s\n  name: cdp-fixture\n  base_url: %s/v1\n", protocol, mock.URL)
			if err := os.WriteFile(p, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("MINISKYDIVE_CONFIG", p)
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			lab, err := Start(ctx, false)
			if err != nil {
				t.Fatal(err)
			}
			defer lab.Close()
			var log strings.Builder
			if err = lab.VerifyModel(ctx, &log); err != nil || count.Load() != 5 {
				t.Fatal(err, count.Load(), log.String())
			}
		})
	}
}
