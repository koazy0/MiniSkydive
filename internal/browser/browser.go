// Package browser 仅连接用户指定的本机 CDP 端口。任务结束后分离。
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

type Tab struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Origin string `json:"origin"`
}

type Summary struct {
	Title   string `json:"title"`
	Origin  string `json:"origin"`
	Buttons int    `json:"buttons"`
	Inputs  int    `json:"inputs"`
	Links   int    `json:"links"`
}

var (
	client = &http.Client{
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       3 * time.Second,
	}
	wsPath         = regexp.MustCompile("^/devtools/browser/[A-Za-z0-9-]+$")
	ErrChanged     = errors.New("标签页已关闭或来源已变化，请重新选择")
	ErrUnavailable = errors.New("未找到本机调试端口，请确认浏览器已授权并开启 CDP")
)

func get(ctx context.Context, port int, endpoint string, result any) error {
	if port < 1024 || port > 65535 {
		return errors.New("端口范围为 1024 到 65535")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/json/%s", port, endpoint), nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(result) != nil {
		return ErrUnavailable
	}
	return nil
}

func List(ctx context.Context, port int) ([]Tab, error) {
	var pages []struct{ Type, ID, Title, URL string }
	if err := get(ctx, port, "list", &pages); err != nil {
		return nil, err
	}
	tabs := make([]Tab, 0, len(pages))
	for _, p := range pages {
		u, err := url.Parse(p.URL)
		if p.Type != "page" || p.ID == "" || err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		tabs = append(tabs, Tab{ID: p.ID, Title: p.Title, Origin: u.Scheme + "://" + u.Host})
	}
	return tabs, nil
}

func validatedSocket(port int, address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil || u.User != nil || u.Scheme != "ws" || u.Host != fmt.Sprintf("127.0.0.1:%d", port) || !wsPath.MatchString(u.EscapedPath()) || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("浏览器返回的调试地址不属于当前本机端口")
	}
	return u.String(), nil
}

// 固定只读脚本，先校验来源。不读取输入值、正文、存储、Cookie，不接受前端传入脚本。
const inspectScript = `(() => {
    if (location.origin !== __ORIGIN__) return null;
    const count = selector => Array.from(document.querySelectorAll(selector))
       .filter(el => el.getClientRects().length && getComputedStyle(el).visibility === 'visible').length;
    return {
      title: document.title.slice(0,256), origin: location.origin,
      buttons: count('button,[role="button"],input[type="button"],input[type="submit"]'),
      inputs: count('input:not([type="hidden"],[type="button"],[type="submit"]),select,textarea'),
      links: count('a[href]')
    };
})()`

func Open(ctx context.Context, port int, selected Tab) (*Page, error) {
	var empty *Page
	pages, err := List(ctx, port)
	if err != nil {
		return empty, err
	}
	found := false
	for _, p := range pages {
		if p.ID == selected.ID && p.Origin == selected.Origin {
			found = true
			break
		}
	}
	if !found {
		return empty, ErrChanged
	}
	var version struct{ WebSocketDebuggerURL string }
	if err := get(ctx, port, "version", &version); err != nil {
		return empty, err
	}
	socket, err := validatedSocket(port, version.WebSocketDebuggerURL)
	if err != nil {
		return empty, err
	}
	alloc, release := remote.NewAllocator(ctx, socket, remote.WithDialTimeout(3*time.Second))

	tab, detach := chromedp.NewContext(alloc, chromedp.WithTargetID(target.ID(selected.ID)), chromedp.WithDetachOnCancel())

	if err := chromedp.Do(tab); err != nil {
		detach()
		release()
		return nil, errors.New("连接标签页失败，请重新选择")
	}
	return &Page{tab: tab, origin: selected.Origin, close: func() { detach(); release() }}, nil
}

func Inspect(ctx context.Context, port int, selected Tab) (Summary, error) {
	var empty Summary
	page, err := Open(ctx, port, selected)
	if err != nil {
		return empty, err
	}
	defer page.Close()
	tab := page.tab
	origin, _ := json.Marshal(selected.Origin)
	script := strings.Replace(inspectScript, "__ORIGIN__", string(origin), 1)
	result, err := chromedp.Run(tab, chromedp.Evaluate[*Summary](script))
	if err != nil {
		return empty, errors.New("无法读取页面，请检查调试授权或重新选择标签页")
	}
	if result == nil || result.Origin != selected.Origin {
		return empty, ErrChanged
	}
	return *result, nil
}
