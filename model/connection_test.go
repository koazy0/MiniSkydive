package model

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFirstTextProbe(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/responses" || bytes.Contains(b, []byte("input_image")) || !bytes.Contains(b, []byte("Reply with OK")) {
			t.Error("unexpected probe payload")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"OK\"}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
			t.Error("stream not cancelled")
		}
	}))
	defer srv.Close()
	g, e := Connect(Options{BaseURL: srv.URL + "/v1", Protocol: Responses, Name: "local"})
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := g.CheckConnection(ctx); err != nil || calls.Load() != 1 {
		t.Fatal(err, calls.Load())
	}
}

func TestSilentProbeAndCancellation(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), 350*time.Millisecond)
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, ": heartbeat\n\n")
			w.(http.Flusher).Flush()
			if !timeout {
				cancel()
			}
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
				t.Error("request not cancelled")
			}
		}))
		g, _ := Connect(Options{BaseURL: s.URL + "/v1", Name: "local", Protocol: Chat})
		err := g.CheckConnection(ctx)
		if !errors.Is(err, ctx.Err()) || err == nil {
			t.Fatal(err, ctx.Err())
		}
		cancel()
		s.Close()
	}
}
func TestHTTPFailureIsPrivate(t *testing.T) {
	const private = "secret-user-data"
	g, _ := Connect(Options{BaseURL: "https://example.invalid/v1", Protocol: Responses, Name: "test"})
	g.FastModel.(*Client).http.Transport = transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"ResponseInputImageParam.detail missing; secret-user-data"}}`))}, nil
	})
	err := g.CheckConnection(t.Context())
	if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "图片") || strings.Contains(err.Error(), private) {
		t.Fatal(err)
	}
}
