package agent

import (
	"context"
	"testing"
)

func TestOverlayRoundtripAndNoReview(t *testing.T) {
	f := Frame{Width: 800, Height: 600, JPEG: []byte{1}}
	for _, v := range []string{`label 12 25 "选中这里" color=sky`, "clear", "pen 0 0 18 19 width=5", "circle 30 40 20", "ellipse 120 120 10 20", "ellipse 20 10 8 4 -45 color=ink", `label 10 10 "你好" bg=off`, "marker 1 1 2 2", "caption \"中文 标签\""} {
		a, err := Parse(v)
		if err != nil || a.Validate(f) != nil {
			t.Fatal(v, err)
		}
		b, err := Parse(a.String())
		if err != nil || a.String() != b.String() {
			t.Fatal(b, err)
		}
	}
	for _, bad := range []string{"circle 0 0 0", "pen 1 2 3", "label 1 2 bad", "marker 4 5 6 7 color=url()", "clear all", "caption \"x\" ttl=99999"} {
		if _, err := Parse(bad); err == nil {
			t.Fatal(bad)
		}
	}
	model := &fake{}
	model.stream = func(ctx context.Context, s State, emit func(string) error) error {
		return emit("caption \"演示\"\ndone\n")
	}
	model.review = func(State) Decision { t.Fatal("overlay triggered slow path"); return Decision{} }
	if _, err := Run(t.Context(), "explain", model, model, Hooks{Approve: allow}); err != nil {
		t.Fatal(err)
	}
}
