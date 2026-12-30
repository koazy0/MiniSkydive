// Package wire is a session transport adapter. It never acquires a local device.
// A connected client owns the screen and acknowledges every requested command.
package wire

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"image/jpeg"
	"math"
	"strings"
	"sync"
	"time"

	"miniskydive-go/agent"
)

type result struct {
	ID    string `json:"cmd_id"`
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

type data map[string]any
type sendFunc func(string, data) error

type target struct {
	ink, cursor bool
	mu          sync.Mutex
	send        sendFunc
	frame       agent.Frame
	seq         uint32
	display     int
	strict      bool
	launch      bool
	wait        *refresh
	bounds      [4]int
	needNew     bool
	drive       bool
	pending     map[string]chan result
}

func newTarget(send sendFunc) *target {
	return &target{send: send, pending: map[string]chan result{}}
}

func decodeHeader(raw []byte) (byte, uint32, []byte, error) {
	if len(raw) < 14 {
		return 0, 0, nil, errors.New("short media frame")
	}
	ts := math.Float64frombits(binary.BigEndian.Uint64(raw[1:9]))
	if math.IsNaN(ts) || math.IsInf(ts, 0) || ts < 0 {
		return 0, 0, nil, errors.New("invalid timestamp")
	}
	return raw[0], binary.BigEndian.Uint32(raw[9:13]), raw[13:], nil
}

func (t *target) image(seq uint32, raw []byte) error {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width*cfg.Height > 16_777_216 || len(raw) > 4<<20 {
		return errors.New("invalid JPEG frame")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.frame.JPEG != nil && seq <= t.seq {
		return nil
	}
	// Sequence numbers change even for identical content. A revision denotes
	// geometry/display only; changed pixels are compared by the perception layer.
	t.seq = seq
	t.frame = agent.Frame{AllowLaunch: t.launch && t.drive, At: time.Now(), Title: "Client screen", Origin: "session", JPEG: raw, Width: cfg.Width, Height: cfg.Height}
	t.stamp()
	if r := t.wait; r != nil {
		if t.strict {
			r.recent = append(r.recent, numbered{seq, t.frame})
			if len(r.recent) > 4 {
				r.recent[0] = numbered{}
				r.recent = r.recent[1:]
			}
		} else {
			t.finish(t.frame)
		}
	} else if !t.strict {
		t.needNew = false
	}
	return nil
}

// One in-flight waiter per target. Ordinary stream frames must not satisfy a
// negotiated fresh_frame request, even if they arrive after the command ack.
type numbered struct {
	seq   uint32
	frame agent.Frame
}

type refresh struct {
	id     string
	recent []numbered
	answer chan agent.Frame
}

func (t *target) stamp() {
	t.frame.Revision = fmt.Sprintf("%d/%dx%d/%v", t.display, t.frame.Width, t.frame.Height, t.bounds)
}

func (t *target) label(display int, bounds []int) {
	t.display = display
	if len(bounds) == 4 {
		t.bounds = [4]int(bounds)
	} else {
		t.bounds = [4]int{}
	}
	t.stamp()
}

func (t *target) meta(seq uint32, display int, bounds []int) (agent.Frame, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.frame.JPEG == nil || seq != t.seq {
		return agent.Frame{}, false
	}
	t.label(display, bounds)
	return t.frame, !t.needNew
}

func (t *target) finish(f agent.Frame) {
	t.needNew = f.JPEG == nil
	t.wait.answer <- f
	t.wait = nil
}

func (t *target) accept(id string, seq uint32, display int, bounds []int, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.wait
	if !t.strict || r == nil || r.id != id {
		return
	}
	if !ok {
		t.finish(agent.Frame{})
		return
	}
	for _, item := range r.recent {
		if item.seq != seq {
			continue
		}
		f := item.frame
		if seq == t.seq {
			t.label(display, bounds)
			f = t.frame
		} else {
			var b [4]int
			if len(bounds) == 4 {
				b = [4]int(bounds)
			}
			f.Revision = fmt.Sprintf("%d/%dx%d/%v", display, f.Width, f.Height, b)
		}
		t.finish(f)
		return
	}
}

func (t *target) Sample(ctx context.Context) (agent.Frame, bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.frame, t.frame.JPEG != nil && !t.needNew, ctx.Err()
}

func (t *target) Fresh(ctx context.Context, after time.Time) (agent.Frame, error) {
	// Windows may report the exact same tick for the acknowledgement and a
	// subsequent local packet. Start the request on a strictly later tick.
	if !time.Now().After(after) {
		select {
		case <-ctx.Done():
			return agent.Frame{}, ctx.Err()
		case <-time.After(time.Millisecond):
		}
	}
	t.mu.Lock()
	if !t.frame.At.After(after) {
		t.needNew = true
	}
	t.mu.Unlock()
	return t.Observe(ctx)
}

func (t *target) Observe(ctx context.Context) (agent.Frame, error) {
	t.mu.Lock()
	if t.frame.JPEG != nil && !t.needNew {
		f := t.frame
		t.mu.Unlock()
		return f, ctx.Err()
	}
	if t.wait != nil || ctx.Err() != nil {
		t.mu.Unlock()
		if ctx.Err() != nil {
			return agent.Frame{}, ctx.Err()
		}
		return agent.Frame{}, agent.ErrStale
	}
	r := &refresh{id: "frame_" + rand.Text(), answer: make(chan agent.Frame, 1)}
	t.wait = r
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.wait == r {
			t.wait = nil
		}
	}()
	if err := t.send("media.frame.request", data{"request_id": r.id}); err != nil {
		return agent.Frame{}, err
	}
	timer := time.NewTimer(1500 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return agent.Frame{}, ctx.Err()
	case <-timer.C:
		return agent.Frame{}, errors.New("client did not supply a fresh frame")
	case f := <-r.answer:
		if f.JPEG == nil {
			return agent.Frame{}, errors.New("client rejected frame request")
		}
		return f, ctx.Err()
	}
}

func (t *target) resolve(r result) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ch := t.pending[r.ID]; ch != nil {
		delete(t.pending, r.ID)
		ch <- r
	}
}

func (t *target) ask(ctx context.Context, id, kind string, payload data) error {
	ch := make(chan result, 1)
	t.mu.Lock()
	t.pending[id] = ch
	t.mu.Unlock()
	defer func() { t.mu.Lock(); delete(t.pending, id); t.mu.Unlock() }()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := t.send(kind, payload); err != nil {
		return err
	}
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case <-timer.C:
		return errors.New("client acknowledgement timed out")
	case <-ctx.Done():
		return ctx.Err()
	case r := <-ch:
		if !r.OK {
			return agent.ErrDenied
		}
		return ctx.Err()
	}
}

func (t *target) consent(drive bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.drive = drive
	t.frame.AllowLaunch = t.launch && drive
}
func (t *target) approve(ctx context.Context, f agent.Frame, a agent.Action) error {
	t.mu.Lock()
	drive := t.drive
	seq := t.seq
	t.mu.Unlock()
	if !drive {
		return agent.ErrDenied
	}
	id := "confirm_" + rand.Text()
	return t.ask(ctx, id, "confirm.request", data{"confirm_id": id, "text": a.String(), "frame_seq": seq})
}

func (t *target) Execute(ctx context.Context, f agent.Frame, a agent.Action) error {
	if err := a.Validate(f); err != nil {
		return err
	}
	t.mu.Lock()
	if !t.drive {
		t.mu.Unlock()
		return agent.ErrDenied
	}
	if t.frame.Revision != f.Revision || agent.Difference(t.frame, f) > 0.012 {
		t.mu.Unlock()
		return agent.ErrStale
	}
	seq, display := t.seq, t.display
	t.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if a.Ink != nil && t.ink {
		return t.send("ink.draw", inkEvent(a, f))
	}
	if t.cursor && a.Point != nil {
		pt := a.Point
		if a.End != nil {
			pt = a.End
		}
		if err := t.send("cursor.move", cursorEvent(*pt, f, a.Op, display)); err != nil {
			return err
		}
	}
	id := "cmd_" + rand.Text()
	line := a.String()
	switch a.Op {
	case "double_click":
		line = strings.Replace(line, "double_click", "double", 1)
	case "middle_click":
		line = strings.Replace(line, "middle_click", "click", 1) + " middle"
	case "right_click":
		line = strings.Replace(line, "right_click", "click", 1) + " right"
	case "hotkey":
		line = "press " + a.Value
	case "scroll":
		if a.Point == nil {
			line = fmt.Sprintf("scroll %d %d 0 %d", f.Width/2, f.Height/2, a.Target)
		}
	}
	item := data{"cmd_id": id, "mode": "drive", "seq": seq, "frame_seq": seq, "line": line}
	if a.Point != nil {
		item["target"] = data{"x": a.Point.X, "y": a.Point.Y, "display": display}
	}
	if err := t.ask(ctx, id, "computer.commands", data{"cmds": []data{item}, "frame_seq": seq}); err != nil {
		return err
	}
	t.mu.Lock()
	t.needNew = true
	t.mu.Unlock()
	return nil
}
