// SPDX-License-Identifier: Apache-2.0
//go:build windows

package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"miniskydive-go/agent"
)

var invalidWebsite = errors.New("请填写网页地址，例如 www.youtube.com。")

func websiteAddress(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 4096 {
		return nil, invalidWebsite
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	if !agent.WebURL(raw) {
		return nil, invalidWebsite
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
		return nil, invalidWebsite
	}
	if n := u.Port(); n != "" {
		port, err := strconv.Atoi(n)
		if err != nil || port < 1 || port > 65535 {
			return nil, invalidWebsite
		}
	}
	return u, nil
}

// Only allow a routine HTTPS upgrade or a www redirect. A login redirect to
// another site requires an explicit choice from the live tab list.
func sameWebsite(dest *url.URL, origin string) bool {
	got, err := url.Parse(origin)
	if err != nil || got.User != nil || (got.Scheme != dest.Scheme && !(dest.Scheme == "http" && got.Scheme == "https")) {
		return false
	}
	host := func(u *url.URL) string { return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") }
	port := func(u *url.URL) string {
		p := u.Port()
		if u.Scheme == "https" && p == "443" || u.Scheme == "http" && p == "80" {
			return ""
		}
		return p
	}
	return host(got) == host(dest) && port(got) == port(dest)
}

// OpenWebsite is invoked by the user's address form only. The typed address
// never becomes a command-line argument. Pin selection to the new target ID.
func OpenWebsite(parent context.Context, kind string, port int, raw string) (Tab, error) {
	dest, err := websiteAddress(raw)
	if err != nil {
		return Tab{}, err
	}
	if kind != "chrome" && kind != "msedge" {
		return Tab{}, errors.New("请选择 Chrome 或 Edge。")
	}
	if port < 1024 || port > 65535 {
		return Tab{}, errors.New("请检查浏览器端口。")
	}
	ctx, cancel := context.WithTimeout(parent, 22*time.Second)
	defer cancel()
	var version struct{ WebSocketDebuggerURL string }
	if get(ctx, port, "version", &version) != nil {
		if err := ctx.Err(); err != nil {
			return Tab{}, err
		}
		if err := Launch(ctx, kind, port); err != nil {
			return Tab{}, err
		}
		if get(ctx, port, "version", &version) != nil {
			return Tab{}, ErrUnavailable
		}
	}
	if _, err := validatedSocket(port, version.WebSocketDebuggerURL); err != nil {
		return Tab{}, err
	}

	endpoint := fmt.Sprintf("http://127.0.0.1:%d/json/new?%s", port, url.QueryEscape(dest.String()))
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, nil)
	if err != nil {
		return Tab{}, invalidWebsite
	}
	res, err := client.Do(req)
	if err != nil {
		return Tab{}, errors.New("没能打开新标签页，请检查浏览器是否还在运行。")
	}
	var created struct{ ID, Type string }
	err = json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&created)
	res.Body.Close()
	if err != nil || res.StatusCode != http.StatusOK || created.ID == "" || created.Type != "page" {
		return Tab{}, errors.New("浏览器没能打开这个网址。请在浏览器里打开，再从下方选择。")
	}
	return waitForTab(ctx, port, created.ID, dest)
}

func waitForTab(parent context.Context, port int, id string, dest *url.URL) (Tab, error) {
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	ticker := time.NewTicker(180 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if parent.Err() != nil && errors.Is(parent.Err(), context.Canceled) {
				return Tab{}, parent.Err()
			}
			return Tab{}, errors.New("网页还没打开。请检查网址和网络，加载完成后可直接点下方的网页。")
		case <-ticker.C:
			tabs, e := List(ctx, port)
			if e != nil {
				continue
			}
			for _, tab := range tabs {
				if tab.ID != id {
					continue
				}
				if !sameWebsite(dest, tab.Origin) {
					return Tab{}, errors.New("这个网址跳到了其他网站，请在下方选择要使用的网页。")
				}
				summary, e := Inspect(ctx, port, tab)
				if e != nil {
					break
				}
				tab.Title = strings.TrimSpace(summary.Title)
				if tab.Title == "" {
					tab.Title = tab.Origin
				}
				return tab, nil
			}
		}
	}
}
