//go:build windows

package settings

import (
	"bytes"
	"miniskydive-go/internal/audio"
	"path/filepath"
	"testing"
)

func TestRecognitionKeyIsBoundToEndpoint(t *testing.T) {
	p, err := Open(filepath.Join(t.TempDir(), "local.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.ServiceShutdown()
	s := NewShortcuts(p, audio.New())
	cfg := ShortcutEdit{Wake: "off", Talk: "RightAlt", Send: true, Address: "https://speech.example/v1", Model: "asr", Secret: "credential-test-only"}
	if _, err := s.SavePreferences(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	var cipher []byte
	if err := p.db.QueryRow("SELECT protected FROM shortcuts WHERE id=1").Scan(&cipher); err != nil || len(cipher) == 0 || bytes.Contains(cipher, []byte(cfg.Secret)) {
		t.Fatal("key storage")
	}
	again := NewShortcuts(p, audio.New())
	if again.secret != cfg.Secret || !again.view.HasKey {
		t.Fatal("restore")
	}
	cfg.Secret = ""
	cfg.Address = "https://other.example/v1"
	if _, err := again.SavePreferences(t.Context(), cfg); err == nil {
		t.Fatal("secret followed server change")
	}
	cfg.Clear = true
	if v, err := again.SavePreferences(t.Context(), cfg); err != nil || v.HasKey {
		t.Fatal("clear", err)
	}
}
