//go:build integration

package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"miniskydive-go/agent"
)

// 此测试只创建一次性配置和本地测试页面，不连接任何现有浏览器。
func TestIsolatedChrome(t *testing.T) {
	chrome := os.Getenv("MINI_CHROME")
	if chrome == "" {
		t.Skip("set MINI_CHROME to a Chrome executable")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><title>Local CDP check</title>
        <button onclick="document.title='Clicked'">One</button>
        <button hidden>Hidden</button><a href="/">Link</a>
        <input aria-label="Test field" oninput="document.title=this.value"><input type="hidden">`)
	}))
	defer server.Close()
	profile := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	proc := exec.CommandContext(ctx, chrome, "--headless=new", "--no-first-run", "--no-default-browser-check", "--disable-background-networking", "--user-data-dir="+profile, "--remote-debugging-port=0", server.URL)
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = proc.Wait(); time.Sleep(400 * time.Millisecond) }()
	for ctx.Err() == nil {
		time.Sleep(150 * time.Millisecond)
		data, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
		if err != nil {
			continue
		}
		port, err := strconv.Atoi(strings.TrimSpace(strings.Split(string(data), "\n")[0]))
		if err != nil {
			continue
		}
		pages, err := List(ctx, port)
		if err != nil {
			continue
		}
		for _, tab := range pages {
			if tab.Origin != server.URL || tab.Title != "Local CDP check" {
				continue
			}
			for i := 0; i < 2; i++ {
				s, err := Inspect(ctx, port, tab)
				if err != nil || s.Title != tab.Title || s.Buttons != 1 || s.Links != 1 || s.Inputs != 1 {
					t.Fatalf("pass %d: %+v %v", i, s, err)
				}
			}
			target, err := Open(ctx, port, tab)
			if err != nil {
				t.Fatal(err)
			}
			defer target.Close()
			first, err := target.Observe(ctx)
			if err != nil || len(first.Controls) != 3 {
				t.Fatal(first.Controls, err)
			}
			if err := target.Execute(ctx, first, agent.Action{Op: "click", Target: 1}); err != nil {
				t.Fatal(err)
			}
			next, err := target.Observe(ctx)
			if err != nil || next.Title != "Clicked" {
				t.Fatal(next.Title, err)
			}
			if err := target.Execute(ctx, first, agent.Action{Op: "click", Target: 1}); err != agent.ErrStale {
				t.Fatal("expected old frame to be rejected", err)
			}
			if err := target.Execute(ctx, next, agent.Action{Op: "type", Target: 3, Value: "local test"}); err != nil {
				t.Fatal(err)
			}
			after, err := target.Observe(ctx)
			if err != nil || after.Title != "local test" {
				t.Fatal(after.Title, err)
			}
			t.Run("passive", func(t *testing.T) { testPassive(t, ctx, target) })
			t.Run("visual", func(t *testing.T) { testVisual(t, ctx, target) })
			t.Run("guard", func(t *testing.T) { testHover(t, ctx, target) })
			return
		}
	}
	t.Fatal("test tab unavailable")
}

func evaluate[T any](t *testing.T, page *Page, script string) T {
	t.Helper()
	v, e := chromedp.Run(page.tab, chromedp.Evaluate[T](script))
	if e != nil {
		t.Fatal(e)
	}
	return v
}

func testPassive(t *testing.T, ctx context.Context, page *Page) {
	if _, emit, e := page.Sample(ctx); e != nil || !emit {
		t.Fatal("first", emit, e)
	}
	if _, emit, e := page.Sample(ctx); e != nil || emit {
		t.Fatal("static page scanned", emit, e)
	}
	evaluate[string](t, page, `document.title='Changed by client'`)
	if f, emit, e := page.Sample(ctx); e != nil || !emit || f.Title != "Changed by client" {
		t.Fatal("missed mutation", emit, e)
	}
	page.lastFull = time.Now().Add(-3 * time.Second)
	if _, emit, e := page.Sample(ctx); e != nil || !emit {
		t.Fatal("missed heartbeat", emit, e)
	}
}

func testVisual(t *testing.T, ctx context.Context, page *Page) {
	evaluate[bool](t, page, `(()=>{
 document.body.innerHTML='<button style="width:200px;height:100px">本机操作</button><input type="password"><div style="height:2000px"></div>'
 const b=document.querySelector("button")
 b.ondblclick=e=>document.title=e.isTrusted?"double":"not-trusted"
 b.oncontextmenu=e=>{e.preventDefault();document.title="right"}
 b.onmouseup=e=>{if(e.clientX>120 && e.buttons===0)document.title="dragged"}
 return true})()`)
	page.EnableVision()
	frame := func() agent.Frame {
		t.Helper()
		f, e := page.Observe(ctx)
		if e != nil || f.Width <= 0 || len(f.JPEG) == 0 || len(f.Controls) != 1 {
			t.Fatalf("vision %s %v", f.Title, e)
		}
		return f
	}
	do := func(line string) {
		t.Helper()
		a, e := agent.Parse(line)
		if e != nil {
			t.Fatal(e)
		}
		if e = page.Execute(ctx, frame(), a); e != nil {
			t.Fatal(line, e)
		}
	}
	do("double_click 50 48")
	if got := frame().Title; got != "double" {
		t.Fatal(got)
	}
	do("right_click 1")
	if got := frame().Title; got != "right" {
		t.Fatal(got)
	}
	do("drag 50 50 150 50")
	if got := frame().Title; got != "dragged" {
		t.Fatal(got)
	}
	evaluate[bool](t, page, `(()=>{window.testPath=[];document.addEventListener("mousemove",e=>{if (e.buttons===1)testPath.push([e.clientX,e.clientY])});document.addEventListener("mouseup",e=>testPath.push(["up",e.buttons]));return true})()`)
	do("stroke 35 40 50 55 70 40")
	if !evaluate[bool](t, page, `testPath.length>=3 && testPath.at(-1)[0]==="up" && testPath.at(-1)[1]===0`) {
		t.Fatal("stroke/release")
	}
	do("circle 60 40 18 color=sky")
	if !evaluate[bool](t, page, `window[Symbol.for("miniskydive-go.overlay")].marks.size>0`) {
		t.Fatal("overlay not present")
	}
	do("clear")
	if !evaluate[bool](t, page, `window[Symbol.for("miniskydive-go.overlay")].marks.size===0`) {
		t.Fatal("overlay not removed")
	}
	do("scroll 80")
	if evaluate[int](t, page, `window.scrollY`) != 80 {
		t.Fatal("scroll")
	}
}

func testHover(t *testing.T, ctx context.Context, page *Page) {
	evaluate[bool](t, page, `(()=>{
 window.scrollTo(0,0)
 document.body.innerHTML='<button style="position:fixed;top:150px;left:300px">原按钮</button>'
 const b=document.querySelector('button')
 b.onmouseenter=()=>b.innerText="换了一个按钮"
 b.onclick=()=>document.title="unsafe"
 return true})()`)
	f, e := page.Observe(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if e = page.Execute(ctx, f, agent.Action{Op: "click", Target: 1}); e != agent.ErrStale {
		t.Fatal("hover replacement not rejected", e)
	}
	if evaluate[string](t, page, "document.title") == "unsafe" {
		t.Fatal("replacement received a click")
	}
}
