// SPDX-License-Identifier: Apache-2.0
package settings

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"miniskydive-go/internal/audio"
	"miniskydive-go/internal/modelconfig"
)

type ShortcutView struct {
	Wake    string `json:"wake"`
	Talk    string `json:"talk"`
	Send    bool   `json:"send"`
	Address string `json:"address"`
	Model   string `json:"model"`
	HasKey  bool   `json:"hasKey"`
	Warning string `json:"warning"`
}

type ShortcutEdit struct {
	Wake    string `json:"wake"`
	Talk    string `json:"talk"`
	Send    bool   `json:"send"`
	Address string `json:"address"`
	Model   string `json:"model"`
	Secret  string `json:"secret"`
	Clear   bool   `json:"clear"`
}

type registrations interface {
	Register(string, func()) error
	Unregister(string) error
}
type Shortcuts struct {
	mu         sync.Mutex
	db         *sql.DB
	sound      *audio.Service
	view       ShortcutView
	secret     string
	locked     bool
	keys       registrations
	registered string
	emit       func(string)
	key        atomic.Uint32
	done       chan struct{}
	once       sync.Once
}

const defaultWake = "Ctrl+Shift+Space"

var talkKeys = map[string]uint32{"off": 0, "RightAlt": 0xa5, "RightCtrl": 0xa3, "F8": 0x77, "F9": 0x78}

func validKeys(wake, talk string) bool {
	_, ok := talkKeys[talk]
	return ok && (wake == "off" || wake == defaultWake || wake == "Ctrl+Shift+M" || wake == "Ctrl+Alt+S" || wake == "Alt+Shift+M")
}

func recognitionURL(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Hostname() == "" || u.Scheme != "https" && u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(raw, "\\\r\n\t ") {
		return "", errors.New("请填写完整的语音识别地址。")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path == "" {
		u.Path = "/v1"
	}
	if strings.HasSuffix(u.Path, "/v1") {
		u.Path += "/audio/transcriptions"
	}
	return u.String(), nil
}

func NewShortcuts(store *Store, sound *audio.Service) *Shortcuts {
	s := &Shortcuts{db: store.db, sound: sound, done: make(chan struct{})}
	v := ShortcutView{Wake: defaultWake, Talk: "RightAlt", Send: true}
	var cipher []byte
	err := s.db.QueryRow("SELECT wake,talk,send,address,model,protected FROM shortcuts WHERE id=1").Scan(&v.Wake, &v.Talk, &v.Send, &v.Address, &v.Model, &cipher)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if sound.Info().ASR != "" {
			v.Address = strings.TrimSpace(os.Getenv("MINISKYDIVE_ASR_URL"))
			v.Model = strings.TrimSpace(os.Getenv("MINISKYDIVE_ASR_MODEL"))
			s.secret = os.Getenv("MINISKYDIVE_ASR_API_KEY")
		}
	case err != nil || !validKeys(v.Wake, v.Talk):
		v = ShortcutView{Wake: "off", Talk: "off", Send: true, Warning: "无法读取快捷键设置，请重新保存。"}
	case len(cipher) > 0:
		plain, err := modelconfig.SpeechKey(cipher, v.Address, true)
		if err != nil {
			v.Warning = "无法读取语音密钥，请重新填写或清除。"
			s.locked = true
		} else {
			s.secret = string(plain)
			clear(plain)
		}
	}
	v.HasKey = s.secret != "" || s.locked
	s.view = v
	s.apply()
	return s
}
func (s *Shortcuts) apply() {
	v := s.view
	if s.locked || v.Address == "" || v.Model == "" {
		audio.ConfigureRecognition(s.sound, "", "", "")
		s.key.Store(talkKeys[v.Talk])
		return
	}
	audio.ConfigureRecognition(s.sound, v.Address, v.Model, s.secret)
	s.key.Store(talkKeys[v.Talk])
}

func (s *Shortcuts) Preferences() ShortcutView { s.mu.Lock(); defer s.mu.Unlock(); return s.view }

func (s *Shortcuts) register(key string) error {
	if key == "off" || key == s.registered {
		return nil
	}
	if s.keys == nil {
		return errors.New("快捷键还没准备好，请稍后再试。")
	}
	if err := s.keys.Register(key, func() { s.emit("wake") }); err != nil {
		return errors.New("唤醒快捷键已被占用，请换一个。")
	}
	return nil
}

// Claim the new hotkey first. A conflict or a failed save leaves the active
// shortcut, recognizer and credentials unchanged.
func (s *Shortcuts) SavePreferences(ctx context.Context, in ShortcutEdit) (ShortcutView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validKeys(in.Wake, in.Talk) {
		return s.view, errors.New("请选择列表中的快捷键。")
	}
	addr, err := recognitionURL(strings.TrimSpace(in.Address))
	if err != nil {
		return s.view, err
	}
	model, secret := strings.TrimSpace(in.Model), strings.TrimSpace(in.Secret)
	if len(model) > 256 || len(secret) > 8192 || strings.ContainsAny(model+secret, "\r\n\x00") || (addr == "") != (model == "") {
		return s.view, errors.New("请同时填写语音识别地址和模型名，或同时留空。")
	}
	if in.Clear {
		secret = ""
	} else if secret == "" && s.view.HasKey {
		if addr != s.view.Address || s.locked {
			return s.view, errors.New("请重新填写密钥，或选择清除原密钥。")
		}
		secret = s.secret
	}
	if secret != "" && addr == "" {
		return s.view, errors.New("请先填写语音识别地址。")
	}
	var protected []byte
	if secret != "" {
		protected, err = modelconfig.SpeechKey([]byte(secret), addr, false)
		if err != nil {
			return s.view, errors.New("密钥加密失败，设置未保存。")
		}
	}
	if err = s.register(in.Wake); err != nil {
		return s.view, err
	}
	_, err = s.db.ExecContext(ctx, "INSERT OR REPLACE INTO shortcuts(id,wake,talk,send,address,model,protected) VALUES(1,?,?,?,?,?,?)", in.Wake, in.Talk, in.Send, addr, model, protected)
	if err != nil {
		if in.Wake != "off" && in.Wake != s.registered {
			_ = s.keys.Unregister(in.Wake)
		}
		return s.view, errors.New("无法保存快捷键，请重试。")
	}
	if s.registered != "" && s.registered != in.Wake {
		_ = s.keys.Unregister(s.registered)
	}
	s.registered = ""
	if in.Wake != "off" {
		s.registered = in.Wake
	}
	s.view = ShortcutView{Wake: in.Wake, Talk: in.Talk, Send: in.Send, Address: addr, Model: model, HasKey: secret != ""}
	s.secret = secret
	s.locked = false
	s.apply()
	return s.view, nil
}

func Activate(s *Shortcuts, keys registrations, emit func(string)) {
	s.mu.Lock()
	if s.keys != nil {
		s.mu.Unlock()
		return
	}
	s.keys = keys
	s.emit = emit
	if err := s.register(s.view.Wake); err != nil {
		s.view.Warning = err.Error()
	} else if s.view.Wake != "off" {
		s.registered = s.view.Wake
	}
	s.mu.Unlock()
	go s.watch()
}
func (s *Shortcuts) ServiceShutdown() error { s.once.Do(func() { close(s.done) }); return nil }

// A short modifier tap does nothing. Reconfiguration, a key chord or an
// overlong hold cancels the utterance instead of submitting a partial command.
type holdState struct {
	code            uint32
	start           time.Time
	active, blocked bool
}

func (h *holdState) step(now time.Time, key uint32, pressed, blocked bool) string {
	if key != h.code {
		was := h.active
		*h = holdState{code: key, blocked: pressed}
		if was {
			return "cancel"
		}
		return ""
	}
	if !pressed {
		was := h.active
		*h = holdState{code: key}
		if was {
			return "up"
		}
		return ""
	}
	if h.blocked {
		return ""
	}
	if h.start.IsZero() {
		h.start = now
	}
	if blocked || now.Sub(h.start) >= 30*time.Second {
		h.blocked = true
		if h.active {
			h.active = false
			return "cancel"
		}
	} else if !h.active && now.Sub(h.start) >= 150*time.Millisecond {
		h.active = true
		return "down"
	}
	return ""
}
func (s *Shortcuts) watch() {
	var h holdState
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case now := <-tick.C:
			key := s.key.Load()
			down, chord := held(key)
			if action := h.step(now, key, down, chord); action != "" {
				s.emit(action)
			}
		}
	}
}
