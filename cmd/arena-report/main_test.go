package main

import (
	"strings"
	"testing"
)

const base = `"version":"0.5","id":"desk","lang":"zh","role":"agent","seed":"test","edition":"classic"`
const single = `{` + base + `,"mode":"single","key":"k","level":1,"score":600,"voided":false,"pass":true}`

func TestRoundAndSeries(t *testing.T) {
	a, e := parse(strings.NewReader(single))
	if e != nil {
		t.Fatal(e)
	}
	r := strings.Replace(single, "single", "ladder", 1)
	skipped := strings.Replace(r, "false", "true", 1)
	b, e := parse(strings.NewReader(`{` + base + `,"mode":"ladder","rounds":[` + r + "," + skipped + `]}`))
	if e != nil {
		t.Fatal(e)
	}
	groups := summarize(append(a, b...))
	if len(groups) != 2 || groups[0].Voided != 1 || groups[0].Valid != 1 || groups[0].Passed != 1 || *groups[0].Average != 600 {
		t.Fatal(groups)
	}
	if summarize(b[1:])[0].Average != nil {
		t.Fatal("voided round counted")
	}
}

func TestInvalidReports(t *testing.T) {
	for _, raw := range []string{"{}", single + single, strings.Replace(single, "600", "1001", 1), strings.Replace(single, "true", "null", 1), strings.Replace(single, "0.5", "0.6", 1)} {
		if _, err := parse(strings.NewReader(raw)); err == nil {
			t.Fatal(raw)
		}
	}
}
