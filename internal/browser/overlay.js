(p) => {
 if (location.origin !== p.origin) return false
 const key = Symbol.for('miniskydive-go.overlay')
 const state = window[key] ??= {marks:new Set(),previous:null}
 if (p.kind==='clear') {
  for(const el of state.marks) el.remove()
  state.marks.clear()
  return true
 }
 const host=document.createElement('div')
 host.style.cssText='all:initial!important;position:fixed!important;inset:0!important;pointer-events:none!important;z-index:2147483647!important'
 host.setAttribute('aria-hidden','true')
 const root=host.attachShadow({mode:'closed'})
 const canvas=document.createElement('canvas')
 canvas.width=innerWidth
 canvas.height=innerHeight
 canvas.style.cssText='display:block;pointer-events:none'
 root.append(canvas)
 const c=canvas.getContext('2d')
 const remove=()=>{host.remove();state.marks.delete(host)}
 state.marks.add(host)
 document.documentElement.appendChild(host)
 if(p.kind==='cursor'){
   const [x,y]=[p.x,p.y]
   const [a,b]=state.previous??[x-24,y-20]
   state.previous=[x,y]
   const started=performance.now()
   function render(now){
     if(!host.isConnected)return
     const t=Math.min(1,Math.max(0,(now-started)/160))
     c.clearRect(0,0,canvas.width,canvas.height)
     c.save()
     c.translate(x+(a-x)*(1-t)**3,y+(b-y)*(1-t)**3)
     c.strokeStyle='#2764ff'
     c.lineWidth=2
     c.beginPath()
     c.arc(0,0,6+t*11,0,Math.PI*2)
     c.stroke()
     c.fillStyle='#2464ff'
     c.lineJoin='round'
     c.strokeStyle='white'
     c.beginPath()
     c.moveTo(0,0);c.lineTo(5,22);c.lineTo(10,15);c.lineTo(20,13);c.closePath()
     c.fill();c.stroke()
     c.restore()
     if(t<1)requestAnimationFrame(render)
   }
   render(started)
   setTimeout(remove,800)
   return true
 }
 const ink=p.ink
 const sx=innerWidth/p.width,sy=innerHeight/p.height
 const points=(ink.points??[]).map(pt=>[pt.X*sx,pt.Y*sy])
 const [x,y]=points[0]??[innerWidth/2,innerHeight-64]
 c.fillStyle=c.strokeStyle=({coral:'#ff574c',gold:'#ffd23f',sky:'#168dff',mint:'#00bd8a',rose:'#fc3574',violet:'#7755e8',amber:'#ff9300',white:'white',ink:'#202638',black:'black'})[ink.color]
 c.lineWidth=ink.width
 c.lineCap=c.lineJoin='round'
 if(p.kind==='label'||p.kind==='caption'){
   c.font='bold 18px system-ui'
   c.textAlign=p.kind==='caption'?'center':'left'
   c.strokeStyle='#0d1e35'
   c.lineWidth=5
   if(ink.bg!=='off') c.strokeText(ink.text,x,y,innerWidth*.9)
   c.fillStyle='#fff'
   c.fillText(ink.text,x,y,innerWidth*.9)
 }else{
   c.beginPath()
   if(p.kind==='marker'||(ink.rx&&ink.width>=14))c.globalAlpha=.42
   if(ink.rx)c.ellipse(x,y,ink.rx*sx,ink.ry*sy,(ink.angle||0)*Math.PI/180,0,2*Math.PI)
   else points.forEach(([a,b],i)=>i?c.lineTo(a,b):c.moveTo(a,b))
   c.stroke()
 }
 setTimeout(remove,ink.ttl)
 return true
}
