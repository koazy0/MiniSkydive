package agent

import "testing"

func TestStreamedDSML(t *testing.T) {
	var d Decoder
	var calls []string
	emit := func(a Action) error { calls = append(calls, a.String()); return nil }
	for _, s := range []string{`<｜DSML｜function_calls>
<｜DSML｜invoke name="click">
<｜DSML｜parameter name="x">0.5</｜DSML｜parameter>
<｜DSML｜param`, `eter name="y">0.25</｜DSML｜parameter>
</｜DSML｜invoke>
</｜DSML｜function_calls>
`, `<|DSML|invoke name='say'><|DSML|parameter name='text'>确认</|DSML|parameter></|DSML|invoke>`} {
		if err := d.Feed(s, emit); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Finish(emit); err != nil || len(calls) != 2 || calls[0] != "click 500 250" || calls[1] != "say \"确认\"" {
		t.Fatal(calls, err)
	}
	for _, s := range []string{`<|DSML|invoke name="click">`, `<|DSML|invoke name="click"><|DSML|parameter name="x">42</|DSML|parameter></|DSML|invoke>`, `<|DSML|invoke name="run_bash"></|DSML|invoke>`} {
		d = Decoder{}
		if d.Feed(s, emit) == nil && d.Finish(emit) == nil {
			t.Fatal("invalid invocation accepted")
		}
	}
	if len(calls) != 2 {
		t.Fatal(calls)
	}
}
