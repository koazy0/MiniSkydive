package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"time"

	"github.com/chromedp/chromedp"
)

// A hint for passive text-mode polling only. A full snapshot still runs on
// forced observations and before input. The in-page observer owns no data or
// element identities and self-destructs if the CDP connection is lost.
const changeHint = `(p=>{
 if(location.origin!==p.origin)return true
 const key=Symbol.for(p.id)
 const existing=window[key]
 if(p.stop){existing?.stop();return true}
 if(existing)return existing.take()
 let dirty=true,timer
 const events=['scroll','resize','input','change','focusin','focusout','transitionend','animationend']
 const mark=()=>{dirty=true}
 const observer=new MutationObserver(mark)
 const state={
   take(){
     clearTimeout(timer)
     timer=setTimeout(state.stop,5000)
     const refresh=dirty
     dirty=false
     return refresh
   },
   stop(){
     clearTimeout(timer)
     observer.disconnect()
     for(const name of events)window.removeEventListener(name,mark,true)
     if(window[key]===state)delete window[key]
   }
 }
 window[key]=state
 observer.observe(document,{subtree:true,attributes:true,characterData:true,childList:true})
 for(const name of events)window.addEventListener(name,mark,{capture:true,passive:true})
 return state.take()
})`

func (p *Page) changed(ctx context.Context, stop bool) bool {
	if p.observer == "" {
		if stop {
			return true
		}
		p.observer = "miniskydive-go." + rand.Text()
	}
	raw, _ := json.Marshal(map[string]any{"origin": p.origin, "id": p.observer, "stop": stop})
	tab, done := p.child(ctx)
	defer done()
	dirty, err := chromedp.Run(tab, chromedp.Evaluate[bool](changeHint+"("+string(raw)+")"))
	return err != nil || dirty || time.Since(p.lastFull) >= 2*time.Second
}

func (p *Page) Close() {
	if p.observer != "" && p.tab.Err() == nil {
		ctx, cancel := context.WithTimeout(p.tab, 250*time.Millisecond)
		p.changed(ctx, true)
		cancel()
	}
	p.close()
}
