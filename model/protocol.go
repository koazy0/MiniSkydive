// SPDX-License-Identifier: Apache-2.0
package model

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"miniskydive-go/agent"
)

type Protocol string

const (
	Chat      Protocol = "chat_completions"
	Responses Protocol = "responses"
	Anthropic Protocol = "anthropic"
)

func (p Protocol) suffix() string {
	switch p {
	case Responses:
		return "/responses"
	case Anthropic:
		return "/messages"
	default:
		return "/chat/completions"
	}
}

func NormalizeTarget(proto Protocol, base string) (Protocol, string, error) {
	p := Protocol(strings.ToLower(strings.TrimSpace(string(proto))))
	switch p {
	case "", "openai", "chat", "completions", Chat:
		p = Chat
	case "messages", "anthropic_messages", Anthropic:
		p = Anthropic
	case Responses:
	default:
		return "", "", errors.New("不支持的接口协议")
	}
	u, e := url.Parse(strings.TrimSpace(base))
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.RawPath != "" {
		return "", "", errors.New("请填写有效的 HTTP 或 HTTPS 服务地址，不含密钥或查询参数")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	for _, candidate := range []Protocol{Chat, Responses, Anthropic} {
		if strings.HasSuffix(u.Path, candidate.suffix()) {
			if candidate != p {
				return "", "", errors.New("服务地址与所选接口不一致")
			}
			u.Path = strings.TrimSuffix(u.Path, p.suffix())
			return p, u.String(), nil
		}
	}
	return p, u.String(), nil
}

func (c *Client) headers(req *http.Request) {
	if c.protocol == Anthropic {
		req.Header.Set("anthropic-version", "2023-06-01")
		if c.token != "" {
			req.Header.Set("x-api-key", c.token)
		}
	} else if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
}

// Translate only at the transport boundary. History, prompts and the action
// parser are shared. Never interpret reasoning/tool output as GUI commands.
func (c *Client) encodeNative(msgs []wireMessage, stream bool, maxTokens int, review bool) ([]byte, error) {
	responses := c.protocol == Responses
	for i := 1; i < len(msgs); i++ {
		blocks, ok := msgs[i].Content.([]any)
		if !ok {
			continue
		}
		for j, block := range blocks {
			switch b := block.(type) {
			case map[string]string:
				if responses {
					b["type"] = "input_text"
				}
			case map[string]any:
				img, ok := b["image_url"].(map[string]string)
				if !ok || !strings.HasPrefix(img["url"], "data:image/jpeg;base64,") {
					return nil, errors.New("无效的截图数据")
				}
				if responses {
					blocks[j] = map[string]string{"type": "input_image", "image_url": img["url"], "detail": "auto"}
				} else {
					blocks[j] = map[string]any{"type": "image", "source": map[string]string{"type": "base64", "media_type": "image/jpeg", "data": strings.TrimPrefix(img["url"], "data:image/jpeg;base64,")}}
				}
			}
		}
	}
	data := map[string]any{"model": c.model, "stream": stream}
	if responses {
		data["instructions"] = msgs[0].Content
		data["input"] = msgs[1:]
		data["store"] = false
		data["max_output_tokens"] = maxTokens
		if review {
			data["text"] = map[string]any{"format": map[string]string{"type": "json_object"}}
		}
	} else {
		data["system"] = msgs[0].Content
		data["messages"] = msgs[1:]
		data["max_tokens"] = maxTokens
	}
	return json.Marshal(data)
}

type responseStatus struct {
	Status            string `json:"status"`
	IncompleteDetails struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
}

func (c *Client) streamText(body io.Reader, yield func(string) error) error {
	if c.protocol != Responses && c.protocol != Anthropic {
		return readStream(body, yield)
	}
	scanner := bufio.NewScanner(io.LimitReader(body, 4<<20))
	scanner.Buffer(make([]byte, 4096), 2<<20)
	var stopped bool
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		var ev struct {
			Type     string
			Delta    json.RawMessage
			Response responseStatus
			Block    struct {
				Type string
				Text string
			} `json:"content_block"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			return errors.New("无法解析模型事件")
		}
		var piece string
		switch ev.Type {
		case "error", "response.failed":
			return errors.New(problem([]byte(data), c.protocol))
		case "response.incomplete":
			if ev.Response.IncompleteDetails.Reason == "max_output_tokens" {
				return agent.ErrOutputLimit
			}
			return errors.New("模型没有返回完整回复")
		case "response.refusal.delta":
			return errors.New("模型拒绝请求或输出不完整")
		}
		if c.protocol == Responses {
			switch ev.Type {
			case "response.output_text.delta":
				if json.Unmarshal(ev.Delta, &piece) != nil {
					return errors.New("无效的 Responses 文本分片")
				}
			case "response.completed":
				if ev.Response.Status != "" && ev.Response.Status != "completed" {
					return errors.New("Responses 输出未完成")
				}
				return nil
			}
		} else {
			var d struct {
				Type, Text string
				Reason     string `json:"stop_reason"`
			}
			if len(ev.Delta) > 0 && json.Unmarshal(ev.Delta, &d) != nil {
				return errors.New("无效的 Messages 分片")
			}
			switch ev.Type {
			case "content_block_start":
				if ev.Block.Type == "text" {
					piece = ev.Block.Text
				}
			case "content_block_delta":
				if d.Type == "text_delta" {
					piece = d.Text
				}
			case "message_delta":
				if d.Reason == "max_tokens" {
					return agent.ErrOutputLimit
				}
				if d.Reason != "" && d.Reason != "end_turn" && d.Reason != "stop_sequence" {
					return errors.New("Messages 输出未完成")
				}
				stopped = d.Reason != ""
			case "message_stop":
				if !stopped {
					return io.ErrUnexpectedEOF
				}
				return nil
			}
		}
		if piece != "" {
			if err := yield(piece); err != nil {
				return err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}

func (c *Client) decodeReview(body io.Reader) (response, error) {
	var r response
	d := json.NewDecoder(io.LimitReader(body, 2<<20))
	if c.protocol != Responses && c.protocol != Anthropic {
		err := d.Decode(&r)
		return r, err
	}
	type block struct{ Type, Text string }
	var in struct {
		responseStatus
		StopReason string `json:"stop_reason"`
		Output     []struct {
			Type, Role string
			Content    []block
		}
		Content []block
	}
	if err := d.Decode(&in); err != nil {
		return r, errors.New("无法读取复核响应")
	}
	var answer strings.Builder
	if c.protocol == Responses {
		if in.Status == "incomplete" && in.IncompleteDetails.Reason == "max_output_tokens" {
			return r, agent.ErrOutputLimit
		}
		if in.Status != "completed" {
			return r, errors.New("Responses 复核未完成")
		}
		for _, item := range in.Output {
			if item.Type != "message" || item.Role != "assistant" {
				continue
			}
			for _, part := range item.Content {
				if part.Type == "refusal" {
					return r, errors.New("模型拒绝复核")
				}
				if part.Type == "output_text" {
					answer.WriteString(part.Text)
				}
			}
		}
	} else {
		if in.StopReason == "max_tokens" {
			return r, agent.ErrOutputLimit
		}
		if in.StopReason != "end_turn" && in.StopReason != "stop_sequence" {
			return r, errors.New("Messages 复核未完成")
		}
		for _, part := range in.Content {
			if part.Type == "text" {
				answer.WriteString(part.Text)
			}
		}
	}
	r.Choices = []choice{{Message: message{Content: answer.String()}, Finish: "stop"}}
	return r, nil
}

// Probe exercises both paths without sending a page, screen or user history.
func (g *Gateway) Probe(ctx context.Context) error {
	s := agent.State{System: "This is a connectivity check. Respond with the requested literal text.", Current: agent.Exchange{Query: "Reply with OK."}}
	var got bool
	if g == nil || g.FastModel == nil || g.Reflector == nil {
		return errors.New("模型未配置")
	}
	if e := g.FastModel.Stream(ctx, s, func(chunk string) error {
		if strings.TrimSpace(chunk) != "" {
			got = true
		}
		return nil
	}); e != nil {
		return fmt.Errorf("流式请求失败 · %w", e)
	}
	if !got {
		return errors.New("流式请求未返回文本")
	}
	s.Current.Query = `Reply only with this JSON object: {"task_completed":true,"should_continue":false,"next_action_plan":""}`
	if _, err := g.Reflector.Review(ctx, s); err != nil {
		return fmt.Errorf("JSON 复核失败 · %w", err)
	}
	return nil
}
