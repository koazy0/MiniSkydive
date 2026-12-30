// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiniSkydive actions/parser.py LineActionParser. See NOTICE.
package agent

import (
	"encoding/json"
	"regexp"
	"strings"
)

var invoke = regexp.MustCompile(`(?s)^<[｜|]DSML[｜|]\s*invoke\s+name=["']([A-Za-z_]+)["']\s*>(.*?)</[｜|]DSML[｜|]\s*invoke\s*>`)
var param = regexp.MustCompile(`(?s)^<[｜|]DSML[｜|]\s*parameter\s+name=["']([A-Za-z_]+)["'][^>]*>(.*?)</[｜|]DSML[｜|]\s*parameter\s*>`)
var wrapper = regexp.MustCompile(`^</?[｜|]DSML[｜|]\s*(?:function_calls|tool_calls)\s*>`)

// Accept only an entire invocation. Unknown parameters cannot inject another
// command: all values must pass through the ordinary typed parser.
func (p *Decoder) dsmlLine(line string, emit func(Action) error) error {
	if p.held != nil || len(line)+len(p.dsml) > 16384 {
		return ErrSyntax
	}
	p.dsml = strings.TrimSpace(p.dsml + line)
	for p.dsml != "" {
		if tag := wrapper.FindString(p.dsml); tag != "" {
			p.dsml = strings.TrimSpace(p.dsml[len(tag):])
			continue
		}
		m := invoke.FindStringSubmatch(p.dsml)
		if m == nil {
			p.dsml += "\n"
			return nil
		}
		a, err := decodeCall(strings.ToLower(m[1]), strings.TrimSpace(m[2]))
		if err != nil {
			return err
		}
		if err = emit(a); err != nil {
			return err
		}
		p.dsml = strings.TrimSpace(p.dsml[len(m[0]):])
	}
	return nil
}
func decodeCall(op, body string) (Action, error) {
	args := map[string]string{}
	var first string
	for body != "" {
		field := param.FindStringSubmatch(body)
		if field == nil {
			return Action{}, ErrSyntax
		}
		k, val := strings.ToLower(field[1]), strings.TrimSpace(field[2])
		if _, dup := args[k]; dup || strings.Contains(val, "DSML") {
			return Action{}, ErrSyntax
		}
		if len(args) == 0 {
			first = val
		}
		args[k] = val
		body = strings.TrimSpace(body[len(field[0]):])
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			if args[k] != "" {
				return args[k]
			}
		}
		return first
	}
	var values []string
	switch op {
	case "click", "right_click", "double_click", "move":
		values = []string{args["x"], args["y"]}
	case "drag":
		values = []string{args["x1"], args["y1"], args["x2"], args["y2"]}
	case "scroll":
		for _, k := range []string{"dx", "dy"} {
			if args[k] == "" {
				args[k] = "0"
			}
		}
		values = []string{args["x"], args["y"], args["dx"], args["dy"]}
	case "type", "say", "open_app", "open_url", "done", "escalate":
		val, _ := json.Marshal(get("text", "url", "app", "message"))
		return Parse(op + " " + string(val))
	case "press", "hotkey":
		values = []string{get("keys", "key")}
	case "wait":
		v := get("ms", "duration")
		if v == "" {
			v = "300"
		}
		values = []string{v}
	case "clear":
		if len(args) == 0 {
			return Parse("clear")
		}
		return Action{}, ErrSyntax
	default:
		return Action{}, ErrSyntax
	}
	for _, v := range values {
		if v == "" || strings.ContainsAny(v, " \n\r\t") {
			return Action{}, ErrSyntax
		}
	}
	return Parse(op + " " + strings.Join(values, " "))
}
