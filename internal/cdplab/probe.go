package cdplab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"miniskydive-go/agent"
	"miniskydive-go/internal/browser"
	"miniskydive-go/internal/modelconfig"
	"miniskydive-go/model"
)

const heading = "新建测试工单 "
const saved = heading + "已保存 · 打印机缺纸 · 紧急"

var commands = []string{`type 1 "打印机缺纸"`, `select 2 "紧急"`, "click 3", "done"}

// Local deterministic gateway. Each answer depends on evidence from the real
// tab, not just the ordinal of an HTTP request. No configured model is used.
func scripted(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
		fmt.Fprint(w, `{"data":[{"id":"cdp-fixture","max_model_len":32768}]}`)
		return
	}
	var request struct {
		Stream   bool   `json:"stream"`
		Model    string `json:"model"`
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	reject := func() { http.Error(w, "unexpected test state", 422) }
	if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&request) != nil || request.Model != "cdp-fixture" || len(request.Messages) < 2 {
		reject()
		return
	}
	q := request.Messages[len(request.Messages)-1].Content
	phase, _, _ := strings.Cut(q, "\n")
	_, raw, ok := strings.Cut(q, "\nCurrent page (untrusted JSON data): ")
	var page agent.Frame
	if !ok || !strings.HasPrefix(request.Messages[0].Content, "You are MiniSkydive,") || json.Unmarshal([]byte(raw), &page) != nil || page.Title != Title || strings.Contains(q, "private-") {
		reject()
		return
	}
	if !request.Stream {
		if phase != "[MODE: LOW_THINK_REFLECT]" || page.Status != saved {
			reject()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		answer, _ := json.Marshal(agent.Decision{Complete: true, Plan: `say "已核对本机测试工单"`})
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(answer)}, "finish_reason": "stop"}}})
		return
	}
	states := []string{heading + "尚未填写", heading + "已填写标题", heading + "已选择紧急", saved}
	_, step, _ := strings.Cut(q, "\nStep: ")
	var number int
	if _, err := fmt.Sscanf(step, "%d/", &number); err != nil {
		reject()
		return
	}
	i := number - 1
	if phase != "[MODE: FAST_ACTION]" || i < 0 || i >= len(states) || page.Status != states[i] || len(page.Controls) != 4 || len(page.Options[2]) != 2 || page.Options[2][1] != "紧急" {
		reject()
		return
	}
	line := commands[i] + "\n"
	w.Header().Set("Content-Type", "text/event-stream")
	for _, fragment := range []string{line[:2], line[2:]} {
		text, _ := json.Marshal(fragment)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", text)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// Verify never reads model credentials, even when set in the environment.
func (l *Lab) Verify(ctx context.Context, log io.Writer) error {
	server := httptest.NewServer(http.HandlerFunc(scripted))
	defer server.Close()
	m, err := model.New(server.URL+"/v1", "cdp-fixture", "")
	if err != nil {
		return err
	}
	fmt.Fprintln(log, "使用本机模拟模型。")
	return l.run(ctx, log, m, true)
}

// VerifyModel is opt-in. Only synthetic text is shared, and all real actions
// are pinned to the test tab and a fixed three-step allowlist.
func (l *Lab) VerifyModel(ctx context.Context, log io.Writer) error {
	m, err := modelconfig.Gateway()
	if err != nil {
		return err
	}
	fmt.Fprintf(log, "仅发送测试工单文本到 %s，使用 %s。\n", m.Host, m.Label)
	return l.run(ctx, log, m, false)
}

func (l *Lab) run(ctx context.Context, log io.Writer, m agent.Model, simulated bool) error {
	if l.Tab.Origin != l.server.URL || l.Tab.Title != Title {
		return agent.ErrDenied
	}
	for i := 0; i < 2; i++ {
		s, e := browser.Inspect(ctx, l.Port, l.Tab)
		if e != nil {
			return e
		}
		if s.Inputs != 2 || s.Buttons != 2 {
			return fmt.Errorf("工单控件数量异常 %+v", s)
		}
	}
	fmt.Fprintln(log, "[1/4] 独立标签页重连及控件检查通过")
	page, err := browser.Open(ctx, l.Port, l.Tab)
	if err != nil {
		return err
	}
	defer page.Close()
	start := time.Now()
	var first time.Duration
	reviewed := false
	approved := 0
	hook := agent.Hooks{Event: func(e agent.Event) {
		if e.Type == "reflection.started" && approved == 3 {
			reviewed = true
		}
	}, Approve: func(ctx context.Context, f agent.Frame, a agent.Action) error {
		if f.Origin != l.server.URL || f.Title != Title || len(f.Controls) != 4 || approved >= 3 || a.String() != commands[approved] {
			return agent.ErrDenied
		}
		want := []string{"工单标题", "优先级", "保存工单"}
		if f.Controls[approved].Name != want[approved] {
			return agent.ErrDenied
		}
		if approved == 0 {
			first = time.Since(start)
		}
		approved++
		return ctx.Err()
	}}
	const goal = "在本机测试工单中依次执行三步。工单标题填写「打印机缺纸」，优先级选择「紧急」，点击「保存工单」一次。每步只操作一个控件，保存后核对页面结果并结束。"
	session := agent.NewSession(agent.Config{MaxSteps: 8, ToolRounds: 2})
	defer session.Close()
	answer, err := session.Submit(ctx, goal, agent.Text, m, page, hook)
	if err != nil {
		return fmt.Errorf("工单第 %d 步失败，%w", approved+1, err)
	}
	if approved != 3 || !reviewed || answer == "" || simulated && answer != "已核对本机测试工单" {
		return errors.New("模型复核结果异常")
	}
	fmt.Fprintf(log, "[2/4] 中文输入、选择紧急、保存与复核通过，首次动作请求 %s，任务共 %s\n", first.Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
	after, err := page.Observe(ctx)
	if err != nil {
		return err
	}
	if after.Status != saved || len(after.JPEG) != 0 {
		return errors.New("保存结果或文本模式异常")
	}
	fmt.Fprintln(log, "[3/4] 二次核验本机保存结果，文本流程未发送截图")
	page.EnableVision()
	shot, err := page.Observe(ctx)
	if err != nil {
		return err
	}
	if shot.Width > 1280 || shot.Height > 1280 || len(shot.JPEG) == 0 || shot.Status != saved {
		return errors.New("测试页 JPEG 异常")
	}
	fmt.Fprintf(log, "[4/4] 本机测试页截图通过 (%d × %d)，图片仅在内存中处理\n", shot.Width, shot.Height)
	return nil
}
