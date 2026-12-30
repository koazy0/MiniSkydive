// SPDX-License-Identifier: Apache-2.0
package wire

import (
	"context"
	"encoding/json"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"miniskydive-go/agent"
	"miniskydive-go/internal/prompts"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLiveProviderProtocol(t *testing.T) {
	for _, provider := range []string{"openai_realtime", "gemini_live"} {
		t.Run(provider, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			gem := provider == "gemini_live"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c, e := websocket.Accept(w, r, nil)
				if e != nil {
					t.Error(e)
					return
				}
				defer c.CloseNow()
				read := func(want string) {
					_, buf, e := c.Read(ctx)
					if e != nil || !strings.Contains(string(buf), want) {
						t.Errorf("want %s: %v", want, e)
					}
				}
				send := func(msg data) {
					if err := wsjson.Write(ctx, c, msg); err != nil {
						t.Error(err)
					}
				}
				prompt, _ := json.Marshal(prompts.Realtime())
				read(string(prompt))
				if gem {
					send(data{"setupComplete": data{}})
					read("image/jpeg")
					read("audio/pcm;rate=16000")
					send(data{"serverContent": data{"inputTranscription": data{"text": "读屏", "finished": true}, "modelTurn": data{"parts": []data{{"text": "say \"ok\"\n"}}}, "turnComplete": true}})
					read("Step 1/")
					send(data{"serverContent": data{"modelTurn": data{"parts": []data{{"text": "done"}}}, "turnComplete": true}})
				} else {
					read("input_image")
					read("input_audio_buffer.append")
					send(data{"type": "conversation.item.input_audio_transcription.completed", "transcript": "读屏"})
					for _, s := range []string{"sa", "y \"ok\"\n"} {
						send(data{"type": "response.output_text.delta", "delta": s})
					}
					send(data{"type": "response.done"})
					read("Step 1/")
					read("response.create")
					send(data{"type": "response.text.delta", "delta": "done"})
					send(data{"type": "response.done"})
				}
			}))
			defer srv.Close()
			var transcript string
			l := liveTurn{cfg: RealtimeConfig{Provider: provider, URL: "ws" + srv.URL[4:], Model: "local"}, pcm: make(chan []byte, 2), target: newTarget(func(k string, d data) error {
				if k == "live.transcript" {
					transcript = d["text"].(string)
				}
				return nil
			})}
			defer l.close()
			l.pcm <- make([]byte, block)
			var out strings.Builder
			for step := 1; step <= 2; step++ {
				st := agent.State{Source: agent.Voice, Step: step, Page: agent.Frame{JPEG: framePacket(t, 1)[13:]}}
				if e := l.Stream(ctx, st, func(s string) error { out.WriteString(s); return nil }); e != nil {
					t.Fatal(e)
				}
			}
			if transcript != "读屏" || out.String() != "say \"ok\"\ndone" {
				t.Fatalf("%q %q", transcript, out.String())
			}
		})
	}
}
func TestLiveCadenceAndPreRoll(t *testing.T) {
	if videoDue(749*time.Millisecond, 1) || videoDue(2999*time.Millisecond, .0149) || !videoDue(750*time.Millisecond, .015) || !videoDue(3*time.Second, 0) {
		t.Fatal("video cadence")
	}
	buf := make([]byte, block*15)
	for i := 2 * block; i < 5*block; i++ {
		buf[i] = 71
	}
	var d detector
	starts, n, ends := 0, 0, 0
	for _, v := range [][]byte{buf[:1111], buf[1111:]} {
		d.stream(v, func() { starts++ }, func(_ []byte, final bool) {
			if final {
				ends++
			}
		}, func(p []byte) { n += len(p) })
	}
	if n != len(buf) || starts != 1 || ends != 1 {
		t.Fatal(n, starts, ends)
	}
}
func TestRealtimeRequiresExplicitConfiguration(t *testing.T) {
	p := peer{cfg: Server{}}
	if p.handle([]byte(`{"type":"session.create","data":{"capabilities":["realtime"]}}`), "x") == nil || p.created {
		t.Fatal("silent fallback")
	}
	t.Setenv("MINISKYDIVE_REALTIME_PROVIDER", "openai_realtime")
	t.Setenv("MINISKYDIVE_REALTIME_URL", "wss://user@internal/ws")
	t.Setenv("MINISKYDIVE_REALTIME_MODEL", "example")
	if _, e := RealtimeEnvironment(); e == nil {
		t.Fatal("accepted credentials")
	}
	t.Setenv("MINISKYDIVE_REALTIME_URL", "ws://127.0.0.1/ws")
	c, e := RealtimeEnvironment()
	if e != nil || !strings.HasSuffix(c.URL, "?model=example") {
		t.Fatal(e)
	}
}
func TestLiveInterruptClosesPendingRead(t *testing.T) {
	ready := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		for i := 0; i < 3; i++ {
			if _, _, err := c.Read(r.Context()); err != nil {
				return
			}
		}
		close(ready)
		_, _, _ = c.Read(r.Context())
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	l := liveTurn{cfg: RealtimeConfig{URL: "ws" + srv.URL[4:]}, target: newTarget(nil)}
	defer l.close()
	done := make(chan error, 1)
	go func() {
		done <- l.Stream(ctx, agent.State{Step: 1, Page: agent.Frame{JPEG: []byte{1}}}, func(string) error { t.Error("unexpected action"); return nil })
	}()
	select {
	case <-ready:
		cancel()
	case <-ctx.Done():
		t.Fatal("no request")
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("reported success")
		}
	case <-time.After(time.Second):
		t.Fatal("stale model read")
	}
}
