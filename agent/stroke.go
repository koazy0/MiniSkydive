// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiG-NJU/MiniSkydive actions/parser.py. See NOTICE.
package agent

import (
	"math"
	"strconv"
	"strings"
)

const maxPoints = 256

func stroke(path []Point) Action {
	return Action{Op: "stroke", Point: &path[0], End: &path[len(path)-1], Path: path}
}
func parsePath(op, rest string) (Action, error) {
	fields := strings.FieldsFunc(rest, func(r rune) bool { return strings.ContainsRune(",;()[] \t", r) })
	if len(fields) > 2*maxPoints {
		return Action{}, ErrSyntax
	}
	vals := make([]int, len(fields))
	for i, v := range fields {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.Abs(f) > 10000 || f < 0 && (op != "ellipse" || i != 4) {
			return Action{}, ErrSyntax
		}
		vals[i] = int(math.RoundToEven(f))
	}
	n := len(vals)
	if op != "circle" && op != "ellipse" {
		if n < 4 || n%2 != 0 {
			return Action{}, ErrSyntax
		}
		var path []Point
		for i := 0; i < n; i += 2 {
			path = append(path, Point{vals[i], vals[i+1]})
		}
		return stroke(path), nil
	}
	if op == "circle" && (n < 3 || n > 4) || op == "ellipse" && (n < 4 || n > 6) {
		return Action{}, ErrSyntax
	}
	cx, cy, rx, ry := vals[0], vals[1], vals[2], vals[2]
	angle, count := 0., 36
	if op == "ellipse" {
		ry = vals[3]
		if n >= 5 {
			angle, _ = strconv.ParseFloat(fields[4], 64)
		}
		if n == 6 {
			count = vals[5]
		}
	} else if n == 4 {
		count = vals[3]
	}
	if rx < 1 || ry < 1 || rx > 2000 || ry > 2000 {
		return Action{}, ErrSyntax
	}
	count = min(72, max(12, count))
	return stroke(ellipsePoints(cx, cy, rx, ry, angle, count)), nil
}
func ellipsePoints(cx, cy, rx, ry int, angle float64, count int) []Point {
	sn, cs := math.Sincos(angle * math.Pi / 180)
	path := make([]Point, count+1)
	for i := 0; i < count; i++ {
		y, x := math.Sincos(2 * math.Pi * float64(i) / float64(count))
		x *= float64(rx)
		y *= float64(ry)
		path[i] = Point{cx + int(math.RoundToEven(x*cs-y*sn)), cy + int(math.RoundToEven(x*sn+y*cs))}
	}
	path[count] = path[0]
	return path
}

// Never hold a physical button while waiting for another model token or user
// confirmation. Dispatch the completed path once, or nothing on interruption.
func (p *Decoder) gesture(line string, emit func(Action) error) (bool, error) {
	op, rest, _ := strings.Cut(line, " ")
	op = strings.ToLower(op)
	if op != "mouse_down" && op != "mouse_up" && p.held == nil {
		return false, nil
	}
	if op != "mouse_down" && op != "move" && op != "mouse_up" || (op == "mouse_down") != (p.held == nil) || len(p.held) >= maxPoints {
		return true, ErrSyntax
	}
	a, err := spatial("move", rest)
	if err != nil {
		return true, err
	}
	p.held = append(p.held, *a.Point)
	if op != "mouse_up" {
		return true, nil
	}
	path := p.held
	p.held = nil
	return true, emit(stroke(path))
}
func (a Action) InkPath() []Point {
	if a.Ink == nil {
		return nil
	}
	if (a.Op == "circle" || a.Op == "ellipse") && len(a.Ink.Points) > 0 {
		center := a.Ink.Points[0]
		return ellipsePoints(center.X, center.Y, a.Ink.RadiusX, a.Ink.RadiusY, float64(a.Ink.Angle), 24)
	}
	return a.Ink.Points
}
