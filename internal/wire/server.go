package wire

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"miniskydive-go/agent"
	"miniskydive-go/agent/vision"
)

type Recognizer interface {
	Recognize(context.Context, string) (string, error)
}

type Server struct {
	TTS         Synthesizer
	Voice       string
	Realtime    *RealtimeConfig
	Profile     vision.Profile
	Model       agent.Model
	ASR         Recognizer
	Host, Token string
	AllowDrive  bool
}

func (s Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/session" {
		http.NotFound(w, r)
		return
	}
	if s.Token == "" || r.Host != s.Host || r.Header.Get("Origin") != "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.Token)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(4<<20 + 13)
	ctx, cancel := context.WithCancel(r.Context())
	session := "s_" + rand.Text()
	var write sync.Mutex
	send := func(kind string, fields data) error {
		raw, err := json.Marshal(data{"type": kind, "id": "evt_" + rand.Text(), "session": session, "ts": float64(time.Now().UnixMilli()) / 1000, "data": fields})
		if err != nil {
			return err
		}
		write.Lock()
		defer write.Unlock()
		out, done := context.WithTimeout(ctx, 5*time.Second)
		defer done()
		err = c.Write(out, websocket.MessageText, raw)
		if err != nil {
			cancel()
		}
		return err
	}
	p := &peer{cfg: s, ctx: ctx, target: newTarget(send), session: agent.NewSession(agent.Environment(agent.Config{Profile: s.Profile}))}
	defer func() { cancel(); p.stop(); p.work.Wait(); p.session.Close() }()
	for {
		typ, body, err := c.Read(ctx)
		if err != nil {
			return
		}
		if typ == websocket.MessageText {
			err = p.handle(body, session)
		} else {
			err = p.media(body)
		}
		if err != nil {
			if send("error", data{"message": err.Error()}) != nil {
				return
			}
		}
	}
}

type peer struct {
	tts                      bool
	speechMu                 sync.Mutex
	speechCancel             context.CancelFunc
	cfg                      Server
	ctx                      context.Context
	target                   *target
	session                  *agent.Session
	created, requested, live bool
	realtime                 bool
	audio                    chan []byte
	work                     sync.WaitGroup
	mu                       sync.Mutex
	running, transcribing    context.CancelFunc
	generation               int
	runID                    string
	queuedPartial            string
	partialRunning           bool
	probeRatio               float64
	gate                     vision.Gate
	halted                   bool
	lastMeta                 uint32
	hasMeta                  bool
	speaking                 bool
	tasks                    []*task
	pcm                      []byte
	vad                      detector
}

type command struct {
	Type string `json:"type"`
	Data struct {
		Capabilities []string `json:"capabilities"`
		Live         bool     `json:"live"`
		TaskID       string   `json:"task_id"`
		Speaking     bool     `json:"speaking"`
		Scope        string   `json:"scope"`
		RequestID    string   `json:"request_id"`
		OK           bool     `json:"ok"`
		Bounds       []int    `json:"display_bounds"`
		ChangeRatio  *float64 `json:"change_ratio"`
		ChangedRect  []int    `json:"changed_rect"`
		Mode         string   `json:"mode"`
		Text         string   `json:"text"`
		ConfirmID    string   `json:"confirm_id"`
		Approved     bool     `json:"approved"`
		Consent      *bool    `json:"drive_consent"`
		Seq          uint32   `json:"seq"`
		Display      int      `json:"display"`
		Results      []result `json:"results"`
	} `json:"data"`
}

func (p *peer) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopLocked()
}

func (p *peer) stopLocked() {
	p.audio = nil
	p.generation++
	p.queuedPartial = ""
	if p.session != nil {
		p.session.Stop()
	}
	p.runID = ""
	p.partialRunning = false
	if p.running != nil {
		p.running()
		p.running = nil
	}
	if p.transcribing != nil {
		p.transcribing()
		p.transcribing = nil
	}
}

func (p *peer) handle(raw []byte, session string) error {
	var msg command
	if len(raw) > 65536 || json.Unmarshal(raw, &msg) != nil {
		return errors.New("invalid message")
	}
	d := msg.Data
	if !p.created && msg.Type != "session.create" {
		return errors.New("session.create required")
	}
	switch msg.Type {
	case "session.create":
		if p.created {
			return errors.New("session exists")
		}
		caps := []string{"fresh_frame", "confirm", "live", "task.activate", "launch", "ink.draw", "cursor.move", "tts"}
		if p.cfg.Realtime != nil {
			caps = append(caps, "realtime")
		}
		if slices.Contains(d.Capabilities, "realtime") {
			if p.cfg.Realtime == nil {
				return errors.New("realtime is not configured")
			}
			config := agent.Environment(agent.Config{Profile: p.cfg.Profile})
			config.Normalized = true
			p.session = agent.NewSession(config)
			p.realtime = true
		}
		p.created = true
		p.live = d.Live
		p.target.ink = slices.Contains(d.Capabilities, "ink.draw")
		p.target.cursor = slices.Contains(d.Capabilities, "cursor.move")
		p.tts = slices.Contains(d.Capabilities, "tts")
		p.target.launch = slices.Contains(d.Capabilities, "launch")
		p.target.strict = slices.Contains(d.Capabilities, "fresh_frame")
		p.requested = p.cfg.AllowDrive && d.Mode == "drive"
		return p.target.send("session.created", data{"session": session, "brain": "MiniSkydive-Go/0.9", "mode": "dry-run", "capabilities": caps, "realtime": p.realtime})
	case "ax.result":
		// The upstream resolver ignores unknown query IDs. No AX queries are issued by this target.
		return nil
	case "tts.state":
		p.speaking = d.Speaking
	case "client.state":
		if d.Consent != nil {
			drive := p.requested && *d.Consent && d.Mode == "drive"
			p.target.consent(drive)
			if !drive {
				p.stop()
			}
		}
	case "input.text.append", "input.watch":
		if strings.TrimSpace(d.Text) == "" || len(d.Text) > 4096 {
			return errors.New("invalid task")
		}
		p.interruptAudio("text")
		src := agent.Text
		if msg.Type == "input.watch" {
			src = agent.Watch
		}
		p.stop()
		p.start(d.Text, src)
	case "input.audio.end":
		if len(p.pcm) > 0 {
			if p.realtime {
				p.beginVoice()
				p.pushPCM(p.pcm)
				p.endVoice()
			} else {
				p.recognize(p.pcm, true)
			}
			p.pcm = nil
		}
	case "media.frame.result":
		p.target.accept(d.RequestID, d.Seq, d.Display, d.Bounds, d.OK)
	case "media.frame.meta":
		f, ok := p.target.meta(d.Seq, d.Display, d.Bounds)
		if ok && p.live && (!p.hasMeta || d.Seq > p.lastMeta) {
			p.hasMeta = true
			p.lastMeta = d.Seq
			p.observe(f, changed(f, d.ChangeRatio, d.ChangedRect))
		}
	case "computer.command.results":
		for _, r := range d.Results {
			p.target.resolve(r)
		}
	case "confirm.reply":
		p.target.resolve(result{ID: d.ConfirmID, OK: d.Approved})
	case "task.pause":
		p.session.Pause(true)
	case "task.resume":
		p.session.Pause(false)
	case "task.activate", "task.dismiss", "task.finish":
		return p.transition(msg.Type, d.TaskID)
	case "computer.input.nack":
		p.target.consent(false)
		p.stop()
		p.interruptAudio("nack")
		p.mu.Lock()
		p.halted = true
		p.mu.Unlock()
		p.pcm = nil
		p.vad = detector{}
		if d.Scope == "escape" {
			p.live = false
		}
		return p.target.send("live.state", data{"on": p.live})
	case "live.start", "live.stop":
		p.live = msg.Type == "live.start"
		if p.live {
			p.mu.Lock()
			p.halted = false
			p.gate.Wake()
			p.mu.Unlock()
		} else {
			p.stop()
			p.interruptAudio("live_stop")
		}
		p.pcm = nil
		p.vad = detector{}
		return p.target.send("live.state", data{"on": p.live})
	default:
		return errors.New("unsupported session event")
	}
	return nil
}

func (p *peer) start(text string, src agent.Source) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.launch(text, src)
}

// Called with p.mu held. All jobs, including ASR completions, use the same serial session.
func (p *peer) launch(text string, src agent.Source) {
	if strings.TrimSpace(text) == "" || len(text) > 4096 || p.ctx.Err() != nil {
		return
	}
	if src == agent.Partial && p.running != nil {
		p.queuedPartial = text
		return
	}
	p.queuedPartial = ""
	if p.running != nil {
		p.running()
	}
	ratio := p.probeRatio
	ctx, cancel := context.WithTimeout(p.ctx, 4*time.Minute)
	p.running = cancel
	id := rand.Text()
	p.runID = id
	p.partialRunning = src == agent.Partial
	probe := src == agent.Probe
	rec := &task{id: id, title: text, source: src}
	if !probe && src != agent.Partial {
		p.remember(rec)
	}
	if !probe {
		p.gate.Wake()
		p.halted = false
	}
	mdl := p.cfg.Model
	var rt *liveTurn
	p.audio = nil
	if p.realtime && (src == agent.Text || src == agent.Voice) {
		if src == agent.Voice {
			p.audio = make(chan []byte, 128)
		}
		rt = &liveTurn{Model: mdl, cfg: *p.cfg.Realtime, target: p.target, pcm: p.audio}
		mdl = rt
	}
	p.work.Go(func() {
		if rt != nil {
			defer rt.close()
		}
		defer cancel()
		if !probe && ctx.Err() == nil {
			_ = p.target.send("task.updated", data{"task_id": id, "title": text, "state": "active"})
		}
		h := agent.Hooks{ChangeRatio: ratio, Approve: p.target.approve, Event: func(e agent.Event) {
			if ctx.Err() != nil {
				return
			}
			if e.Type == "action.result" && !probe && !slices.Contains([]string{"say", "done", "noop", "wait"}, e.Text) {
				p.mu.Lock()
				if p.runID == id {
					p.gate.LastAction = time.Now()
				}
				p.mu.Unlock()
			}
			if e.Type == "watch.cleanup" {
				_ = p.target.send("watch.cleanup", data{"result": json.RawMessage(e.Text)})
			}
			if e.Type == "assistant.reply" {
				_ = p.target.send("live.transcript", data{"text": e.Text, "role": "assistant", "final": true})
				p.speak(ctx, e.Text)
			}
			if e.Type == "reflection.started" {
				_ = p.target.send("computer.label.updated", data{"label": "Working", "detail": "Planning"})
			}
		}}
		answer, err := p.session.Submit(ctx, text, src, mdl, p.target, h)
		p.mu.Lock()
		current := p.runID == id
		closed := rec.closed
		if current {
			p.audio = nil
			p.running = nil
			p.runID = ""
			p.partialRunning = false
			if src == agent.Partial && p.queuedPartial != "" && err == nil {
				p.launch(p.queuedPartial, agent.Partial)
			}
			if probe {
				if err == nil {
					p.gate.Result(answer == "")
				} else {
					p.halted = true
				}
			}
		}
		p.mu.Unlock()
		if closed || probe && (!current || err == nil && answer == "") {
			return
		}
		state := "done"
		if err != nil {
			state = "stopped"
			answer = err.Error()
		}
		_ = p.target.send("task.updated", data{"task_id": id, "state": state, "title": text, "notes": []string{answer}})
	})
}

// Prefer the measured tile fraction, including an explicit zero. A bounding
// rectangle is a poor estimate for small, widely separated changes.
func changed(f agent.Frame, ratio *float64, rect []int) float64 {
	if ratio != nil {
		return min(1, max(0, *ratio))
	}
	if len(rect) != 4 || f.Width <= 0 || f.Height <= 0 {
		return 0
	}
	return float64(min(f.Width, max(rect[2], 0))*min(f.Height, max(rect[3], 0))) / float64(f.Width*f.Height)
}

func (p *peer) observe(f agent.Frame, ratio float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	busy := p.halted || p.running != nil || p.transcribing != nil || p.vad.speech || p.speaking
	switch p.gate.Next(time.Now(), ratio, busy) {
	case vision.Archive:
		p.session.ArchiveBackground(p.ctx, f)
	case vision.Probe:
		p.probeRatio = ratio
		p.launch("仅在出现需要用户立即关注的变化时提醒，否则返回 noop。", agent.Probe)
	}
}
