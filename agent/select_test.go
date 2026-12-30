package agent

import "testing"

func TestSelectExactUniqueLabel(t *testing.T) {
	f := Frame{Controls: []Control{{1, "combobox", "地区"}, {2, "textbox", "备注"}}, Options: map[int][]string{1: {"上海", "北京", "上海"}}}
	a, err := Parse(`select 1 "北京"`)
	if err != nil || a.Validate(f) != nil || a.String() != `select 1 "北京"` {
		t.Fatal(a, err)
	}
	for _, s := range []string{`select "北京"`, `select 1 "上海"`, `select 1 "北"`, `select 2 "北京"`, `select 0 "北京"`, `select 1 "北京" click 2`} {
		if a, e := Parse(s); e == nil && a.Validate(f) == nil {
			t.Fatal("invalid selection", s)
		}
	}
}
