// SPDX-License-Identifier: Apache-2.0
package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"miniskydive-go/agent"
)

// CheckConnection sends a single text-only request. No screenshots, history,
// tools or automatic retries. Stop after the first visible text arrives.
func (g *Gateway) CheckConnection(ctx context.Context) error {
	if g == nil || g.FastModel == nil {
		return errors.New("请先选择模型。")
	}
	state := agent.State{System: "Respond with only the requested word.", Current: agent.Exchange{Query: "Reply with OK."}}
	received := errors.New("stream received")
	err := g.FastModel.Stream(ctx, state, func(text string) error {
		if strings.TrimSpace(text) != "" {
			return received
		}
		return nil
	})
	if errors.Is(err, received) {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	return errors.New("已连上服务，但模型没返回文字。请检查模型名称和接口协议。")
}

// Gateway errors sometimes echo full request bodies, user text and credentials.
// Map known fields to local messages, never render arbitrary upstream strings.
func requestFailure(res *http.Response, proto Protocol) error {
	code := res.StatusCode
	switch code {
	case 401, 403:
		return fmt.Errorf("HTTP %d · 请检查 API Key 和模型使用权限。", code)
	case 404, 405:
		return fmt.Errorf("HTTP %d · 找不到这个接口，请检查服务地址、协议和模型名称。", code)
	case 408, 504:
		return fmt.Errorf("HTTP %d · 模型回复超时，请稍后再试。", code)
	case 413:
		return errors.New("HTTP 413 · 发送的内容太大，请关闭截图或新建对话。")
	case 429:
		return errors.New("HTTP 429 · 请求过多或额度不足，请稍后重试。")
	case 400, 422:
		// A slow error body must not hold up cancellation.
		b, _ := io.ReadAll(io.LimitReader(res.Body, 8192))
		return fmt.Errorf("HTTP %d · %s", code, problem(b, proto))
	}
	if code >= 500 {
		return fmt.Errorf("HTTP %d · 模型服务暂时不可用，请稍后重试。", code)
	}
	return fmt.Errorf("HTTP %d · 模型请求未成功，请检查接口设置。", code)
}

func problem(raw []byte, proto Protocol) string {
	var obj struct {
		Error                  json.RawMessage
		Message, Detail, Param string
	}
	_ = json.Unmarshal(raw, &obj)
	hint := strings.ToLower(obj.Message + " " + obj.Detail + " " + obj.Param + " " + string(obj.Error))
	if strings.TrimSpace(hint) == "" {
		hint = strings.ToLower(string(raw))
	}
	has := func(words ...string) bool {
		for _, s := range words {
			if strings.Contains(hint, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("context_length", "maximum context", "too many tokens", "context window", "上下文长度"):
		return "上下文太长了，请新建对话或关闭截图。"
	case has("image", "vision", "multimodal", "图片", "图像"):
		return "服务未接受图片，请关闭截图或换用支持图片的模型。"
	case has("model_not_found", "unknown model", "unsupported model", "model does not exist", "模型不存在", "模型不支持"):
		return "服务不支持这个模型，请检查模型 ID 和权限。"
	case has("json_object", "response_format", "text.format"):
		return "服务不支持当前 JSON 输出格式，请检查接口协议。"
	case has("max_output_tokens", "max_tokens", "max_completion_tokens"):
		return "服务不接受当前输出长度设置。"
	case has("balance", "quota", "余额", "额度"):
		return "模型服务的额度不足。"
	case has("stream_options", "streaming is not supported", "不支持流式"):
		return "服务不支持当前流式请求参数。"
	}
	if proto == Responses {
		return "服务拒绝了 Responses 请求。可在模型设置中选择 OpenAI Chat Completions 重试。"
	}
	return "服务拒绝了请求，请检查接口协议、服务地址和模型 ID。"
}
