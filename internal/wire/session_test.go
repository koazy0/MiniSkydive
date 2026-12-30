package wire

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"miniskydive-go/agent"
)

func framePacket(t *testing.T, seq uint32) []byte {
	var raw bytes.Buffer
	header := make([]byte, 13)
	header[0] = 1
	binary.BigEndian.PutUint32(header[9:], seq)
	raw.Write(header)
	if err := jpeg.Encode(&raw, image.NewGray(image.Rect(0, 0, 32, 24)), nil); err != nil {
		t.Fatal(err)
	}
	return raw.Bytes()
}

type model struct{ steps int }

func (m *model) Stream(ctx context.Context, s agent.State, y func(string) error) error {
	m.steps++
	if m.steps == 1 {
		return y("double_click 10 10\n")
	}
	return y("done \"checked\"\n")
}

func (m *model) Review(context.Context, agent.State) (agent.Decision, error) {
	return agent.Decision{Complete: true}, nil
}

func TestAppCommandRoundTrip(t *testing.T) {
	t.Run("legacy", func(t *testing.T) { roundTrip(t, false) })
	t.Run("fresh_frame", func(t *testing.T) { roundTrip(t, true) })
}

func roundTrip(t *testing.T, strict bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	type packet struct {
		kind string
		d    data
	}
	events := make(chan packet, 40)
	target := newTarget(func(k string, d data) error { events <- packet{k, d}; return nil })
	m := &model{}
	p := &peer{cfg: Server{AllowDrive: true, Model: m}, ctx: ctx, target: target, session: agent.NewSession(agent.Config{Settle: -1})}
	defer func() { p.stop(); p.work.Wait() }()
	send := func(kind string, d data) {
		t.Helper()
		raw, _ := json.Marshal(data{"type": kind, "data": d})
		if err := p.handle(raw, "test"); err != nil {
			t.Fatal(err)
		}
	}
	if p.media(framePacket(t, 1)) == nil {
		t.Fatal("no handshake")
	}
	caps := []string{}
	if strict {
		caps = append(caps, "fresh_frame")
	}
	send("session.create", data{"mode": "drive", "capabilities": caps})
	if err := p.media(framePacket(t, 3)); err != nil {
		t.Fatal(err)
	}
	if err := p.media(framePacket(t, 2)); err != nil {
		t.Fatal(err)
	}
	if target.seq != 3 {
		t.Fatal("old frame displaced new frame")
	}
	if err := target.approve(ctx, target.frame, agent.Action{}); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("drive enabled before consent")
	}
	send("client.state", data{"drive_consent": true, "mode": "drive"})
	send("input.text.append", data{"text": "double click"})
	confirmed, acked, fresh := false, false, false
	for {
		select {
		case <-ctx.Done():
			t.Fatal("no completion", ctx.Err())
		case ev := <-events:
			switch ev.kind {
			case "confirm.request":
				send("confirm.reply", data{"confirm_id": "old", "approved": true})
				send("confirm.reply", data{"confirm_id": ev.d["confirm_id"], "approved": true})
				confirmed = true
			case "computer.commands":
				item := ev.d["cmds"].([]data)[0]
				if !confirmed || item["line"] != "double 10 10" || item["seq"] != uint32(3) {
					t.Fatal(item)
				}
				send("computer.command.results", data{"results": []data{{"cmd_id": item["cmd_id"], "ok": true}}})
				acked = true
			case "media.frame.request":
				if !acked {
					t.Fatal("early refresh")
				}
				if err := p.media(framePacket(t, 4)); err != nil {
					t.Fatal(err)
				}
				if strict {
					send("media.frame.result", data{"request_id": ev.d["request_id"], "seq": 4, "ok": true})
				}
				fresh = true
			case "task.updated":
				if ev.d["state"] == "stopped" {
					t.Fatal(ev.d)
				}
				if ev.d["state"] == "done" {
					if !fresh {
						t.Fatal("stale frame")
					}
					return
				}
			}
		}
	}
}

func TestRevokeAndMalformedMedia(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	calls := 0
	target := newTarget(func(string, data) error { calls++; cancel(); return nil })
	target.consent(true)
	if err := target.approve(ctx, agent.Frame{}, agent.Action{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(target.pending) != 0 || calls != 1 {
		t.Fatal("pending confirmation leaked")
	}
	for _, bad := range [][]byte{nil, {1, 2, 3}, append([]byte{1, 127, 248}, make([]byte, 11)...)} {
		if _, _, _, err := decodeHeader(bad); err == nil {
			t.Fatal("invalid header")
		}
	}
}

func TestOriginHostAuth(t *testing.T) {
	host := "127.0.0.1:8790"
	srv := Server{Host: host, Token: "test"}
	for _, key := range []string{"host", "origin", "auth"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "http://"+host+"/v1/session", nil)
		r.Header.Set("Authorization", "Bearer test")
		switch key {
		case "host":
			r.Host = "other"
		case "origin":
			r.Header.Set("Origin", "http://example.org")
		case "auth":
			r.Header.Del("Authorization")
		}
		srv.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(key, w.Code)
		}
	}
}

func Test24KVoiceBoundaries(t *testing.T) {
	loud := bytes.Repeat([]byte{0, 40}, 720)
	quiet := make([]byte, block)
	events := []string{}
	d := detector{}
	consume := func(b []byte) {
		d.feed(b, func() { events = append(events, "start") }, func(data []byte, final bool) {
			events = append(events, "partial")
			if final {
				events[len(events)-1] = "final"
			}
			if len(resample(data)) != len(data)*2/3 {
				t.Fatal("sample count")
			}
		})
	}
	for range 13 {
		consume(loud[:200])
		consume(loud[200:])
	}
	for range 10 {
		consume(quiet)
	}
	if strings.Join(events, ",") != "start,partial,final" {
		t.Fatal(events)
	}
}
