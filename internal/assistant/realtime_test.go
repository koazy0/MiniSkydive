package assistant

import (
	"encoding/base64"
	"miniskydive-go/internal/wire"
	"testing"
)

func TestWailsLiveAudioIsolation(t *testing.T) {
	s := Service{live: &wire.RealtimeConfig{URL: "ws://127.0.0.1:8765/a?model=test"}}
	raw := base64.StdEncoding.EncodeToString(make([]byte, 960))
	if s.RealtimeHost() != "ws://127.0.0.1:8765" || !s.VoicePacket("a", raw, "start") || s.VoicePacket("b", raw, "final") {
		t.Fatal("voice reservation")
	}
	if !s.VoicePacket("b", raw, "start") || s.VoicePacket("a", raw, "chunk") {
		t.Fatal("stale voice")
	}
	s.active = &request{id: "b", voice: s.pendingVoice}
	s.pendingVoice = nil
	if !s.VoicePacket("b", raw, "final") || s.VoicePacket("b", raw, "chunk") {
		t.Fatal("finality")
	}
	ch := s.active.voice.pcm
	if len(ch) != 3 || len(<-ch) != 1440 || len(<-ch) != 1440 || len(<-ch) != 24000 {
		t.Fatal("pcm length")
	}
}
