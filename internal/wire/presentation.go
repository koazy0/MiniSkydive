// SPDX-License-Identifier: Apache-2.0
// Go port of cursor, annotation and speech events in skydive_session.py. See NOTICE.
package wire

import (
	"context"
	"crypto/rand"
	"miniskydive-go/agent"
	"miniskydive-go/internal/audio"
	"time"
)

type Synthesizer interface {
	Speak(context.Context, string) (string, error)
}

func (p *peer) speak(task context.Context, text string) {
	if !p.tts || p.realtime {
		return
	}
	text = audio.Spoken(text)
	if text == "" {
		return
	}
	p.speechMu.Lock()
	defer p.speechMu.Unlock()
	if task.Err() != nil {
		return
	}
	if p.speechCancel != nil {
		p.speechCancel()
	}
	ctx, cancel := context.WithTimeout(p.ctx, 25*time.Second)
	p.speechCancel = cancel
	id := "utt_" + rand.Text()
	p.work.Go(func() {
		defer cancel()
		msg := data{"utterance_id": id, "text": text, "mode": "native", "voice": p.cfg.Voice, "rate": 1.0}
		if p.cfg.TTS != nil {
			if raw, e := p.cfg.TTS.Speak(ctx, text); e == nil && raw != "" {
				msg["mode"] = "http"
				msg["audio_base64"] = raw
				msg["mime_type"] = "audio/mpeg"
			}
		}
		p.speechMu.Lock()
		defer p.speechMu.Unlock()
		if ctx.Err() == nil {
			_ = p.target.send("tts.speak", msg)
		}
	})
}
func cursorEvent(p agent.Point, f agent.Frame, verb string, display int) data {
	return data{"x": p.X, "y": p.Y, "nx": float64(p.X) / float64(max(f.Width, 1)), "ny": float64(p.Y) / float64(max(f.Height, 1)), "verb": verb, "display": display}
}
func inkEvent(a agent.Action, f agent.Frame) data {
	ink := a.Ink
	params := data{}
	event := data{"shape": a.Op, "params": params, "color": ink.Color, "ttl_ms": ink.TTL}
	if ink.Text != "" {
		params["text"] = ink.Text
	}
	if a.Op == "caption" || a.Op == "clear" {
		return event
	}
	params["frame_w"] = f.Width
	params["frame_h"] = f.Height
	if a.Op == "label" {
		pt := ink.Points[0]
		p := cursorEvent(pt, f, a.Op, 0)
		for _, k := range []string{"x", "y", "nx", "ny"} {
			params[k] = p[k]
		}
		params["bg"] = ink.Background != "off"
		return event
	}
	points := a.InkPath()
	if a.Op == "circle" || a.Op == "ellipse" {
		event["shape"] = "pen"
	}
	var xy [][2]int
	var norm [][2]float64
	for _, p := range points {
		x, y := min(max(p.X, 0), f.Width-1), min(max(p.Y, 0), f.Height-1)
		xy = append(xy, [2]int{x, y})
		norm = append(norm, [2]float64{float64(x) / float64(f.Width), float64(y) / float64(f.Height)})
	}
	params["points"] = xy
	params["norm_points"] = norm
	params["width"] = ink.Width
	return event
}
