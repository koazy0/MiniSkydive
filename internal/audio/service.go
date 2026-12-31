// Package audio adapts LAN transcription and speech generation APIs.
// Capture and playback belong to the opt-in Wails frontend.
package audio

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type endpoint struct{ url, host, model, key string }
type Service struct {
	mu       sync.RWMutex
	asr, tts endpoint
	voice    string
	http     *http.Client
}

type Providers struct {
	ASR string `json:"asr"`
	TTS string `json:"tts"`
}

func env(provider string) endpoint {
	name := "MINISKYDIVE_" + provider + "_"
	addr := strings.TrimSpace(os.Getenv(name + "URL"))
	model := strings.TrimSpace(os.Getenv(name + "MODEL"))
	u, err := url.Parse(addr)
	if err != nil || model == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && u.Scheme != "http" {
		return endpoint{}
	}
	return endpoint{addr, u.Scheme + "://" + u.Host, model, os.Getenv(name + "API_KEY")}
}

func New() *Service {
	voice := os.Getenv("MINISKYDIVE_TTS_VOICE")
	if voice == "" {
		voice = "alloy"
	}
	return &Service{asr: env("ASR"), tts: env("TTS"), voice: voice, http: &http.Client{
		Timeout: 25 * time.Second, Transport: &http.Transport{Proxy: nil, IdleConnTimeout: 20 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (s *Service) recognizer() endpoint {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.asr
}

func (s *Service) Info() Providers { return Providers{s.recognizer().host, s.tts.host} }

// ConfigureRecognition swaps the entire endpoint between requests. Existing
// requests retain their original destination and credential.
func ConfigureRecognition(s *Service, address, model, key string) {
	var next endpoint
	if address != "" {
		u, err := url.Parse(address)
		if err == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") && model != "" {
			next = endpoint{address, u.Scheme + "://" + u.Host, model, key}
		}
	}
	s.mu.Lock()
	s.asr = next
	s.mu.Unlock()
}
func (s *Service) post(ctx context.Context, to endpoint, content string, data []byte, max int64) ([]byte, error) {
	if to.url == "" {
		return nil, errors.New("语音服务未配置")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to.url, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", content)
	if to.key != "" {
		req.Header.Set("Authorization", "Bearer "+to.key)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("语音服务 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil || len(raw) == 0 || int64(len(raw)) > max {
		return nil, errors.New("语音服务响应异常")
	}
	return raw, nil
}

// pcmWAV encapsulates mono, 16kHz, little-endian PCM16 from the worklet.
func pcmWAV(pcm []byte) []byte {
	h := make([]byte, 44)
	copy(h, "RIFF")
	copy(h[8:], "WAVEfmt ")
	copy(h[36:], "data")
	put := binary.LittleEndian.PutUint32
	put(h[4:], uint32(36+len(pcm)))
	put(h[16:], 16)
	h[20] = 1
	h[22] = 1
	put(h[24:], 16000)
	put(h[28:], 32000)
	h[32] = 2
	h[34] = 16
	put(h[40:], uint32(len(pcm)))
	return append(h, pcm...)
}

func (s *Service) Recognize(ctx context.Context, base64PCM string) (string, error) {
	asr := s.recognizer()
	if len(base64PCM) > 1_300_000 {
		return "", errors.New("语音片段超过 30 秒")
	}
	pcm, err := base64.StdEncoding.DecodeString(base64PCM)
	if err != nil || len(pcm) == 0 || len(pcm)%2 != 0 || len(pcm) > 960000 {
		return "", errors.New("语音采样格式错误")
	}
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	if err = m.WriteField("model", asr.model); err != nil {
		return "", err
	}
	file, err := m.CreateFormFile("file", "utterance.wav")
	if err != nil {
		return "", err
	}
	if _, err = file.Write(pcmWAV(pcm)); err != nil {
		return "", err
	}
	if err = m.Close(); err != nil {
		return "", err
	}
	data, err := s.post(ctx, asr, m.FormDataContentType(), body.Bytes(), 65536)
	if err != nil {
		return "", err
	}
	var reply struct {
		Text string `json:"text"`
	}
	if err = json.Unmarshal(data, &reply); err != nil {
		return "", errors.New("无法解析转写结果")
	}
	if len(reply.Text) > 4096 {
		return "", errors.New("转写内容过长")
	}
	return strings.TrimSpace(reply.Text), nil
}

func (s *Service) Speak(ctx context.Context, text string) (string, error) {
	text = Spoken(text)
	if len(text) == 0 || len(text) > 4096 {
		return "", errors.New("朗读内容长度无效")
	}
	data, err := json.Marshal(map[string]string{"model": s.tts.model, "voice": s.voice, "input": text, "response_format": "mp3"})
	if err != nil {
		return "", err
	}
	result, err := s.post(ctx, s.tts, "application/json", data, 8<<20)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(result), nil
}
