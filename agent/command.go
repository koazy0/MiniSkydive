// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiG-NJU/MiniSkydive actions/parser.py. See NOTICE.

package agent

import (
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

type Point struct{ X, Y int }

func allowedKey(key string) bool {
	switch key {
	case "enter", "tab", "escape", "backspace", "space", "up", "down", "left", "right", "home", "end", "pageup", "pagedown", "ctrl+a", "shift+tab":
		return true
	}
	return false
}

func spatial(op, rest string) (Action, error) {
	fields := strings.Fields(rest)
	if op == "click" && len(fields) == 3 {
		switch fields[2] {
		case "middle":
			op = "middle_click"
		case "right":
			op = "right_click"
		case "left":
		default:
			return Action{}, ErrSyntax
		}
		fields = fields[:2]
	}
	want := 2
	if op == "drag" || op == "scroll" {
		want = 4
	}
	if len(fields) != want {
		return Action{}, ErrSyntax
	}
	nums := [4]int{}
	for i, p := range fields {
		v, e := strconv.ParseFloat(strings.Trim(p, "(),[]"), 64)
		if e != nil || math.IsNaN(v) || v < -1000 || v > 10000 {
			return Action{}, ErrSyntax
		}
		if op != "scroll" || i < 2 {
			q := fields[i^1]
			other, err := strconv.ParseFloat(strings.Trim(q, "(),[]"), 64)
			if v < 0 {
				return Action{}, ErrSyntax
			}
			if err == nil && strings.Contains(p, ".") && strings.Contains(q, ".") && other >= 0 && other <= 1 && v <= 1 {
				v *= 1000
			}
		}
		n := int(math.RoundToEven(v))
		if n < -1000 || n > 10000 {
			return Action{}, ErrSyntax
		}
		if op == "scroll" && i >= 2 {
			if n > 1000 {
				return Action{}, ErrSyntax
			}
		} else if n < 0 {
			return Action{}, ErrSyntax
		}
		nums[i] = n
	}
	a := Action{Op: op, Point: &Point{nums[0], nums[1]}}
	if op == "drag" {
		a.End = &Point{nums[2], nums[3]}
	}
	if op == "scroll" {
		a.Delta = &Point{nums[2], nums[3]}
		if nums[2] == 0 && nums[3] == 0 {
			return Action{}, ErrSyntax
		}
	}
	return a, nil
}

func WebURL(value string) bool {
	u, e := url.ParseRequestURI(value)
	if e != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return false
	}
	return !strings.ContainsAny(value, "\\\"<>") && strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0
}
func (a Action) Validate(f Frame) error {
	if a.Op == "stroke" {
		if len(f.JPEG) == 0 || a.Ink != nil || len(a.Path) < 2 || len(a.Path) > maxPoints || a.Point == nil || a.End == nil || *a.Point != a.Path[0] || *a.End != a.Path[len(a.Path)-1] {
			return ErrSyntax
		}
		for _, p := range a.Path {
			if p.X < 0 || p.Y < 0 || p.X >= f.Width || p.Y >= f.Height {
				return ErrSyntax
			}
		}
		return nil
	}
	if len(a.Path) > 0 {
		return ErrSyntax
	}
	if a.Op == "open_url" || a.Op == "open_app" {
		if !f.AllowLaunch || a.Ink != nil || a.Point != nil {
			return ErrDenied
		}
		if a.Op == "open_url" && WebURL(a.Value) {
			return nil
		}
		if a.Op == "open_app" && knownApp(a.Value) {
			if f.Origin == "windows-desktop" && !windowsApp(a.Value) {
				return ErrDenied
			}
			return nil
		}
		return ErrSyntax
	}
	if a.Ink != nil {
		for _, p := range a.Ink.Points {
			if len(f.JPEG) == 0 || p.X < 0 || p.Y < 0 || p.X >= f.Width || p.Y >= f.Height {
				return ErrSyntax
			}
		}
		return nil
	}
	if a.Point != nil {
		if len(f.JPEG) == 0 {
			return ErrDenied
		}
		for _, p := range []*Point{a.Point, a.End} {
			if p != nil && (p.X < 0 || p.Y < 0 || p.X >= f.Width || p.Y >= f.Height) {
				return ErrSyntax
			}
		}
		switch a.Op {
		case "drag":
			if a.End != nil {
				return nil
			}
		case "scroll":
			if a.Delta != nil {
				return nil
			}
		case "click", "double_click", "right_click", "middle_click", "move":
			return nil
		}
		return ErrSyntax
	}
	switch a.Op {
	case "press", "hotkey":
		if allowedKey(a.Value) {
			return nil
		}
	case "scroll":
		if a.Target != 0 && a.Target >= -1000 && a.Target <= 1000 {
			return nil
		}
	case "select":
		if c, ok := f.Control(a.Target); ok && c.Role == "combobox" && a.Value != "" {
			count := 0
			for _, label := range f.Options[a.Target] {
				if label == a.Value {
					count++
				}
			}
			if count == 1 {
				return nil
			}
		}
	case "click", "double_click", "right_click", "move", "type":
		if a.Op == "type" && a.Target == 0 {
			return nil
		}
		if c, ok := f.Control(a.Target); ok && (a.Op != "type" || c.Role == "textbox") {
			return nil
		}
	}
	return ErrSyntax
}
