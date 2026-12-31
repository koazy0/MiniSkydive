// SPDX-License-Identifier: Apache-2.0
package assistant

import (
	"encoding/base64"
	"encoding/binary"
	"miniskydive-go/internal/wire"
	"os"
	"time"
)

type voiceInput struct {
	id      string
	pcm     chan []byte
	samples int
	ended   bool
}

func (s *Service) configureLive() {
	if os.Getenv("MINISKYDIVE_REALTIME_DESKTOP") != "1" {
		return
	}
	c, err := wire.RealtimeEnvironment()
	if err == nil && s.client != nil {
		s.live = c
	}
}
func (s *Service) RealtimeHost() string { s.mu.Lock(); defer s.mu.Unlock(); return s.live.Host() }

// AudioWorklet delivers complete 30ms blocks at 16 kHz. The real-time
// providers share a 24 kHz input bus, independent of the optional ASR service.
func to24k(p []byte) []byte {
	out := make([]byte, len(p)*3/2)
	for i, j := 0, 0; i < len(p); i, j = i+4, j+6 {
		a := int(int16(binary.LittleEndian.Uint16(p[i:])))
		b := int(int16(binary.LittleEndian.Uint16(p[i+2:])))
		c := b
		if i+4 < len(p) {
			c = int(int16(binary.LittleEndian.Uint16(p[i+4:])))
		}
		binary.LittleEndian.PutUint16(out[j:], uint16(a))
		binary.LittleEndian.PutUint16(out[j+2:], uint16((a+2*b)/3))
		binary.LittleEndian.PutUint16(out[j+4:], uint16((2*b+c)/3))
	}
	return out
}

// Buffer only the current utterance in RAM during the consent prompt.
// A new ID can never append to an earlier request.
func (s *Service) VoicePacket(id, encoded, phase string) bool {
	if id == "" || len(id) > 100 || len(encoded) > 16384 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.live == nil {
		return false
	}
	input := s.pendingVoice
	if s.active != nil && s.active.id == id {
		input = s.active.voice
	}
	if phase == "abort" {
		if input != nil && input.id == id {
			if input == s.pendingVoice {
				s.pendingVoice = nil
			} else {
				s.active.cancel()
			}
		}
		return true
	}
	pcm, e := base64.StdEncoding.DecodeString(encoded)
	if e != nil || len(pcm) == 0 || len(pcm)%960 != 0 || len(pcm) > 5760 {
		return false
	}
	switch phase {
	case "start":
		if s.active != nil && s.active.id == id {
			return false
		}
		input = &voiceInput{id: id, pcm: make(chan []byte, 1002)}
		s.pendingVoice = input
		time.AfterFunc(35*time.Second, func() {
			s.mu.Lock()
			if s.pendingVoice != nil && s.pendingVoice.id == id {
				s.pendingVoice = nil
			}
			s.mu.Unlock()
		})
	case "chunk", "final":
	default:
		return false
	}
	if input == nil || input.id != id || input.ended || input.samples+len(pcm)/2 > 480000 {
		return false
	}
	input.samples += len(pcm) / 2
	input.pcm <- to24k(pcm)
	if phase == "final" {
		input.ended = true
		input.pcm <- make([]byte, 24000)
	}
	return true
}
