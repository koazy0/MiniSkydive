package browser

import (
	"context"
	"encoding/json"

	"github.com/chromedp/chromedp"

	"miniskydive-go/agent"
)

// Native single-select only. Match exact, unique, enabled labels. No option
// values are sent to the model. A custom listbox must be operated by clicks.
const chooseOption = `(p=>{
 const hit=()=>document.elementFromPoint(p.x,p.y)
 const el=hit()
 const valid=()=>location.origin===p.origin && hit()===el && el instanceof HTMLSelectElement &&
    !el.multiple && !el.matches(':disabled,[aria-disabled="true"]') && el.options.length<=1000
 if(!valid())return false
 el.focus({preventScroll:true})
 if(!valid()||document.activeElement!==el)return false
 const matches=Array.from(el.options).filter(o=>!o.matches(':disabled,[hidden],optgroup[hidden] option') && o.label.trim()===p.label)
 if(matches.length!==1)return false
 const index=matches[0].index
 if(el.selectedIndex===index)return true
 el.selectedIndex=index
 el.dispatchEvent(new Event('input',{bubbles:true}))
 el.dispatchEvent(new Event('change',{bubbles:true}))
 return true
})`

func (p *Page) choose(tab context.Context, el element, label string) error {
	args, _ := json.Marshal(map[string]any{"origin": p.origin, "x": el.X, "y": el.Y, "label": label})
	ok, err := chromedp.Run(tab, chromedp.Evaluate[bool](chooseOption+"("+string(args)+")"))
	if err != nil {
		return err
	}
	if !ok {
		return agent.ErrStale
	}
	return nil
}
