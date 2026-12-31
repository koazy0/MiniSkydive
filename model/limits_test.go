// SPDX-License-Identifier: Apache-2.0
package model

import (
	"encoding/json"
	"errors"
	"io"
	"miniskydive-go/agent"
	"net/http"
	"strings"
	"testing"
)

func TestLimitsAcrossProtocols(t *testing.T) {
	for _, tc := range []struct {
		p                    Protocol
		field, event, review string
	}{
		{Chat, "max_tokens", `{"choices":[{"delta":{},"finish_reason":"length"}]}`, `{"choices":[{"message":{"content":"{}"},"finish_reason":"length"}]}`},
		{Responses, "max_output_tokens", `{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`, `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}`},
		{Anthropic, "max_tokens", `{"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`, `{"stop_reason":"max_tokens","content":[]}`},
	} {
		t.Run(string(tc.p), func(t *testing.T) {
			g, err := Connect(Options{BaseURL: "https://example.invalid/v1", Protocol: tc.p, Name: "fast", Reflect: "review", FastMaxTokens: 3001, ReflectMaxTokens: 9007})
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			g.FastModel.(*Client).http.Transport = transport(func(req *http.Request) (*http.Response, error) {
				calls++
				var p map[string]any
				if err := json.NewDecoder(req.Body).Decode(&p); err != nil {
					t.Fatal(err)
				}
				max, id, reply := float64(9007), "review", tc.review
				if calls == 1 {
					max, id, reply = 3001, "fast", "data: "+tc.event+"\n\n"
				}
				if p[tc.field] != max || p["model"] != id || p["stream"] != (calls == 1) {
					t.Fatalf("request %d %v %v %v", calls, p[tc.field], p["model"], p["stream"])
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
			})
			s := agent.State{System: "test", Current: agent.Exchange{Query: "test"}}
			if err := g.Stream(t.Context(), s, func(string) error { t.Fatal("unexpected content"); return nil }); !errors.Is(err, agent.ErrOutputLimit) {
				t.Fatal(err)
			}
			if _, err = g.Review(t.Context(), s); err == nil || !strings.Contains(err.Error(), "深度推理") || calls != 3 {
				t.Fatal("unbounded or failed retry", err, calls)
			}
		})
	}
}
