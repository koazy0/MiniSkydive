package model

import (
	"encoding/json"
	"fmt"
	"io"
	"miniskydive-go/agent"
	"net/http"
	"strings"
	"testing"
)

const finished = `{"task_completed":true,"should_continue":false,"next_action_plan":""}`

func TestThreeTransports(t *testing.T) {
	for _, p := range []Protocol{Chat, Responses, Anthropic} {
		t.Run(string(p), func(t *testing.T) {
			g, err := Connect(Options{BaseURL: "https://example.invalid/proxy/v1" + p.suffix(), Protocol: p, Name: "fast", Reflect: "review", Dialect: "openai", Key: "test-only"})
			if err != nil {
				t.Fatal(err)
			}
			fast := g.FastModel.(*Client)
			requests := 0
			fast.http.Transport = transport(func(req *http.Request) (*http.Response, error) {
				requests++
				if req.URL.Path != "/proxy/v1"+p.suffix() || req.Method != "POST" {
					t.Fatalf("bad route %s", req.URL.Path)
				}
				if p == Anthropic {
					if req.Header.Get("x-api-key") != "test-only" || req.Header.Get("anthropic-version") == "" || req.Header.Get("Authorization") != "" {
						t.Fatal("bad Messages auth")
					}
				} else if req.Header.Get("Authorization") != "Bearer test-only" || req.Header.Get("x-api-key") != "" {
					t.Fatal("bad OpenAI auth")
				}
				b, _ := io.ReadAll(req.Body)
				var obj map[string]any
				if json.Unmarshal(b, &obj) != nil {
					t.Fatal("invalid JSON")
				}
				if obj["stream"] == true && obj["model"] != "fast" || obj["stream"] == false && obj["model"] != "review" {
					t.Fatal("wrong model")
				}
				if !strings.Contains(string(b), "AQID") || !strings.Contains(string(b), "past") || strings.Contains(string(b), "test-only") {
					t.Fatal("media, history or secret handling")
				}
				var stream, review string
				switch p {
				case Chat:
					if obj["messages"] == nil || obj["input"] != nil || !strings.Contains(string(b), "image_url") {
						t.Fatal("chat")
					}
					stream = "data: {\"choices\":[{\"delta\":{\"content\":\"click 1\"}}]}\n\ndata: [DONE]\n\n"
					review = fmt.Sprintf(`{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, finished)
				case Responses:
					if obj["instructions"] != "system" || obj["input"] == nil || obj["store"] != false || obj["messages"] != nil || obj["max_output_tokens"] == nil || !strings.Contains(string(b), "input_image") || !strings.Contains(string(b), `"detail":"auto"`) || obj["stream"] == false && obj["text"] == nil {
						t.Fatal("responses")
					}
					stream = `event: response.reasoning_summary_text.delta
data: {"type":"response.reasoning_summary_text.delta","delta":"ignored"}

data: {"type":"response.output_text.delta","delta":"click "}

data: {"type":"response.output_text.delta","delta":"1"}

data: {"type":"response.completed","response":{"status":"completed"}}

`
					review = fmt.Sprintf(`{"status":"completed","output":[{"type":"reasoning"},{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}]}`, finished)
				case Anthropic:
					if obj["system"] != "system" || len(obj["messages"].([]any)) != 3 || obj["response_format"] != nil || !strings.Contains(string(b), "image/jpeg") {
						t.Fatal("messages")
					}
					stream = `data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"ignored"}}

data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"click 1"}}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}

data: {"type":"message_stop"}

`
					review = fmt.Sprintf(`{"stop_reason":"end_turn","content":[{"type":"thinking"},{"type":"text","text":%q}]}`, finished)
				}
				body := review
				if obj["stream"] == true {
					body = stream
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			s := agent.State{System: "system", Prefix: []agent.Exchange{{Query: "past", Reply: "ok"}}, Current: agent.Exchange{Query: "current", Images: [][]byte{{1, 2, 3}}}}
			var out string
			if err = g.Stream(t.Context(), s, func(v string) error { out += v; return nil }); err != nil || out != "click 1" {
				t.Fatal(out, err)
			}
			if d, e := g.Review(t.Context(), s); e != nil || !d.Complete || requests != 2 {
				t.Fatal(d, e, requests)
			}
			if p != Chat && (g.ImageDedup(t.Context()) || g.ContextLimit(t.Context()) != 0) {
				t.Fatal("custom probes on native APIs")
			}
		})
	}
}

func TestProtocolFailures(t *testing.T) {
	for _, p := range []Protocol{Responses, Anthropic} {
		c := &Client{protocol: p}
		for _, data := range []string{`{"type":"error"}`, `{"type":"response.incomplete"}`, `{"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`, `{"type":"content_block_stop"}`} {
			if c.streamText(strings.NewReader("data: "+data+"\n"), func(string) error { return nil }) == nil {
				t.Fatal(p, data)
			}
		}
		if _, err := c.decodeReview(strings.NewReader(`{"status":"incomplete","stop_reason":"max_tokens"}`)); err == nil {
			t.Fatal("accepted truncated output")
		}
	}
	if _, _, err := NormalizeTarget(Anthropic, "https://host/v1/responses"); err == nil {
		t.Fatal("accepted mixed protocol")
	}
	if _, _, err := NormalizeTarget("unknown", "https://host/v1"); err == nil {
		t.Fatal("accepted unknown protocol")
	}
}
