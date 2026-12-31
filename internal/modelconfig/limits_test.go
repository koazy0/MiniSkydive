// SPDX-License-Identifier: Apache-2.0
package modelconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProfileLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	put := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("model:\n  name: test\n  base_url: https://example.invalid/v1\n"+text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("")
	o, err := Load(path)
	if err != nil || o.FastMaxTokens != 4096 || o.ReflectMaxTokens != 16384 {
		t.Fatal("legacy limits", err)
	}
	put("  fast_max_tokens: 1212\n")
	o, err = Load(path)
	if err != nil || o.FastMaxTokens != 1212 || o.ReflectMaxTokens != 16384 {
		t.Fatal("partial defaults", err)
	}
	o.ReflectMaxTokens = 4500
	if err = Save(path, o); err != nil {
		t.Fatal(err)
	}
	a, err := Load(path)
	if err != nil || a.FastMaxTokens != 1212 || a.ReflectMaxTokens != 4500 {
		t.Fatal("round trip", err)
	}
	for _, invalid := range []string{"fast_max_tokens: -1", "reflect_max_tokens: 0", "fast_max_tokens: invalid", "fast_max_tokens: 1.5"} {
		put("  " + invalid + "\n")
		if _, err = Load(path); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
}
