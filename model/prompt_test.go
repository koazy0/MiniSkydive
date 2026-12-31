package model

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"miniskydive-go/agent"
)

func TestModesShareExactPrefixAndImages(t *testing.T) {
	client, _ := New("https://example.invalid/v1", "mock", "")
	client.SetDialect("vllm")
	s := agent.State{Page: agent.Frame{JPEG: []byte("image"), Revision: "local-only"}, Prefix: []agent.Exchange{{Query: "fast", Reply: "noop"}}}
	var old []json.RawMessage
	for _, stream := range []bool{true, false} {
		b, err := client.payload(s, stream)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(b, []byte("data:image/jpeg;base64,")) || bytes.Contains(b, []byte("local-only")) {
			t.Fatal("image or privacy")
		}
		var data struct {
			Messages []json.RawMessage
			Max      int `json:"max_tokens"`
			Options  struct {
				Thinking bool `json:"enable_thinking"`
			} `json:"chat_template_kwargs"`
		}
		if json.Unmarshal(b, &data) != nil || len(data.Messages) != 4 || data.Options.Thinking == stream {
			t.Fatal("payload")
		}
		if stream {
			old = data.Messages
			if data.Max != 4096 {
				t.Fatal(data.Max)
			}
		} else {
			for i := range 3 {
				if !bytes.Equal(old[i], data.Messages[i]) {
					t.Fatal("unstable prefix")
				}
			}
			if data.Max != 16384 {
				t.Fatal(data.Max)
			}
		}
	}
}

func TestRejectIncompleteAndConflictingReviews(t *testing.T) {
	c, _ := New("http://localhost:8888", "test", "")
	for _, answer := range []string{`{"task_completed":true}`, `{"task_completed":true,"should_continue":true,"next_action_plan":""}`, `{"task_completed":false,"should_continue":true,"next_action_plan":"","extra":1}`} {
		c.http.Transport = transport(func(*http.Request) (*http.Response, error) {
			b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": message{Content: answer}}}})
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
		})
		if _, err := c.Review(context.Background(), agent.State{}); err == nil {
			t.Fatal(answer)
		}
	}
}
