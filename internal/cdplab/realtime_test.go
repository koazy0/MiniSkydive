//go:build integration

// SPDX-License-Identifier: Apache-2.0
package cdplab

import (
	"context"
	"encoding/base64"
	"errors"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"miniskydive-go/agent"
	"miniskydive-go/internal/assistant"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Wails service -> local mock model -> approval -> private Chrome -> fresh JPEG.
// No real microphone, model, saved credentials or external browser profile.
func TestVoiceToChrome(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	lab, e := Start(ctx, false)
	if e != nil {
		t.Fatal(e)
	}
	defer lab.Close()
	var connections, requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connections.Add(1)
		c, e := websocket.Accept(w, r, nil)
		if e != nil {
			t.Error(e)
			return
		}
		defer c.CloseNow()
		c.SetReadLimit(8 << 20)
		read := func(want string) bool {
			_, b, err := c.Read(ctx)
			if err != nil || !strings.Contains(string(b), want) {
				t.Errorf("missing %s (%v)", want, err)
				return false
			}
			return true
		}
		send := func(line string) {
			if e := wsjson.Write(ctx, c, map[string]any{"type": "response.output_text.delta", "delta": line + "\n"}); e != nil {
				t.Error(e)
			}
			if e := wsjson.Write(ctx, c, map[string]any{"type": "response.done"}); e != nil {
				t.Error(e)
			}
		}
		if !read("session.update") || !read("input_image") || !read("input_audio_buffer.append") || !read("input_audio_buffer.append") || !read("input_audio_buffer.append") {
			return
		}
		send("click 500 50 left")
		if !read("Step 1/36") || !read("response.create") {
			return
		}
		send("done \"已完成\"")
	}))
	defer srv.Close()
	for k, v := range map[string]string{"BASE_URL": srv.URL + "/v1", "MODEL": "offline", "API_KEY": "", "REALTIME_PROVIDER": "openai_realtime", "REALTIME_URL": "ws" + srv.URL[4:], "REALTIME_MODEL": "local", "REALTIME_API_KEY": "", "REALTIME_DESKTOP": "1", "INPUT_TOKENS": "65536"} {
		t.Setenv("MINISKYDIVE_"+k, v)
	}
	var service *assistant.Service
	service = assistant.New(func(u assistant.Update) {
		if u.Confirm == "" {
			return
		}
		requests.Add(1)
		ok := u.ID == "allow" && ((u.Ticket == 1 && strings.Contains(u.Confirm, service.RealtimeHost())) || (u.Ticket == 2 && strings.Contains(u.Confirm, "click ")))
		if !service.Answer(u.ID, u.Ticket, ok) {
			t.Error("invalid confirmation ticket")
		}
	})
	defer service.ServiceShutdown()
	sample := base64.StdEncoding.EncodeToString(make([]byte, 960))
	for _, id := range []string{"deny", "allow"} {
		for _, phase := range []string{"start", "final"} {
			if !service.VoicePacket(id, sample, phase) {
				t.Fatal("audio refused")
			}
		}
		reply, e := service.Submit(ctx, id, "voice", lab.Port, lab.Tab, true, false, "realtime_voice")
		if id == "deny" {
			if !errors.Is(e, agent.ErrDenied) || connections.Load() != 0 {
				t.Fatal("media sent without consent", e)
			}
			continue
		}
		if e != nil || reply.Message != "已完成" || connections.Load() != 1 || requests.Load() != 3 {
			t.Fatal(e, reply, requests.Load(), connections.Load())
		}
	}
}
