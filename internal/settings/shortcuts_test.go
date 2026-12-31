package settings

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"miniskydive-go/internal/audio"
)

type keyTest map[string]func()

func (k keyTest) Register(id string, f func()) error {
	if k[id] != nil {
		return errors.New("busy")
	}
	k[id] = f
	return nil
}
func (k keyTest) Unregister(id string) error { delete(k, id); return nil }

func TestHoldEdges(t *testing.T) {
	t0 := time.Now()
	var h holdState
	check := func(ms int, key uint32, down, blocked bool, want string) {
		t.Helper()
		if v := h.step(t0.Add(time.Duration(ms)*time.Millisecond), key, down, blocked); v != want {
			t.Fatalf("%d got %q want %q", ms, v, want)
		}
	}
	const alt = 0xa5
	check(0, alt, false, false, "")
	check(10, alt, true, false, "")
	check(100, alt, false, false, "")
	check(200, alt, true, false, "")
	check(360, alt, true, false, "down")
	check(1200, alt, true, false, "")
	check(1300, alt, false, false, "up")
	check(1400, alt, false, false, "")
	check(1500, alt, true, true, "")
	check(1750, alt, true, false, "")
	check(1850, alt, false, false, "")
	check(2000, alt, true, false, "")
	check(2200, alt, true, false, "down")
	check(2250, alt, true, true, "cancel")
	check(2300, alt, false, false, "")
	check(3000, alt, true, false, "")
	check(3200, alt, true, false, "down")
	check(33000, alt, true, false, "cancel")
	check(34000, alt, false, false, "")
	check(35000, alt, true, false, "")
	check(35200, alt, true, false, "down")
	check(35300, 0, false, false, "cancel")
}

func TestHotkeySettings(t *testing.T) {
	t.Setenv("MINISKYDIVE_ASR_URL", "")
	file := filepath.Join(t.TempDir(), "prefs.db")
	p, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer p.ServiceShutdown()
	sound := audio.New()
	s := NewShortcuts(p, sound)
	if s.view.Talk != "RightAlt" || !s.view.Send || s.view.Wake != defaultWake || sound.Info().ASR != "" {
		t.Fatal(s.view)
	}
	table := keyTest{"Ctrl+Alt+S": func() {}}
	s.keys = table
	s.emit = func(string) {}
	cfg := ShortcutEdit{Wake: defaultWake, Talk: "RightAlt", Send: true, Address: "https://speech.example/v1", Model: "asr"}
	v, err := s.SavePreferences(t.Context(), cfg)
	if err != nil || v.Address != "https://speech.example/v1/audio/transcriptions" || sound.Info().ASR != "https://speech.example" || table[defaultWake] == nil {
		t.Fatal(err, v)
	}
	cfg.Wake = "Ctrl+Alt+S"
	if _, err := s.SavePreferences(t.Context(), cfg); err == nil || table[defaultWake] == nil {
		t.Fatal("conflict lost previous registration")
	}
	cfg.Wake = "Ctrl+Shift+M"
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := s.SavePreferences(ctx, cfg); err == nil || table[cfg.Wake] != nil || table[defaultWake] == nil {
		t.Fatal("save rollback failed")
	}
	cfg.Wake = "off"
	cfg.Talk = "off"
	cfg.Send = false
	if _, err := s.SavePreferences(t.Context(), cfg); err != nil || table[defaultWake] != nil || s.key.Load() != 0 {
		t.Fatal("disable", err)
	}
	again := NewShortcuts(p, audio.New())
	if again.view.Wake != "off" || again.view.Talk != "off" || again.view.Send || again.view.Model != "asr" {
		t.Fatal(again.view)
	}
	for _, addr := range []string{"https://u:pass@host/v1", "file:///tmp", "http://example.org?token=x", "http://host/#x"} {
		cfg.Address = addr
		if _, err := s.SavePreferences(t.Context(), cfg); err == nil {
			t.Fatal(addr)
		}
	}
}
