// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiG-NJU/MiniSkydive realtime_bridge.py. See NOTICE.
package wire

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"miniskydive-go/agent"
	"miniskydive-go/internal/prompts"
)

type RealtimeConfig struct{ Provider, URL, Model, Token string }

func RealtimeEnvironment() (*RealtimeConfig, error) {
	get := func(k string) string { return strings.TrimSpace(os.Getenv("MINISKYDIVE_REALTIME_" + k)) }
	c := &RealtimeConfig{Provider: get("PROVIDER"), URL: get("URL"), Model: get("MODEL"), Token: get("API_KEY")}
	if c.Provider == "" && c.URL == "" && c.Model == "" && c.Token == "" {
		return nil, nil
	}
	u, e := url.Parse(c.URL)
	if e != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || (u.Scheme != "ws" && u.Scheme != "wss") || c.Model == "" || !slices.Contains([]string{"openai_realtime", "gemini_live"}, c.Provider) {
		return nil, errors.New("configure MINISKYDIVE_REALTIME_PROVIDER, MODEL and a ws(s) URL without credentials or query")
	}
	if c.Provider == "openai_realtime" {
		u.RawQuery = url.Values{"model": {c.Model}}.Encode()
	}
	c.URL = u.String()
	return c, nil
}

// One socket per foreground task, including its follow-up steps. Never replay
// a failed turn. The ordinary HTTP model remains available for slow review.
type liveTurn struct {
	agent.Model
	cfg    RealtimeConfig
	target *target
	pcm    chan []byte
	conn   *websocket.Conn
}

func (*liveTurn) RealtimeTurn() {}
func (l *liveTurn) close() {
	if l.conn != nil {
		_ = l.conn.CloseNow()
		l.conn = nil
	}
}
func (l *liveTurn) gemini() bool { return l.cfg.Provider == "gemini_live" }

var errLive = errors.New("实时模型连接中断或响应无效，未自动重试")

func (l *liveTurn) send(ctx context.Context, packet data) error {
	if wsjson.Write(ctx, l.conn, packet) != nil {
		return errLive
	}
	return nil
}
func (l *liveTurn) connect(ctx context.Context) error {
	setup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	h := http.Header{}
	if l.gemini() {
		if l.cfg.Token != "" {
			h.Set("X-Goog-Api-Key", l.cfg.Token)
		}
	} else {
		h.Set("OpenAI-Beta", "realtime=v1")
		if l.cfg.Token != "" {
			h.Set("Authorization", "Bearer "+l.cfg.Token)
		}
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	c, _, err := websocket.Dial(setup, l.cfg.URL, &websocket.DialOptions{HTTPClient: client, HTTPHeader: h})
	if err != nil {
		return errLive
	}
	l.conn = c
	c.SetReadLimit(2 << 20)
	if !l.gemini() {
		return l.send(setup, data{"type": "session.update", "session": data{
			"modalities": []string{"text"}, "instructions": prompts.Realtime(), "input_audio_format": "pcm16",
			"input_audio_transcription": data{"model": "gpt-4o-mini-transcribe"},
			"turn_detection":            data{"type": "server_vad", "threshold": 0.55, "prefix_padding_ms": 250, "silence_duration_ms": 450}, "temperature": 0.6}})
	}
	err = l.send(setup, data{"setup": data{"model": "models/" + strings.TrimPrefix(l.cfg.Model, "models/"),
		"generationConfig":  data{"responseModalities": []string{"TEXT"}, "temperature": 0.2},
		"systemInstruction": data{"parts": []data{{"text": prompts.Realtime()}}}, "inputAudioTranscription": data{},
		"contextWindowCompression": data{"slidingWindow": data{}}, "sessionResumption": data{}}})
	if err != nil {
		return err
	}
	for {
		var msg struct{ SetupComplete, Error json.RawMessage }
		if wsjson.Read(setup, c, &msg) != nil || msg.Error != nil {
			return errLive
		}
		if msg.SetupComplete != nil {
			return nil
		}
	}
}
func (l *liveTurn) request(ctx context.Context, s agent.State, voice bool) error {
	if len(s.Page.JPEG) == 0 {
		return errors.New("实时任务需要共享画面")
	}
	goal := "User request: " + s.Goal + "\nEmit executable action line(s) now."
	if s.Step > 1 {
		goal = fmt.Sprintf("[Step %d/%d executed. Inspect the updated screen above: emit the next required action line(s), or `done \"completed\"` if the goal is achieved.]", s.Step-1, agent.MaxRounds)
	}
	if s.Plan != "" {
		goal += "\nPlanner: " + s.Plan
	}
	if l.gemini() {
		pic := data{"mimeType": "image/jpeg", "data": s.Page.JPEG}
		if voice {
			return l.send(ctx, data{"realtimeInput": data{"video": pic}})
		}
		return l.send(ctx, data{"clientContent": data{"turns": []data{{"role": "user", "parts": []data{{"inlineData": pic}, {"text": goal}}}}, "turnComplete": true}})
	}
	parts := []data{{"type": "input_image", "image_url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(s.Page.JPEG)}}
	if !voice {
		parts = append(parts, data{"type": "input_text", "text": goal})
	}
	if err := l.send(ctx, data{"type": "conversation.item.create", "item": data{"type": "message", "role": "user", "content": parts}}); err != nil {
		return err
	}
	if voice {
		return nil
	}
	return l.send(ctx, data{"type": "response.create", "response": data{"modalities": []string{"text"}}})
}
func videoDue(elapsed time.Duration, ratio float64) bool {
	return elapsed >= 3*time.Second || ratio >= .015 && elapsed >= 750*time.Millisecond
}
func (l *liveTurn) upload(ctx context.Context, prev agent.Frame, voice bool) error {
	var pcm <-chan []byte
	if voice {
		pcm = l.pcm
	}
	last := time.Now()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case buf := <-pcm:
			packet := data{"type": "input_audio_buffer.append", "audio": buf}
			if l.gemini() {
				packet = data{"realtimeInput": data{"audio": data{"mimeType": "audio/pcm;rate=16000", "data": resample(buf)}}}
			}
			if err := l.send(ctx, packet); err != nil {
				return err
			}
		case now := <-ticker.C:
			if !l.gemini() || now.Sub(last) < 750*time.Millisecond {
				continue
			}
			f, ok, _ := l.target.Sample(ctx)
			if !ok || !videoDue(now.Sub(last), agent.VisualDelta(prev, f)) {
				continue
			}
			if err := l.send(ctx, data{"realtimeInput": data{"video": data{"mimeType": "image/jpeg", "data": f.JPEG}}}); err != nil {
				return err
			}
			prev = f
			last = now
		}
	}
}

type liveEvent struct {
	Type, Delta, Transcript string
	Error                   json.RawMessage
	Response                struct{ Status string }
	ServerContent           struct {
		Interrupted, TurnComplete bool
		InputTranscription        struct {
			Text     string
			Finished bool
		}
		ModelTurn struct {
			Parts []struct {
				Text    string
				Thought bool
			}
		}
	}
}

func (l *liveTurn) Stream(parent context.Context, s agent.State, yield func(string) error) (err error) {
	if l.conn == nil {
		if err = l.connect(parent); err != nil {
			return err
		}
	}
	voice := s.Source == agent.Voice && s.Step == 1
	if err = l.request(parent, s, voice); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if l.upload(ctx, s.Page, voice) != nil {
			cancel()
		}
	}()
	defer func() { cancel(); <-done }()
	var transcript strings.Builder
	var emitted bool
	for {
		var msg liveEvent
		if wsjson.Read(ctx, l.conn, &msg) != nil || msg.Type == "error" || msg.Error != nil {
			return errLive
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		event := msg.ServerContent
		if event.Interrupted || msg.Type == "response.cancelled" {
			return context.Canceled
		}
		final := false
		text := ""
		switch msg.Type {
		case "input_audio_buffer.speech_started", "input_audio_buffer.speech_stopped":
			_ = l.target.send("live.activity", data{"who": "user", "active": strings.HasSuffix(msg.Type, "started")})
		case "conversation.item.input_audio_transcription.completed":
			text = msg.Transcript
			final = true
		case "response.text.delta", "response.output_text.delta", "response.audio_transcript.delta":
			if msg.Delta != "" {
				emitted = true
				if err = yield(msg.Delta); err != nil {
					return err
				}
			}
		case "response.done":
			if msg.Response.Status != "" && msg.Response.Status != "completed" {
				return errLive
			}
		}
		if tr := event.InputTranscription; tr.Text != "" || tr.Finished {
			if transcript.Len()+len(tr.Text) > 16384 {
				return errLive
			}
			transcript.WriteString(tr.Text)
			text = transcript.String()
			final = tr.Finished
		}
		if text != "" {
			_ = l.target.send("live.transcript", data{"role": "user", "text": text, "final": final})
			cmd := strings.TrimSpace(text)
			if cmd == "停止" || cmd == "取消" || strings.EqualFold(cmd, "stop") {
				return context.Canceled
			}
		}
		for _, part := range event.ModelTurn.Parts {
			if part.Text != "" && !part.Thought {
				emitted = true
				if err = yield(part.Text); err != nil {
					return err
				}
			}
		}
		if msg.Type == "response.done" || event.TurnComplete {
			if !emitted {
				return errLive
			}
			return nil
		}
	}
}

// The VAD runs on the peer's single receive loop. A full queue aborts the
// task instead of losing words or blocking an incoming emergency stop.
func (p *peer) beginVoice() {
	p.stop()
	p.interruptAudio("speech")
	p.start("实时语音", agent.Voice)
}
func (p *peer) pushPCM(buf []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.audio == nil {
		return
	}
	select {
	case p.audio <- slices.Clone(buf):
	default:
		p.stopLocked()
	}
}
func (p *peer) endVoice() {
	// Local VAD stops at 300 ms. Complete the upstream 450 ms server-VAD window.
	p.pushPCM(make([]byte, 24*2*500))
	p.mu.Lock()
	p.audio = nil
	p.mu.Unlock()
}
