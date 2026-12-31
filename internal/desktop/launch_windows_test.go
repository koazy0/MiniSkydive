//go:build windows

// SPDX-License-Identifier: Apache-2.0
package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"miniskydive-go/agent"
)

func TestInstalledLaunchTargets(t *testing.T) {
	apps := AvailableApps()
	t.Log("Available:", apps, "Browser:", defaultBrowser())
	for _, app := range apps {
		path, err := applicationPath(app)
		if err != nil || path == "" {
			t.Fatal(app, path, err)
		}
	}
	if d := defaultBrowser(); d != "" && !slices.Contains(apps, d) {
		t.Fatal("missing default", d)
	}
	if _, err := applicationPath("unknown.exe"); !errors.Is(err, agent.ErrDenied) {
		t.Fatal(err)
	}
	n := &native{}
	_, b := n.configureLaunch("打开chrome 在youtube 看看最新动态")
	if b != "Google Chrome" || n.browser != b {
		t.Fatal("missing explicit browser", b)
	}
	n.configureLaunch("打开youtube")
	if n.browser != "" {
		t.Fatal("overrode the OS URL handler")
	}
}

func TestOnlyExpectedExecutable(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "chrome.exe")
	if err := os.WriteFile(file, []byte("not executed"), 0600); err != nil {
		t.Fatal(err)
	}
	if !usableExecutable(file, "chrome.exe") || usableExecutable(file, "msedge.exe") || usableExecutable("chrome.exe", "chrome.exe") || usableExecutable(file+" --new-window", "chrome.exe") || usableExecutable(dir, filepath.Base(dir)) {
		t.Fatal("app path validation")
	}
}
