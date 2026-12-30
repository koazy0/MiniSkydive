package wire

import (
	"errors"

	"miniskydive-go/agent"
)

// Keep only actionable user requests within one connection. A reactivation
// gets a new run and fresh approvals. Read-only tasks must remain read-only.
type task struct {
	id, title string
	source    agent.Source
	closed    bool
}

func (p *peer) remember(r *task) {
	if len(p.tasks) == 32 {
		copy(p.tasks, p.tasks[1:])
		p.tasks = p.tasks[:31]
	}
	p.tasks = append(p.tasks, r)
}

func (p *peer) transition(kind, id string) error {
	p.mu.Lock()
	var found *task
	for _, r := range p.tasks {
		if r.id == id {
			found = r
			break
		}
	}
	if found == nil {
		p.mu.Unlock()
		return errors.New("unknown session task")
	}
	if kind == "task.activate" {
		p.stopLocked()
		if found.source == agent.Voice && p.realtime {
			p.mu.Unlock()
			return errors.New("repeat voice input to start a new turn")
		}
		p.launch(found.title, found.source)
		p.mu.Unlock()
		p.interruptAudio("task_activate")
		return nil
	}
	found.closed = true
	if p.runID == id {
		p.stopLocked()
	}
	p.mu.Unlock()
	state := "stopped"
	if kind == "task.finish" {
		state = "done"
	}
	return p.target.send("task.updated", data{"task_id": id, "state": state, "title": found.title})
}

// Both the TTS acknowledgement and interruption signals are consumed on the
// single reader goroutine, separate from transcription and generation jobs.
func (p *peer) interruptAudio(reason string) {
	p.speechMu.Lock()
	defer p.speechMu.Unlock()
	pending := p.speechCancel != nil
	if pending {
		p.speechCancel()
		p.speechCancel = nil
	}
	if !p.speaking && !pending {
		return
	}
	p.speaking = false
	_ = p.target.send("tts.stop", data{"reason": reason})
}
