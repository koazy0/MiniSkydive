package wire

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"miniskydive-go/agent"
)

type detector struct {
	buf, tail                []byte
	speech                   bool
	loud, quiet, count, last int
}

const block = 1440 // 30 ms of mono PCM16 at 24 kHz
func (d *detector) feed(raw []byte, begin func(), emit func([]byte, bool)) {
	d.stream(raw, begin, emit, nil)
}
func (d *detector) stream(raw []byte, begin func(), emit func([]byte, bool), push func([]byte)) {
	d.tail = append(d.tail, raw...)
	for len(d.tail) >= block {
		pcm := d.tail[:block]
		d.tail = d.tail[block:]
		var energy int64
		for i := 0; i < len(pcm); i += 2 {
			v := int64(int16(binary.LittleEndian.Uint16(pcm[i:])))
			energy += v * v
		}
		active := energy > 10737*(block/2)
		d.buf = append(d.buf, pcm...)
		if !d.speech {
			if len(d.buf) > 6*block {
				d.buf = d.buf[block:]
			}
			if active {
				d.loud++
			} else {
				d.loud = 0
			}
			if d.loud < 3 {
				continue
			}
			d.speech = true
			begin()
			if push != nil {
				push(d.buf)
			}
		} else if push != nil {
			push(pcm)
		}
		if active {
			d.quiet = 0
		} else {
			d.quiet++
		}
		n := len(d.buf) / block
		if d.quiet >= 10 || n >= 1000 {
			emit(d.buf, true)
			*d = detector{tail: d.tail}
		} else if active && n >= 10 && n-d.last >= 9 && d.count < 5 {
			d.last = n
			d.count++
			emit(d.buf, false)
		}
	}
}

// Linear interpolation from 24 kHz input to the ASR service's 16 kHz PCM.
func resample(src []byte) []byte {
	out := make([]byte, len(src)/3*2)
	sample := func(i int) int { return int(int16(binary.LittleEndian.Uint16(src[i*2:]))) }
	for i := 0; i < len(out)/2; i++ {
		k := i * 3 / 2
		v := sample(k)
		if i%2 == 1 {
			v = (v + sample(k+1)) / 2
		}
		binary.LittleEndian.PutUint16(out[2*i:], uint16(v))
	}
	return out
}

func (p *peer) media(raw []byte) error {
	if !p.created {
		return errors.New("session.create required")
	}
	kind, seq, payload, err := decodeHeader(raw)
	if err != nil {
		return err
	}
	switch kind {
	case 1:
		return p.target.image(seq, payload)
	case 2:
		if len(payload)%2 != 0 || len(payload) > 1440000 {
			return errors.New("invalid PCM packet")
		}
		if p.live {
			if p.realtime {
				p.vad.stream(payload, p.beginVoice, func(_ []byte, final bool) {
					if final {
						p.endVoice()
					}
				}, p.pushPCM)
				return nil
			}
			p.vad.feed(payload, func() { p.stop(); p.interruptAudio("speech") }, p.recognize)
			return nil
		}
		if len(p.pcm)+len(payload) > 1440000 {
			p.pcm = nil
			return errors.New("audio too long")
		}
		p.pcm = append(p.pcm, payload...)
	default:
		return errors.New("unsupported media kind")
	}
	return nil
}

func (p *peer) recognize(raw []byte, final bool) {
	if p.cfg.ASR == nil || len(raw) < 4 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if final {
		if p.partialRunning && p.running != nil {
			p.running()
		}
		p.queuedPartial = ""
	}
	if p.transcribing != nil {
		if !final {
			return
		}
		p.transcribing()
	}
	p.generation++
	gen := p.generation
	ctx, cancel := context.WithTimeout(p.ctx, 25*time.Second)
	p.transcribing = cancel
	pcm := base64.StdEncoding.EncodeToString(resample(raw))
	p.work.Go(func() {
		defer cancel()
		text, err := p.cfg.ASR.Recognize(ctx, pcm)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.generation != gen {
			return
		}
		p.transcribing = nil
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if final {
				_ = p.target.send("error", data{"message": err.Error()})
			}
			return
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		_ = p.target.send("live.transcript", data{"role": "user", "text": text, "final": final})
		if final {
			if text == "停止" || text == "取消" || strings.EqualFold(text, "stop") {
				p.halted = true
				if p.running != nil {
					p.running()
				}
				return
			}
			p.launch(text, agent.Voice)
		} else if utf8.RuneCountInString(text) >= 3 {
			p.launch(text, agent.Partial)
		}
	})
}
