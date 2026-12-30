package model

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"miniskydive-go/agent"
)

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestChatStreamingAndReview(t *testing.T) {
	c, err := New("http://localhost:8080/v1/", "sample", "token-for-test")
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = transport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/v1/chat/completions" || req.Header.Get("Authorization") != "Bearer token-for-test" {
			t.Fatal("request shape")
		}
		var payload struct {
			Stream   bool
			Messages []message
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Messages) != 2 || strings.Contains(payload.Messages[1].Content, "local-only") {
			t.Fatal("leaked revision")
		}
		body := ""
		if payload.Stream {
			for _, chunk := range []string{"cli", "ck 1\n", "done"} {
				raw, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": message{Content: chunk}}}})
				body += fmt.Sprintf("data: %s\n\n", raw)
			}
			body += "data: [DONE]\n\n"
		} else {
			raw, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": message{Content: `{"task_completed":true,"should_continue":false,"next_action_plan":""}`}}}})
			body = string(raw)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	state := agent.State{Page: agent.Frame{Revision: "local-only"}}
	var got strings.Builder
	err = c.Stream(t.Context(), state, func(chunk string) error { got.WriteString(chunk); return nil })
	if err != nil || got.String() != "click 1\ndone" {
		t.Fatal(err, got.String())
	}
	decision, err := c.Review(t.Context(), state)
	if err != nil || !decision.Complete || decision.Continue || decision.Plan != "" {
		t.Fatal(decision, err)
	}
}

func TestTruncatedStream(t *testing.T) {
	c, _ := New("https://example.org/v1", "demo", "")
	c.http.Transport = transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"click 1\"}}]}\n\n"))}, nil
	})
	var d agent.Decoder
	err := c.Stream(context.Background(), agent.State{}, func(chunk string) error {
		return d.Feed(chunk, func(agent.Action) error { t.Fatal("partial stream executed"); return nil })
	})
	if err != io.ErrUnexpectedEOF {
		t.Fatal(err)
	}
}
