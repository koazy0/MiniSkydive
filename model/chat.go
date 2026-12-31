// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiG-NJU/MiniSkydive llm/client.py. See NOTICE.

// Package model provides streaming and review clients for three HTTP protocols.
// It is provider-agnostic and only uses an explicitly supplied endpoint.
package model

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"miniskydive-go/agent"
)

type Client struct {
	fastMaxTokens, reflectMaxTokens int
	protocol                        Protocol
	endpoint, host, model, token    string
	http                            *http.Client
	dialect                         string
}

// Host is shown to the user before sending any page content.
func (c *Client) Host() string { return c.host }

func New(base, name, token string) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(name) == "" {
		return nil, errors.New("请配置模型名称和内网模型地址，例如 https://llm.example.internal/v1")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/chat/completions"
	return &Client{fastMaxTokens: DefaultFastMaxTokens, reflectMaxTokens: DefaultReflectMaxTokens,
		endpoint: u.String(), host: u.Scheme + "://" + u.Host, model: strings.TrimSpace(name), token: token,
		http: &http.Client{Timeout: 3 * time.Minute, Transport: &http.Transport{Proxy: nil, ResponseHeaderTimeout: 150 * time.Second, IdleConnTimeout: 30 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type message struct {
	Role             string `json:"role"`
	Content          string `json:"content"`
	ReasoningContent string `json:"reasoning_content,omitempty"`
	Reasoning        string `json:"reasoning,omitempty"`
}

type response struct {
	Choices []choice        `json:"choices"`
	Error   json.RawMessage `json:"error"`
}
type choice struct {
	Delta   message `json:"delta"`
	Message message `json:"message"`
	Finish  string  `json:"finish_reason"`
}

func (c *Client) request(ctx context.Context, state agent.State, stream bool) (io.ReadCloser, error) {
	return c.call(ctx, state, stream, 0, "", false)
}
func (c *Client) call(ctx context.Context, state agent.State, fast bool, limit int, rescue string, retried bool) (io.ReadCloser, error) {
	if c.protocol == Responses || c.protocol == Anthropic {
		state.Media = nil
	}
	media := &uploads{cache: state.Media}
	payload, err := c.encode(state, fast, limit, rescue, media)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if state.Media != nil {
		req.Header.Set("X-SkyDive-Session-Id", state.Media.ID)
	}
	c.headers(req)
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("等了 150 秒，模型服务还没响应。请稍后再试。")
		}
		return nil, errors.New("连不上模型服务，请检查服务地址和网络。")
	}
	if state.Media != nil && res.StatusCode == http.StatusConflict && !retried {
		var miss struct {
			Keys []string `json:"missing_keys"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&miss)
		res.Body.Close()
		state.Media.Forget(miss.Keys)
		return c.call(ctx, state, fast, limit, rescue, true)
	}
	if res.StatusCode != http.StatusOK {
		defer res.Body.Close()
		stop := time.AfterFunc(2*time.Second, func() { _ = res.Body.Close() })
		defer stop.Stop()
		return nil, requestFailure(res, c.protocol)
	}
	if state.Media != nil {
		state.Media.Record(media.keys)
	}
	return res.Body, nil
}

func (c *Client) Stream(ctx context.Context, s agent.State, yield func(string) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	body, err := c.request(ctx, s, true)
	if err != nil {
		return err
	}
	// Continue draining SSE while the user considers a confirmation. Backpressure
	// is bounded and cancellation always joins the producer.
	deltas := make(chan string, 32)
	result := make(chan error, 1)
	go func() {
		err := c.streamText(body, func(chunk string) error {
			select {
			case deltas <- chunk:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		body.Close()
		result <- err
		close(deltas)
	}()
	for chunk := range deltas {
		if ctx.Err() != nil {
			<-result
			return ctx.Err()
		}
		if err := yield(chunk); err != nil {
			cancel()
			<-result
			return err
		}
	}
	return <-result
}

func readStream(body io.Reader, yield func(string) error) error {
	scanner := bufio.NewScanner(io.LimitReader(body, 2<<20))
	scanner.Buffer(make([]byte, 4096), 256<<10)
	stopped := false
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			return nil
		}
		var event response
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return errors.New("模型流格式错误")
		}
		if len(event.Error) != 0 && string(event.Error) != "null" {
			return errors.New(problem(event.Error, Chat))
		}
		if len(event.Choices) == 0 {
			continue
		}
		part := event.Choices[0]
		if part.Finish == "length" {
			return agent.ErrOutputLimit
		}
		if part.Finish != "" && part.Finish != "stop" {
			return fmt.Errorf("流式输出未完成: %s", part.Finish)
		}
		if part.Delta.Content != "" {
			if err := yield(part.Delta.Content); err != nil {
				return err
			}
		}
		if part.Finish == "stop" {
			stopped = true
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if !stopped {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func (c *Client) Review(ctx context.Context, s agent.State) (agent.Decision, error) {
	var d agent.Decision
	text, err := c.reviewJSON(ctx, s, false)
	if err != nil {
		return d, err
	}
	var raw struct {
		Need     *bool   `json:"need_continue"`
		Next     *string `json:"next_step"`
		Complete *bool   `json:"task_completed"`
		Continue *bool   `json:"should_continue"`
		Plan     *string `json:"next_action_plan"`
	}
	decode := json.NewDecoder(strings.NewReader(text))
	decode.DisallowUnknownFields()
	err = decode.Decode(&raw)
	if raw.Continue == nil {
		raw.Continue = raw.Need
	} else if raw.Need != nil {
		return d, errors.New("重复的继续标志")
	}
	if raw.Plan == nil {
		raw.Plan = raw.Next
	} else if raw.Next != nil {
		return d, errors.New("重复的计划字段")
	}
	if err != nil || raw.Complete == nil || raw.Continue == nil || raw.Plan == nil || decode.Decode(&struct{}{}) != io.EOF {
		return d, errors.New("无法解析模型的 JSON 检查结果")
	}
	d.Raw = text
	d.Complete = *raw.Complete
	d.Continue = *raw.Continue
	d.Plan = *raw.Plan
	if d.Complete && d.Continue {
		return agent.Decision{}, errors.New("复核结果同时要求完成与继续")
	}
	if len(d.Answer) > 4096 || len(d.Plan) > 2048 {
		return d, errors.New("模型检查结果过长")
	}
	return d, nil
}
