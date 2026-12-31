//go:build integration

package cdplab

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"miniskydive-go/agent"
	"miniskydive-go/internal/assistant"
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
	t.Setenv("MINISKYDIVE_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("MINISKYDIVE_PROTOCOL", "chat_completions")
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

func TestWindowAutomaticAndManualApproval(t *testing.T) {
	var prompts, calls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			calls.Add(1)
		}
		scripted(w, r)
	}))
	defer mock.Close()
	t.Setenv("MINISKYDIVE_CONFIG", t.TempDir()+"/config.yaml")
	t.Setenv("MINISKYDIVE_PROTOCOL", "chat_completions")
	t.Setenv("MINISKYDIVE_BASE_URL", mock.URL+"/v1")
	t.Setenv("MINISKYDIVE_MODEL", "cdp-fixture")
	t.Setenv("MINISKYDIVE_REFLECT_MODEL", "")
	t.Setenv("MINISKYDIVE_API_KEY", "")
	t.Setenv("MINISKYDIVE_DIALECT", "openai")
	t.Setenv("MINISKYDIVE_REALTIME_DESKTOP", "")
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	lab, err := Start(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := lab.Close(); err != nil {
			t.Error(err)
		}
	}()
	var svc *assistant.Service
	svc = assistant.WithWindow(func(u assistant.Update) {
		if u.Confirm != "" {
			prompts.Add(1)
			svc.Answer(u.ID, u.Ticket, false)
		}
	}, func() uintptr { return 0 })
	defer svc.ServiceShutdown()
	_, err = svc.SubmitTask(ctx, "manual", "填写工单", lab.Port, lab.Tab, false, false, "text", true)
	if !errors.Is(err, agent.ErrDenied) || prompts.Load() != 1 || calls.Load() != 0 {
		t.Fatalf("manual: err=%v prompts=%d calls=%d", err, prompts.Load(), calls.Load())
	}
	prompts.Store(0)
	reply, err := svc.Submit(ctx, "auto", "填写工单", lab.Port, lab.Tab, false, false, "text")
	if err != nil || reply.Message != "已核对本机测试工单" || prompts.Load() != 0 || calls.Load() != 5 {
		t.Fatalf("auto: err=%v reply=%v prompts=%d calls=%d", err, reply, prompts.Load(), calls.Load())
	}
}
