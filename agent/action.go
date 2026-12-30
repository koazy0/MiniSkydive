// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiG-NJU/MiniSkydive actions/parser.py. See NOTICE.

// Package agent is the UI-independent, cancellable task loop.
package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type Action struct {
	Path   []Point `json:"path,omitempty"`
	Ink    *Ink    `json:"ink,omitempty"`
	Point  *Point  `json:"point,omitempty"`
	End    *Point  `json:"end,omitempty"`
	Delta  *Point  `json:"delta,omitempty"`
	Op     string  `json:"op"`
	Target int     `json:"target,omitempty"`
	Value  string  `json:"value,omitempty"`
}

func (a Action) String() string {
	if a.Op == "stroke" {
		var b strings.Builder
		b.WriteString("stroke")
		for _, p := range a.Path {
			fmt.Fprintf(&b, " %d %d", p.X, p.Y)
		}
		return b.String()
	}
	if a.Ink != nil {
		return a.inkString()
	}
	if a.Point != nil {
		s := fmt.Sprintf("%s %d %d", a.Op, a.Point.X, a.Point.Y)
		for _, p := range []*Point{a.End, a.Delta} {
			if p != nil {
				s += fmt.Sprintf(" %d %d", p.X, p.Y)
			}
		}
		return s
	}
	switch a.Op {
	case "click", "move", "double_click", "right_click":
		return fmt.Sprintf("%s %d", a.Op, a.Target)
	case "type", "select":
		if a.Target == 0 {
			return fmt.Sprintf("type %q", a.Value)
		}
		return fmt.Sprintf("%s %d %q", a.Op, a.Target, a.Value)
	case "wait", "scroll":
		return fmt.Sprintf("%s %d", a.Op, a.Target)
	default:
		if a.Value == "" {
			return a.Op
		}
		if a.Op == "press" || a.Op == "hotkey" {
			return a.Op + " " + a.Value
		}
		return fmt.Sprintf("%s %q", a.Op, a.Value)
	}
}

var ErrSyntax = errors.New("invalid action or arguments")

const maxLine = 4096

func Parse(line string) (Action, error) {
	line = strings.TrimSpace(line)
	if len(line) > maxLine {
		return Action{}, ErrSyntax
	}
	op, rest, _ := strings.Cut(line, " ")
	op = strings.ToLower(op)
	rest = strings.TrimSpace(rest)
	switch op {
	case "double":
		op = "double_click"
	case "stroke", "path", "draw_path", "polyline":
		return parsePath(op, rest)
	case "circle", "ellipse":
		if !strings.Contains(rest, "=") {
			return parsePath(op, rest)
		}
		fallthrough
	case "pen", "marker", "label", "caption", "clear":
		return parseInk(op, rest)
	case "answer", "reply", "speak", "popup":
		op = "say"
	case "plan":
		op = "escalate"
	}
	a := Action{Op: op}
	if op == "noop" && rest == "" || op == "escalate" && rest == "" {
		return a, nil
	}
	if op == "press" || op == "hotkey" {
		a.Value = strings.ToLower(rest)
		if !allowedKey(a.Value) {
			return Action{}, ErrSyntax
		}
		return a, nil
	}
	if (op == "click" || op == "move" || op == "right_click" || op == "middle_click" || op == "double_click" || op == "scroll" || op == "drag") && len(strings.Fields(rest)) > 1 {
		return spatial(op, rest)
	}
	switch op {
	case "type", "select", "move", "click", "double_click", "right_click", "scroll", "wait":
		if op == "type" && strings.HasPrefix(rest, "\"") {
			break
		}
		id, text, _ := strings.Cut(rest, " ")
		n, err := strconv.Atoi(id)
		if err != nil {
			return Action{}, ErrSyntax
		}
		switch op {
		case "wait":
			if n < 1 || n > 3000 {
				return Action{}, ErrSyntax
			}
		case "scroll":
			if n == 0 || n < -1000 || n > 1000 {
				return Action{}, ErrSyntax
			}
		default:
			if n < 1 || n > 100 {
				return Action{}, ErrSyntax
			}
		}
		a.Target = n
		rest = strings.TrimSpace(text)
		if op != "type" && op != "select" {
			if rest != "" {
				return Action{}, ErrSyntax
			}
			return a, nil
		}
	case "done", "say", "escalate", "open_app", "open_url":
		if rest == "" && op == "done" {
			return a, nil
		}
	default:
		return Action{}, ErrSyntax
	}
	if (op == "say" || op == "done" || op == "escalate") && rest != "" && !strings.HasPrefix(rest, "\"") {
		if len(rest) >= 2 && strings.HasPrefix(rest, "“") && strings.HasSuffix(rest, "”") {
			rest = strings.TrimSuffix(strings.TrimPrefix(rest, "“"), "”")
		}
		b, _ := json.Marshal(rest)
		rest = string(b)
	}
	if !strings.HasPrefix(rest, "\"") || json.Unmarshal([]byte(rest), &a.Value) != nil || strings.TrimSpace(a.Value) == "" || len(a.Value) > 1500 || strings.ContainsRune(a.Value, 0) {
		return Action{}, ErrSyntax
	}
	if a.Op == "open_app" {
		a.Value = canonicalApp(a.Value)
	}
	if a.Op == "open_app" && !knownApp(a.Value) || a.Op == "open_url" && !WebURL(a.Value) {
		return Action{}, ErrSyntax
	}
	return a, nil
}

// Decoder never acts on a partial line. Finish is only called on a clean EOF.
type Decoder struct {
	tail, stateNote, dsml string
	held                  []Point
}

func (p *Decoder) Feed(chunk string, emit func(Action) error) error {
	for {
		part, left, complete := strings.Cut(chunk, "\n")
		if len(p.tail)+len(part) > maxLine {
			return ErrSyntax
		}
		p.tail += part
		if !complete {
			return nil
		}
		if err := p.line(emit); err != nil {
			return err
		}
		chunk = left
	}
}

func (p *Decoder) Finish(emit func(Action) error) error {
	if err := p.line(emit); err != nil {
		return err
	}
	if p.held != nil || p.dsml != "" {
		return ErrSyntax
	}
	return nil
}
func (p *Decoder) line(emit func(Action) error) error {
	line := strings.TrimSpace(p.tail)
	p.tail = ""
	if p.dsml != "" || strings.HasPrefix(line, "<｜DSML｜") || strings.HasPrefix(line, "<|DSML|") || strings.HasPrefix(line, "</｜DSML｜") || strings.HasPrefix(line, "</|DSML|") {
		return p.dsmlLine(line, emit)
	}
	if strings.HasPrefix(line, "# state:") {
		p.stateNote = short(line, 512)
	}
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "```") {
		return nil
	}
	if ok, err := p.gesture(line, emit); ok {
		return err
	}
	a, err := Parse(line)
	if err != nil {
		return err
	}
	return emit(a)
}
