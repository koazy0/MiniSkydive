// SPDX-License-Identifier: Apache-2.0
package wire

import (
	"context"
	"miniskydive-go/agent"
	"testing"
	"time"
)

type synthFunc func(context.Context, string) (string, error)

func (f synthFunc) Speak(ctx context.Context, s string) (string, error) { return f(ctx, s) }
func TestSpeechAcknowledgementAndInterruption(t *testing.T) {
	got := make(chan data, 3)
	p := peer{ctx: t.Context(), tts: true, target: newTarget(func(k string, d data) error {
		if k == "tts.speak" {
			got <- d
		}
		return nil
	})}
	p.cfg.TTS = synthFunc(func(c context.Context, s string) (string, error) {
		if s != "结果 链接" {
			t.Error(s)
		}
		return "dGVzdA==", nil
	})
	p.speak(t.Context(), "<think>**结果** [链接](https://x) https://x <|end|>")
	p.work.Wait()
	select {
	case m := <-got:
		if m["mode"] != "http" || m["audio_base64"] != "dGVzdA==" {
			t.Fatal(m)
		}
	case <-time.After(time.Second):
		t.Fatal("no audio")
	}
	p.cfg.TTS = synthFunc(func(c context.Context, s string) (string, error) { <-c.Done(); return "late", nil })
	p.speak(t.Context(), "old")
	p.interruptAudio("speech")
	p.work.Wait()
	if len(got) > 0 {
		t.Error("late TTS escaped interruption")
	}
}
func TestInkProtocol(t *testing.T) {
	a, _ := agent.Parse("circle 50 50 10 color=mint")
	event := inkEvent(a, agent.Frame{Width: 100, Height: 100})
	p := event["params"].(data)
	if event["shape"] != "pen" || len(p["points"].([][2]int)) != 25 || p["norm_points"].([][2]float64)[0][0] != .6 {
		t.Fatal(event)
	}
}
