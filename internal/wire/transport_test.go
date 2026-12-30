package wire

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"miniskydive-go/agent"
)

// These tests exercise the full HTTP upgrade and message loop. An in-memory
// screen and mock client acknowledge actions, with no device access.
type loopClient struct {
	t       *testing.T
	c       *websocket.Conn
	ctx     context.Context
	session string
}

func connectLoop(t *testing.T, ctx context.Context, url, token string) *loopClient {
	t.Helper()
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{Proxy: nil}}, HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	x := &loopClient{t: t, c: c, ctx: ctx}
	x.send("session.create", data{"mode": "drive", "capabilities": []string{"fresh_frame"}})
	reply := x.read("session.created")
	if reply["mode"] != "dry-run" || reply["session"] != x.session || x.session == "" {
		t.Fatal(reply)
	}
	return x
}

func (x *loopClient) send(kind string, d data) {
	x.t.Helper()
	raw, err := json.Marshal(data{"type": kind, "data": d})
	if err != nil {
		x.t.Fatal(err)
	}
	if err = x.c.Write(x.ctx, websocket.MessageText, raw); err != nil {
		x.t.Fatal(err)
	}
}

func (x *loopClient) image(seq uint32) {
	x.t.Helper()
	if err := x.c.Write(x.ctx, websocket.MessageBinary, framePacket(x.t, seq)); err != nil {
		x.t.Fatal(err)
	}
}

func (x *loopClient) read(kind string) data {
	x.t.Helper()
	for {
		typ, raw, err := x.c.Read(x.ctx)
		if err != nil {
			x.t.Fatal(kind, err)
		}
		var event struct {
			Type, Session string
			Data          data
		}
		if typ != websocket.MessageText || json.Unmarshal(raw, &event) != nil {
			x.t.Fatal("bad event")
		}
		if x.session == "" {
			x.session = event.Session
		}
		if x.session != event.Session {
			x.t.Fatal("changed session")
		}
		if event.Type == kind {
			return event.Data
		}
		if event.Type != "computer.label.updated" && event.Type != "live.transcript" {
			x.t.Fatalf("wanted %s got %s %+v", kind, event.Type, event.Data)
		}
	}
}

func TestLoopbackProtocol(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	token := rand.Text()
	h := httptest.NewUnstartedServer(nil)
	h.Config.Handler = Server{Model: &model{}, Host: h.Listener.Addr().String(), Token: token, AllowDrive: true}
	h.Start()
	defer h.Close()
	url := "ws" + strings.TrimPrefix(h.URL, "http") + "/v1/session"
	c := connectLoop(t, ctx, url, token)
	defer c.c.CloseNow()
	c.image(1)
	c.send("client.state", data{"drive_consent": true, "mode": "drive"})
	c.send("tts.state", data{"speaking": true})
	c.send("input.text.append", data{"text": "double click"})
	c.read("tts.stop")
	task := c.read("task.updated")["task_id"]
	confirmation := c.read("confirm.request")
	c.send("confirm.reply", data{"confirm_id": confirmation["confirm_id"], "approved": true})
	item := c.read("computer.commands")["cmds"].([]any)[0].(map[string]any)
	if item["line"] != "double 10 10" {
		t.Fatal(item)
	}
	c.send("computer.command.results", data{"results": []data{{"cmd_id": item["cmd_id"], "ok": true}}})
	req := c.read("media.frame.request")["request_id"]
	c.image(2)
	c.send("media.frame.result", data{"request_id": "unrelated", "ok": true, "seq": 2})
	c.image(3)
	c.send("media.frame.result", data{"request_id": req, "ok": true, "seq": 3})
	if d := c.read("task.updated"); d["state"] != "done" || d["task_id"] != task {
		t.Fatal(d)
	}
	c.send("task.activate", data{"task_id": task})
	again := c.read("task.updated")
	if again["state"] != "active" || again["task_id"] == task {
		t.Fatal(again)
	}
	if d := c.read("task.updated"); d["state"] != "done" {
		t.Fatal(d)
	}
	c.send("task.dismiss", data{"task_id": task})
	if d := c.read("task.updated"); d["state"] != "stopped" {
		t.Fatal(d)
	}
	c.send("task.finish", data{"task_id": task})
	if d := c.read("task.updated"); d["state"] != "done" {
		t.Fatal(d)
	}
	c.send("live.start", data{})
	c.read("live.state")
	c.send("computer.input.nack", data{"scope": "escape"})
	if d := c.read("live.state"); d["on"] != false {
		t.Fatal(d)
	}
	c.c.CloseNow()
	next := connectLoop(t, ctx, url, token)
	defer next.c.CloseNow()
	if next.session == c.session {
		t.Fatal("reused identity")
	}
	next.send("task.activate", data{"task_id": task})
	next.read("error")
}

type waitingModel struct{ started, stopped chan struct{} }

func (m waitingModel) Stream(ctx context.Context, _ agent.State, _ func(string) error) error {
	close(m.started)
	<-ctx.Done()
	close(m.stopped)
	return ctx.Err()
}

func (m waitingModel) Review(ctx context.Context, _ agent.State) (agent.Decision, error) {
	return agent.Decision{}, ctx.Err()
}

func TestDisconnectCancelsModel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	m := waitingModel{make(chan struct{}), make(chan struct{})}
	h := httptest.NewUnstartedServer(nil)
	token := rand.Text()
	h.Config.Handler = Server{Model: m, Host: h.Listener.Addr().String(), Token: token}
	h.Start()
	defer h.Close()
	c := connectLoop(t, ctx, "ws"+strings.TrimPrefix(h.URL, "http")+"/v1/session", token)
	c.image(1)
	c.send("input.text.append", data{"text": "wait"})
	c.read("task.updated")
	select {
	case <-m.started:
	case <-ctx.Done():
		t.Fatal("model did not start")
	}
	c.c.CloseNow()
	select {
	case <-m.stopped:
	case <-ctx.Done():
		t.Fatal("model remained active after disconnect")
	}
}
