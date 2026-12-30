//go:build integration

package cdplab

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestChromeSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	l, err := Start(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := l.Close(); err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(l.profile); !os.IsNotExist(err) {
			t.Error("profile left behind")
		}
	})
	var log bytes.Buffer
	err = l.Verify(ctx, &log)
	t.Log(log.String())
	if err != nil {
		t.Fatal(err)
	}
}

func TestConfiguredModelUsingLocalStandIn(t *testing.T) {
	var calls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			calls.Add(1)
		}
		scripted(w, r)
	}))
	defer mock.Close()
	t.Setenv("MINISKYDIVE_BASE_URL", mock.URL+"/v1")
	t.Setenv("MINISKYDIVE_MODEL", "cdp-fixture")
	t.Setenv("MINISKYDIVE_REFLECT_MODEL", "")
	t.Setenv("MINISKYDIVE_API_KEY", "")
	t.Setenv("MINISKYDIVE_DIALECT", "deepseek")
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	lab, e := Start(ctx, false)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := lab.Close(); e != nil {
			t.Error(e)
		}
	})
	var log bytes.Buffer
	if e = lab.VerifyModel(ctx, &log); e != nil {
		t.Fatal(e, log.String())
	}
	if calls.Load() != 5 {
		t.Fatalf("expected 4 fast turns and 1 review, got %d", calls.Load())
	}
}
