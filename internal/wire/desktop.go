// SPDX-License-Identifier: Apache-2.0
// Adapter for the in-process Wails client. No listener or local WebSocket.
package wire

import (
	"miniskydive-go/agent"
	"net/url"
)

func (c *RealtimeConfig) Host() string {
	if c == nil {
		return ""
	}
	u, err := url.Parse(c.URL)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// The agent's watcher is the sole capture owner. Publish immutable frames
// here so that live video never races a CDP read or the desktop input guard.
type DesktopTurn struct{ *liveTurn }

func (c *RealtimeConfig) Desktop(slow agent.Model, pcm chan []byte, transcript func(string, bool)) *DesktopTurn {
	t := newTarget(func(kind string, d data) error {
		if kind == "live.transcript" && transcript != nil {
			transcript(d["text"].(string), d["final"].(bool))
		}
		return nil
	})
	return &DesktopTurn{&liveTurn{cfg: *c, Model: slow, pcm: pcm, target: t}}
}
func (d *DesktopTurn) ObserveFrame(f agent.Frame) {
	d.target.mu.Lock()
	d.target.frame = f
	d.target.mu.Unlock()
}
func (d *DesktopTurn) Close() { d.close() }
