package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"

	"miniskydive-go/agent"
	policy "miniskydive-go/agent/vision"
)

type Page struct {
	observer string
	lastFull time.Time
	filter   policy.Emission
	vision   bool
	tab      context.Context
	origin   string
	close    func()
}

// Chrome supplies an already encoded JPEG. Filtering here saves motion, model
// and archive work. Only raw desktop capture can skip the JPEG encoder itself.
func (p *Page) Sample(ctx context.Context) (agent.Frame, bool, error) {
	if err := ctx.Err(); err != nil {
		return agent.Frame{}, false, err
	}
	if !p.vision && !p.changed(ctx, false) {
		return agent.Frame{}, false, ctx.Err()
	}
	f, e := p.Observe(ctx)
	if e == nil {
		p.lastFull = time.Now()
	}
	if errors.Is(e, agent.ErrStale) {
		return agent.Frame{}, false, nil
	}
	if e != nil || !p.vision {
		return f, e == nil, e
	}
	g, e := policy.JPEG(f.JPEG)
	if e != nil {
		return agent.Frame{}, false, e
	}
	f.Grid = &g
	emit, _ := p.filter.Check(time.Now(), fmt.Sprintf("%s:%dx%d", p.origin, f.Width, f.Height), g, policy.Whole, false)
	return f, emit, nil
}

type element struct {
	agent.Control
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type view struct {
	Width      int              `json:"viewportWidth"`
	Height     int              `json:"viewportHeight"`
	Focus      int              `json:"focus"`
	Origin     string           `json:"origin"`
	Title      string           `json:"title"`
	Scroll     int              `json:"scroll"`
	Status     string           `json:"status"`
	Elements   []element        `json:"elements"`
	Options    map[int][]string `json:"options"`
	Selections map[int]int      `json:"selections"`
	// Document identity and hit geometry stay local.
	Stamp string `json:"stamp"`
}

// Snapshot excludes form values, password fields, cookies and the full page body.
// Only allow fixed JS written here. Model text is never executed as JavaScript.
const snapshot = `(expected => {
 if(location.origin!==expected) return null
 const elements=[]
 let focus=0
 const sel='button,a[href],input,textarea,select,[role="button"]'
 const options={},selections={}
 let labelsLeft=80
 for(const node of document.querySelectorAll(sel)){
  if(elements.length>=80) break
  if(node.matches(':disabled,[aria-disabled="true"],[readonly]')) continue
  const isInput=node.tagName==='INPUT'
  if(isInput&&!['text','search','button','submit','checkbox','radio'].includes(node.type)) continue
  if(node.autocomplete && /password|one-time-code|cc-|webauthn/.test(node.autocomplete)) continue
  const r=node.getBoundingClientRect()
  const x=Math.floor(r.left+r.width/2),y=Math.floor(r.top+r.height/2)
  if(x<0||y<0||x>=innerWidth||y>=innerHeight||!r.width||!r.height||!node.contains(document.elementFromPoint(x,y)))continue
  const role=node.tagName==='TEXTAREA'||(isInput&&['text','search'].includes(node.type))?'textbox':node.tagName==='A'?'link':'button'
  const name=node.getAttribute('aria-label')||node.labels?.[0]?.innerText||node.placeholder||node.title||(role==='textbox'?'':node.innerText)||node.type||node.tagName
  elements.push({id:elements.length+1,role,name:name.trim().slice(0,80),x,y})
  if (document.activeElement===node) focus=elements.length
  if(node.tagName==='SELECT'){
    const id=elements.length
    const item=elements[id-1]
    item.role='combobox'
    item.name=(node.getAttribute('aria-label')||node.labels?.[0]?.innerText||node.title||'Select').trim().slice(0,80)
    selections[id]=node.selectedIndex
    if(!node.multiple && node.options.length<=1000 && labelsLeft>0){
      const labels=Array.from(node.options).filter(o=>!o.matches(':disabled,[hidden],optgroup[hidden] option')).map(o=>o.label.trim())
      const unique=labels.filter((s,i)=>s.length && s.length<=80 && labels.indexOf(s)===i && labels.lastIndexOf(s)===i)
      options[id]=unique.slice(0,Math.min(20,labelsLeft))
      labelsLeft-=options[id].length
    }
  }
 }
 const status=Array.from(document.querySelectorAll('h1,h2,[role="status"],[role="alert"]')).filter(n=>n.getClientRects().length).slice(0,6).map(n=>n.innerText).join(' ').slice(0,360)
 return {viewportWidth:innerWidth,viewportHeight:innerHeight,focus,origin:location.origin,title:document.title.slice(0,160),scroll:Math.round(scrollY),status,elements,
 options,selections,stamp:[performance.timeOrigin,location.href,innerWidth,innerHeight].join('|')}
})`

func (p *Page) child(ctx context.Context) (context.Context, func()) {
	child, cancel := context.WithTimeout(p.tab, 6*time.Second)
	stop := context.AfterFunc(ctx, cancel)
	return child, func() { stop(); cancel() }
}

func (p *Page) read(tab context.Context) (agent.Frame, []element, error) {
	expected, _ := json.Marshal(p.origin)
	v, err := chromedp.Run(tab, chromedp.Evaluate[*view](snapshot+"("+string(expected)+")"))
	if err != nil {
		return agent.Frame{}, nil, errors.New("页面不可用，请重新选择标签页")
	}
	if v == nil || v.Origin != p.origin {
		return agent.Frame{}, nil, ErrChanged
	}
	rev, _ := json.Marshal(v)
	f := agent.Frame{Origin: v.Origin, Title: v.Title, Scroll: v.Scroll, Status: v.Status, Revision: string(rev), Width: v.Width, Height: v.Height}
	f.Options = v.Options
	for _, el := range v.Elements {
		f.Controls = append(f.Controls, el.Control)
	}
	return f, v.Elements, nil
}

func (p *Page) Observe(ctx context.Context) (agent.Frame, error) {
	tab, done := p.child(ctx)
	defer done()
	f, _, err := p.read(tab)
	if err == nil && p.vision {
		img, width, height, e := capture(tab)
		if e != nil {
			return agent.Frame{}, e
		}
		check, _, e := p.read(tab)
		if e != nil {
			return agent.Frame{}, e
		}
		if f.Revision != check.Revision {
			return agent.Frame{}, agent.ErrStale
		}
		f.JPEG = img
		f.Width = width
		f.Height = height
	}
	return f, err
}

func (p *Page) Execute(ctx context.Context, before agent.Frame, a agent.Action) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tab, done := p.child(ctx)
	defer done()
	frame, items, err := p.read(tab)
	if err != nil {
		return err
	}
	if frame.Revision != before.Revision {
		return agent.ErrStale
	}
	if err := a.Validate(before); err != nil {
		return err
	}
	if a.Ink != nil {
		return p.annotate(tab, before, a)
	}
	if a.Op == "press" || a.Op == "hotkey" {
		return key(tab, a.Value)
	}
	if a.Op == "type" && a.Target == 0 {
		return p.insert(tab, a.Value, "true")
	}
	if a.Point != nil {
		if !p.vision {
			return agent.ErrDenied
		}
		return p.spatial(tab, frame, before, a)
	}
	if a.Op == "scroll" {
		if a.Target < -1000 || a.Target > 1000 {
			return agent.ErrSyntax
		}
		origin, _ := json.Marshal(p.origin)
		ok, err := chromedp.Run(tab, chromedp.Evaluate[bool](fmt.Sprintf("location.origin===%s && (window.scrollBy(0,%d), true)", origin, a.Target)))
		if err != nil {
			return err
		}
		if !ok {
			return ErrChanged
		}
		return nil
	}
	if a.Target < 1 || a.Target > len(items) {
		return agent.ErrSyntax
	}
	el := items[a.Target-1]
	if el.ID != a.Target || (a.Op == "type" && el.Role != "textbox") {
		return agent.ErrSyntax
	}
	if err := chromedp.Do(tab, chromedp.MouseEvent(chromedp.MouseMoved, el.X, el.Y)); err != nil {
		return err
	}
	p.cursor(tab, el.X, el.Y)
	if a.Op == "move" {
		return nil
	}
	// Hover can replace a control. Check again before the click.
	current, _, err := p.read(tab)
	if err != nil {
		return err
	}
	if current.Revision != before.Revision {
		return agent.ErrStale
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.Op == "select" {
		return p.choose(tab, el, a.Value)
	}
	if err := click(tab, a.Op, el.X, el.Y); err != nil {
		return err
	}
	if a.Op != "type" {
		return nil
	}
	return p.insert(tab, a.Value, fmt.Sprintf("document.activeElement===document.elementFromPoint(%f,%f)", el.X, el.Y))
}

func (p *Page) insert(tab context.Context, text, guard string) error {
	origin, _ := json.Marshal(p.origin)
	focus := fmt.Sprintf("location.origin===%s && %s && document.activeElement.matches('input[type=text],input:not([type]),input[type=search],textarea') && !/password|one-time-code|cc-|webauthn/.test(document.activeElement.autocomplete)", origin, guard)
	ok, err := chromedp.Run(tab, chromedp.Evaluate[bool](focus))
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("输入框焦点变化，停止输入")
	}
	return chromedp.Do(tab, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := cdp.Call(ctx, t, input.InsertText, input.InsertTextParams{Text: text})
		return err
	}))
}
