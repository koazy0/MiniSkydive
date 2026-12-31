package modelconfig

import (
	"miniskydive-go/model"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("MINISKYDIVE_BASE_URL", "https://old.example.org/v1")
	t.Setenv("MINISKYDIVE_MODEL", "old")
	t.Setenv("MINISKYDIVE_PROTOCOL", "responses")
	t.Setenv("MINISKYDIVE_API_KEY", "environment-only")
	t.Setenv("MINISKYDIVE_DIALECT", "")
	a, e := Load(path)
	if e != nil || a.Key != "environment-only" || a.Protocol != model.Responses {
		t.Fatal("legacy environment", e)
	}
	doc, err := os.ReadFile("../../config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, doc, 0600); err != nil {
		t.Fatal(err)
	}
	o, e := Load(path)
	if e != nil || o.Name != "your-model" || o.Key != "" || o.Protocol != model.Chat {
		t.Fatal("profile isolation", e)
	}
	o.Protocol = model.Anthropic
	if err = Save(path, o); err != nil {
		t.Fatal(err)
	}
	a, e = Load(path)
	if e != nil || a.Protocol != model.Anthropic {
		t.Fatal(e)
	}
	for _, bad := range []string{"model:\n  name: a\n  base_url: https://host/v1\n  typo: dont-show-me", "model: {}\n---\nmodel: {}", "model:\n  name: a\n  name: b"} {
		if err = os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = Load(path); err == nil || strings.Contains(err.Error(), "dont-show-me") {
			t.Fatal("invalid YAML or leaked secret")
		}
	}
}
