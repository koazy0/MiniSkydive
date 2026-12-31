// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiG-NJU/MiniSkydive llm/client.py. See NOTICE.

package model

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"miniskydive-go/agent"
)

type wireMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

func userMessage(p agent.Exchange, media *uploads) wireMessage {
	if len(p.Images) == 0 {
		return wireMessage{"user", p.Query}
	}
	parts := []any{map[string]string{"type": "text", "text": p.Query}}
	for _, img := range p.Images {
		url := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(img)
		parts = append(parts, map[string]any{"type": "image_url", "image_url": media.image(url)})
	}
	return wireMessage{"user", parts}
}

// SetDialect is for explicit gateway configuration, before the first request.
func (c *Client) SetDialect(dialect string) { c.dialect = strings.ToLower(strings.TrimSpace(dialect)) }
func (c *Client) payload(s agent.State, stream bool) ([]byte, error) {
	return c.build(s, stream, 0, "")
}

func (c *Client) build(s agent.State, fast bool, limit int, rescue string) ([]byte, error) {
	return c.encode(s, fast, limit, rescue, nil)
}
func (c *Client) encode(s agent.State, fast bool, limit int, rescue string, media *uploads) ([]byte, error) {
	if s.Current.Query == "" || s.System == "" {
		current := s.Current
		s = agent.BuildDefault(s, fast)
		if current.Query != "" {
			s.Current = current
		}
	}
	if c.protocol == Responses || c.protocol == Anthropic {
		media = nil
	}
	messages := []wireMessage{{"system", s.System}}
	for _, p := range s.Prefix {
		messages = append(messages, userMessage(p, media), wireMessage{"assistant", p.Reply})
	}
	last := userMessage(s.Current, media)
	if rescue != "" {
		if parts, ok := last.Content.([]any); ok {
			last.Content = append(parts, map[string]string{"type": "text", "text": rescue})
		} else {
			last.Content = s.Current.Query + "\n\n" + rescue
		}
	}
	messages = append(messages, last)
	maxTokens := c.fastMaxTokens
	if !fast {
		maxTokens = c.reflectMaxTokens
	}
	if limit > 0 {
		maxTokens = limit
	}
	if c.protocol == Responses || c.protocol == Anthropic {
		return c.encodeNative(messages, fast && limit == 0, maxTokens, (!fast || rescue != "") && limit != 1)
	}
	p := map[string]any{"model": c.model, "messages": messages, "stream": fast && limit == 0, "max_tokens": maxTokens}
	if (!fast || rescue != "") && limit != 1 {
		p["response_format"] = map[string]string{"type": "json_object"}
	}
	if fast && limit == 0 {
		p["stream_options"] = map[string]bool{"include_usage": true}
	}
	u, _ := url.Parse(c.endpoint)
	host := ""
	if u != nil {
		host = strings.ToLower(u.Hostname())
	}
	switch {
	case c.dialect == "kimi" || host == "api.kimi.com" || host == "api.kimi.ai" || host == "api.moonshot.cn" || host == "api.moonshot.ai":
		p["reasoning_effort"] = "low"
	case host == "api.deepseek.com":
		mode := "disabled"
		if !fast {
			mode = "enabled"
			p["reasoning_effort"] = "low"
		}
		p["thinking"] = map[string]string{"type": mode}
	case c.dialect == "openai" || c.dialect == "gemini" || host == "api.openai.com" || host == "generativelanguage.googleapis.com":
	default:
		kw := map[string]any{"enable_thinking": !fast}
		if !fast {
			kw["reasoning_effort"] = "low"
		}
		if c.dialect == "deepseek" {
			kw["thinking_mode"] = "chat"
			if !fast {
				kw["thinking_mode"] = "thinking"
			}
		} else if !fast {
			p["reasoning_effort"] = "low"
		}
		p["chat_template_kwargs"] = kw
	}
	b, err := json.Marshal(p)
	if len(b) > 64<<20 {
		return nil, errors.New("请求内容超过 64 MiB")
	}
	return b, err
}
