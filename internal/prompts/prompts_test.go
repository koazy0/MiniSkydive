package prompts

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestPinnedTemplates(t *testing.T) {
	var expected map[string]string
	b, e := os.ReadFile("testdata/sha256.json")
	if e != nil || json.Unmarshal(b, &expected) != nil || len(expected) != 17 {
		t.Fatal(e)
	}
	check := func(key, body string) {
		if fmt.Sprintf("%x", sha256.Sum256([]byte(body))) != expected[key] {
			t.Errorf("pinned bytes changed: %s", key)
		}
	}
	check("realtime", Realtime())
	for _, p := range []string{"macos", "linux", "windows", "android"} {
		for n := range 2 {
			for w := range 2 {
				check(fmt.Sprintf("%s/%d/%d", p, n, w), System(p, n == 1, w == 1))
			}
		}
	}
}
func TestDynamic(t *testing.T) {
	v := Turn{Step: 1, Limit: 36, Burst: 2, BurstLimit: 12, Initial: true, Goal: "{step}", Source: "text"}
	check := func(body string, want ...string) {
		for _, s := range want {
			if !strings.Contains(body, s) {
				t.Fatalf("missing %s in %s", s, body)
			}
		}
		if strings.Contains(strings.ReplaceAll(body, "{step}", ""), "{") {
			t.Fatal(body)
		}
	}
	check(v.Fast(), "[MODE: FAST_ACTION]", "User request (text): {step}", "Step: 1/36", "Emit exactly")
	v.Initial = false
	check(v.Fast(), "New user request", "Step: 1/36")
	v.Source = "voice_partial"
	check(v.Fast(), "Trigger: partial_speech", "safe action")
	v.Source = "screen_watch"
	v.Ratio = .125
	v.Watches = []string{"download", "compile"}
	check(v.Fast(), "changed_area=12.5%", "- download\n- compile", "no proactive assistance")
	v.Step = 2
	v.Source = "text"
	check(v.Fast(), "Previous action", "fast 2/12", "Emit exactly")
	v.FromPlanner = true
	v.Plan = "pick 1"
	check(v.Fast(), "Execute the planner's next_action_plan: pick 1", "Emit exactly")
	check(v.Review(), "[MODE: LOW_THINK_REFLECT]", "Actions executed", "Return strict JSON")
	check(v.Recall(), "[MODE: LOW_THINK_REFLECT]", "RECALLED HISTORY")
	check(v.Shell(), "[MODE: LOW_THINK_REFLECT]", "BASH TOOL RESULT")
	check(v.Cleanup(), "[MODE: LOW_THINK_STATE_CLEANUP]", "should_keep_watching.")
	check(Rescue("discard"+strings.Repeat("中", 2000)), "[Completed reasoning excerpt]\n中", "next_action_plan.")
}
