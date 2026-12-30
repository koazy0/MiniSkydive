package audio

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net/http"
	"strings"
	"testing"
)

type adapter func(*http.Request) (*http.Response, error)

func (a adapter) RoundTrip(req *http.Request) (*http.Response, error) { return a(req) }

func TestSpeechTransport(t *testing.T) {
	for _, provider := range []string{"ASR", "TTS"} {
		t.Setenv("MINISKYDIVE_"+provider+"_URL", "https://example.invalid/"+provider)
		t.Setenv("MINISKYDIVE_"+provider+"_MODEL", "test")
		t.Setenv("MINISKYDIVE_"+provider+"_API_KEY", "")
	}
	s := New()
	s.http.Transport = adapter(func(req *http.Request) (*http.Response, error) {
		body := "voice"
		if req.URL.Path == "/ASR" {
			f, _, err := req.FormFile("file")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			raw, _ := io.ReadAll(f)
			if string(raw[:4]) != "RIFF" || binary.LittleEndian.Uint32(raw[24:]) != 16000 || len(raw) != 48 || req.FormValue("model") != "test" {
				t.Fatal("invalid WAV")
			}
			body = `{"text":"测试"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if msg, err := s.Recognize(t.Context(), "AQIDBA=="); err != nil || msg != "测试" {
		t.Fatal(msg, err)
	}
	if wav, err := s.Speak(t.Context(), "ok"); err != nil || wav != base64.StdEncoding.EncodeToString([]byte("voice")) {
		t.Fatal(wav, err)
	}
	if _, err := s.Recognize(context.Background(), "AQ=="); err == nil {
		t.Fatal("accepted half sample")
	}
}
