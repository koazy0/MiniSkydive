// SPDX-License-Identifier: Apache-2.0
// Adapted from llm/client.py and agent/reflector.py. See NOTICE.
package model

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"

	"miniskydive-go/agent"
	"miniskydive-go/internal/prompts"
)

func (c *Client) reviewJSON(ctx context.Context, s agent.State, cleanup bool) (string, error) {
	var rescue string
	rescueLimit := min(512, c.reflectMaxTokens)
	for attempt := 0; attempt < 2; attempt++ {
		var body io.ReadCloser
		var err error
		if attempt == 0 {
			body, err = c.request(ctx, s, false)
		} else {
			body, err = c.call(ctx, s, true, rescueLimit, rescue, false)
		}
		if err != nil {
			return "", err
		}
		r, err := c.decodeReview(body)
		body.Close()
		if errors.Is(err, agent.ErrOutputLimit) {
			r = response{Choices: []choice{{Finish: "length"}}}
		} else if err != nil {
			return "", err
		}
		if len(r.Choices) != 1 {
			return "", errors.New("模型没有返回检查结果")
		}
		choice := r.Choices[0]
		text := strings.TrimSpace(choice.Message.Content)
		if choice.Finish == "length" {
			if attempt != 0 {
				return "", errors.New("模型复核时达到了输出上限。可以在高级设置里调高深度推理的上限。")
			}
			// A truncated object is never a valid confirmation. Keep the
			// configured review budget even if only reasoning was returned.
			rescueLimit = c.reflectMaxTokens
			if text != "" || (choice.Message.ReasoningContent == "" && choice.Message.Reasoning == "") {
				rescue = "The last response exceeded the output limit. Return only one concise complete JSON object in the requested schema. Omit commentary."
				continue
			}
		}
		if text == "" && attempt == 0 && (choice.Finish == "length" || choice.Finish == "stop" || choice.Finish == "") {
			excerpt := choice.Message.ReasoningContent
			if excerpt == "" {
				excerpt = choice.Message.Reasoning
			}
			rescue = prompts.Rescue(excerpt)
			if cleanup {
				rescue = strings.Replace(rescue, "task_completed, should_continue, next_action_plan.", "resolved_items, remaining_active_watches, should_keep_watching.", 1)
			}
			continue
		}
		if choice.Finish != "" && choice.Finish != "stop" {
			return "", errors.New("模型检查结果不完整")
		}
		start, end := strings.IndexByte(text, '{'), strings.LastIndexByte(text, '}')
		if start < 0 || end <= start {
			return "", errors.New("模型没有返回 JSON 对象")
		}
		return text[start : end+1], nil
	}
	return "", errors.New("模型未能恢复检查结果")
}

func (c *Client) CleanupWatches(ctx context.Context, s agent.State) (agent.Cleanup, error) {
	text, err := c.reviewJSON(ctx, s, true)
	if err != nil {
		return agent.Cleanup{}, err
	}
	return parseCleanup(text)
}

func parseCleanup(text string) (agent.Cleanup, error) {
	var obj map[string]json.RawMessage
	var out agent.Cleanup
	if err := json.Unmarshal([]byte(text), &obj); err != nil {
		return out, err
	}
	invalid := errors.New("监控清理结果格式错误，保留原任务")
	list := func(keys ...string) ([]string, error) {
		for _, k := range keys {
			b, ok := obj[k]
			if !ok {
				continue
			}
			var items []string
			if json.Unmarshal(b, &items) != nil {
				var single string
				if json.Unmarshal(b, &single) != nil {
					return nil, invalid
				}
				items = []string{single}
			}
			if len(items) > 32 || string(b) == "null" {
				return nil, invalid
			}
			result := []string{}
			for _, item := range items {
				if len(item) > 4096 {
					return nil, invalid
				}
				if v := strings.TrimSpace(item); v != "" {
					result = append(result, v)
				}
			}
			return result, nil
		}
		return nil, nil
	}
	var err error
	if out.Resolved, err = list("resolved_items", "completed_items"); err != nil {
		return out, err
	}
	if out.Remaining, err = list("remaining_active_watches", "remaining_tasks", "active_watches"); err != nil {
		return out, err
	}
	if out.Remaining == nil && out.Resolved == nil {
		return out, invalid
	}
	out.Keep = len(out.Remaining) > 0
	if b, ok := obj["should_keep_watching"]; ok {
		if string(b) == "null" || json.Unmarshal(b, &out.Keep) != nil || out.Keep != (len(out.Remaining) > 0) {
			return out, invalid
		}
	} else if b, ok := obj["task_completed"]; ok && len(out.Remaining) == 0 {
		var completed bool
		if json.Unmarshal(b, &completed) != nil {
			return out, invalid
		}
		out.Keep = !completed
	}
	return out, nil
}

func (g *Gateway) CleanupWatches(ctx context.Context, s agent.State) (agent.Cleanup, error) {
	if m, ok := g.Reflector.(agent.WatchCleaner); ok {
		return m.CleanupWatches(ctx, s)
	}
	return agent.Cleanup{}, errors.New("模型没有监控清理接口")
}

func (c *Client) warm(ctx context.Context, s agent.State, fast bool) error {
	if c.protocol == Responses || c.protocol == Anthropic {
		return nil
	}
	u, _ := url.Parse(c.endpoint)
	if u != nil && strings.EqualFold(u.Hostname(), "api.deepseek.com") {
		return nil
	}
	body, e := c.call(ctx, s, fast, 1, "", false)
	if e != nil {
		return e
	}
	defer body.Close()
	_, err := io.Copy(io.Discard, io.LimitReader(body, 256<<10))
	return err
}

func (c *Client) Prefill(ctx context.Context, s agent.State) error { return prefill(ctx, s, c, c) }
func (g *Gateway) Prefill(ctx context.Context, s agent.State) error {
	c, _ := g.FastModel.(*Client)
	r, _ := g.Reflector.(*Client)
	if c == nil || r == nil {
		return nil
	}
	return prefill(ctx, s, c, r)
}
func prefill(ctx context.Context, s agent.State, c, r *Client) error {
	if c == r && c.dialect != "deepseek" {
		return c.warm(ctx, s, true)
	}
	done := make(chan error, 1)
	go func() { done <- c.warm(ctx, s, true) }()
	return errors.Join(r.warm(ctx, s, false), <-done)
}
