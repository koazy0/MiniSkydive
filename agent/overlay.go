// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiG-NJU/MiniSkydive actions/parser.py. See NOTICE.

package agent

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Ink is an annotation in the model frame's coordinate system. It is never
// dispatched as keyboard input or a physical pointer gesture.
type Ink struct {
	Angle      int     `json:"angle,omitempty"`
	Background string  `json:"bg,omitempty"`
	Points     []Point `json:"points,omitempty"`
	RadiusX    int     `json:"rx,omitempty"`
	RadiusY    int     `json:"ry,omitempty"`
	Text       string  `json:"text,omitempty"`
	Color      string  `json:"color"`
	Width      int     `json:"width"`
	TTL        int     `json:"ttl"`
}

func parseInk(op, rest string) (Action, error) {
	ink := &Ink{TTL: 4000, Width: 4, Color: "coral"}
	if op == "marker" {
		ink.Width = 18
		ink.Color = "gold"
	}
	a := Action{Op: op, Ink: ink}
	fields := strings.Fields(rest)
	if op == "clear" {
		if len(fields) > 0 {
			return Action{}, ErrSyntax
		}
		return a, nil
	}
	for len(fields) > 0 {
		key, value, ok := strings.Cut(fields[len(fields)-1], "=")
		if !ok || strings.Contains(value, "\"") {
			break
		}
		fields = fields[:len(fields)-1]
		v, err := strconv.Atoi(value)
		switch key {
		case "bg":
			if op != "label" || (value != "on" && value != "off") {
				return Action{}, ErrSyntax
			}
			ink.Background = value
		case "ttl":
			if err != nil || v < 200 || v > 30000 {
				return Action{}, ErrSyntax
			}
			ink.TTL = v
		case "width":
			if err != nil || v < 1 || v > 48 {
				return Action{}, ErrSyntax
			}
			ink.Width = v
		case "color":
			switch value {
			case "coral", "rose", "sky", "mint", "gold", "white", "ink", "black", "violet", "amber":
				ink.Color = value
			default:
				return Action{}, ErrSyntax
			}
		default:
			return Action{}, ErrSyntax
		}
	}
	if op == "caption" || op == "label" {
		n := 0
		if op == "label" {
			n = 2
		}
		if len(fields) <= n || json.Unmarshal([]byte(strings.Join(fields[n:], " ")), &ink.Text) != nil || strings.TrimSpace(ink.Text) == "" || len(ink.Text) > 512 {
			return Action{}, ErrSyntax
		}
		fields = fields[:n]
	}
	vals := make([]int, 0, len(fields))
	for _, v := range fields {
		n, err := strconv.Atoi(strings.Trim(v, "(),[]"))
		if op == "ellipse" && len(vals) == 4 && err == nil && n >= -360 && n <= 360 && len(fields) == 5 {
			ink.Angle = n
			break
		}
		if err != nil || n < 0 || n > 10000 {
			return Action{}, ErrSyntax
		}
		vals = append(vals, n)
	}
	switch op {
	case "circle", "ellipse":
		if op == "circle" && len(vals) != 3 || op == "ellipse" && len(vals) != 4 {
			return Action{}, ErrSyntax
		}
		ink.RadiusX = vals[2]
		ink.RadiusY = vals[len(vals)-1]
		if ink.RadiusX < 1 || ink.RadiusY < 1 || ink.RadiusX > 2000 || ink.RadiusY > 2000 {
			return Action{}, ErrSyntax
		}
		vals = vals[:2]
	case "pen", "marker":
		if len(vals) < 4 || len(vals)%2 != 0 || len(vals) > 256 {
			return Action{}, ErrSyntax
		}
	case "label", "caption":
	default:
		return Action{}, ErrSyntax
	}
	for i := 0; i < len(vals); i += 2 {
		ink.Points = append(ink.Points, Point{vals[i], vals[i+1]})
	}
	return a, nil
}

func (a Action) inkString() string {
	if a.Op == "clear" {
		return "clear"
	}
	var b strings.Builder
	b.WriteString(a.Op)
	for _, p := range a.Ink.Points {
		fmt.Fprintf(&b, " %d %d", p.X, p.Y)
	}
	if a.Op == "circle" {
		fmt.Fprintf(&b, " %d", a.Ink.RadiusX)
	}
	if a.Op == "ellipse" {
		fmt.Fprintf(&b, " %d %d", a.Ink.RadiusX, a.Ink.RadiusY)
	}
	if a.Ink.Angle != 0 {
		fmt.Fprintf(&b, " %d", a.Ink.Angle)
	}
	if a.Ink.Text != "" {
		v, _ := json.Marshal(a.Ink.Text)
		b.WriteString(" ")
		b.Write(v)
	}
	if a.Ink.Background != "" {
		fmt.Fprintf(&b, " bg=%s", a.Ink.Background)
	}
	fmt.Fprintf(&b, " color=%s width=%d ttl=%d", a.Ink.Color, a.Ink.Width, a.Ink.TTL)
	return b.String()
}
