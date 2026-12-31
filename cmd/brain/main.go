// Command brain is an optional loopback protocol adapter. The Wails desktop
// application does not start this server or require an open port.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"miniskydive-go/agent/vision"
	"miniskydive-go/internal/audio"
	"miniskydive-go/internal/modelconfig"
	"miniskydive-go/internal/wire"
)

func main() {
	allow := flag.Bool("allow-drive", false, "permit requests to the connected client after its explicit confirmation")
	flag.Parse()
	token := os.Getenv("MINISKYDIVE_SESSION_TOKEN")
	if len(token) < 24 {
		log.Fatal("set MINISKYDIVE_SESSION_TOKEN (at least 24 characters)")
	}
	m, err := modelconfig.Gateway()
	if err != nil {
		log.Fatal(err)
	}
	rt, err := wire.RealtimeEnvironment()
	if err != nil {
		log.Fatal(err)
	}
	const addr = "127.0.0.1:8790"
	speech := audio.New()
	handler := wire.Server{Realtime: rt, Model: m, ASR: speech, Voice: os.Getenv("MINISKYDIVE_TTS_VOICE"), Host: addr, Token: token, AllowDrive: *allow, Profile: vision.Profile(os.Getenv("MINISKYDIVE_PROFILE"))}
	if speech.Info().TTS != "" {
		handler.TTS = speech
	}
	srv := http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	log.Printf("Listening on %s/v1/session", addr)
	log.Fatal(srv.ListenAndServe())
}
