package wire

import (
	"context"
	"testing"
	"time"

	"miniskydive-go/agent"
)

func TestFreshFramePairing(t *testing.T) {
	requests := make(chan string, 1)
	tg := newTarget(func(k string, d data) error { requests <- d["request_id"].(string); return nil })
	tg.strict = true
	tg.needNew = true
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	done := make(chan agent.Frame, 1)
	go func() { f, _ := tg.Observe(ctx); done <- f }()
	var id string
	select {
	case id = <-requests:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for _, seq := range []uint32{4, 5} {
		if err := tg.image(seq, framePacket(t, seq)[13:]); err != nil {
			t.Fatal(err)
		}
	}
	tg.accept("stale", 4, 1, nil, true)
	tg.accept(id, 3, 1, nil, true)
	if _, ok, _ := tg.Sample(ctx); ok {
		t.Fatal("unpaired image accepted")
	}
	tg.accept(id, 4, 1, []int{-1920, 0, 1920, 1080}, true)
	select {
	case f := <-done:
		if f.At.IsZero() || f.Revision == tg.frame.Revision || !tg.frame.At.After(f.At) && tg.frame.At != f.At {
			t.Fatal("incorrect pairing")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if tg.wait != nil || tg.needNew || tg.seq != 5 {
		t.Fatal("fresh waiter leaked or stream rewound")
	}
}

type silentModel struct{ model }

func (m *silentModel) Stream(ctx context.Context, s agent.State, y func(string) error) error {
	if s.Source != agent.Watch {
		panic("probe must be read-only")
	}
	m.steps++
	return y("noop\n")
}

func TestLiveIdleWake(t *testing.T) {
	m := &silentModel{}
	p := &peer{cfg: Server{Model: m}, ctx: t.Context(), session: agent.NewSession(agent.Config{}), target: newTarget(func(string, data) error { return nil })}
	defer p.stop()
	send := func(raw string) {
		t.Helper()
		if err := p.handle([]byte(raw), "test"); err != nil {
			t.Fatal(err)
		}
		p.work.Wait()
	}
	send(`{"type":"session.create","data":{"live":true,"capabilities":["fresh_frame"]}}`)
	if !p.target.strict {
		t.Fatal("capability lost")
	}
	step := func(i uint32, meta string) {
		t.Helper()
		if err := p.media(framePacket(t, i)); err != nil {
			t.Fatal(err)
		}
		send(meta)
	}
	step(1, `{"type":"media.frame.meta","data":{"seq":1,"change_ratio":0,"changed_rect":[0,0,32,24]}}`)
	p.vad.speech = true
	step(2, `{"type":"media.frame.meta","data":{"seq":2,"change_ratio":1}}`)
	p.vad.speech = false
	if m.steps != 0 {
		t.Fatal("heartbeat or speech woke model")
	}
	step(3, `{"type":"media.frame.meta","data":{"seq":3,"changed_rect":[0,0,16,16]}}`)
	if m.steps != 1 || p.gate.Noops != 1 || p.running != nil {
		t.Fatalf("probe not released %+v calls %d", p.gate, m.steps)
	}
	p.gate.Noops = 6
	step(4, `{"type":"media.frame.meta","data":{"seq":4,"change_ratio":1}}`)
	if m.steps != 1 || p.gate.LastArchive.IsZero() {
		t.Fatal("not in archive-only mode")
	}
	send(`{"type":"live.stop"}`)
	send(`{"type":"live.start"}`)
	if p.gate.Noops != 0 {
		t.Fatal("live.start did not reset backoff")
	}
}
