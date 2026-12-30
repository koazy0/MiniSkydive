// SPDX-License-Identifier: Apache-2.0
// Import only literal data. Never import or execute upstream Python.
// node tools/import-prompts.mjs <MiniSkydive checkout at f64c0325> [--check]
import fs from 'node:fs'
import path from 'node:path'
import {createHash} from 'node:crypto'
import {fileURLToPath} from 'node:url'

const dest = fileURLToPath(new URL('../internal/prompts/',import.meta.url))
const root = process.argv[2]
if (!root) throw new Error('Supply the pinned upstream checkout')
function source(name, sha) {
  const nameInTree = path.join(root,'src','skydive_agent',name+'.py')
  const raw = fs.readFileSync(fs.existsSync(nameInTree)?nameInTree:path.join(root,path.basename(nameInTree)),'utf8').replaceAll('\r\n','\n')
  if (createHash('sha1').update('blob '+Buffer.byteLength(raw)+'\0').update(raw).digest('hex')!==sha)
    throw new Error('Unexpected upstream revision of '+name)
  return raw
}
function write(file,body) {
  const name=path.join(dest,file)
  if(process.argv.includes('--check')){
    if (fs.readFileSync(name,'utf8').replaceAll('\r\n','\n')!==body) throw new Error('Different: '+file)
  } else {
    fs.mkdirSync(path.dirname(name),{recursive:true})
    fs.writeFileSync(name,body)
  }
}
const p=source('agent/prompts','0e3efb875b2f86f2d616ffe7d3e34ca232fdeb76')
const rt=source('llm/realtime_bridge','a0c186b5b62efc1e519565a138f7cb1fe44e01c4')
const run=source('agent/runtime','fa6492425e6d08ece870b428387119505dd2671f')
const reflect=source('agent/reflector','d65dc3c8802f71b33a8b71cbad8a1ef7318fd8b1')
const client=source('llm/client','815b688c3185d7c2b0268c67e29b781f59435e29')
function literals(block) {
  return [...block.matchAll(/"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'/g)].map(([s])=>s[0]==='"'?JSON.parse(s):JSON.parse('"'+s.slice(1,-1).replaceAll("\\'","'").replaceAll('"','\\"')+'"')).join('')
}
const template=p.match(/_SYSTEM_PROMPT_TEMPLATE = """([\s\S]*?)"""/)[1]
write('system.txt',template)
const realtime=literals(rt.match(/def build_realtime_system_prompt[\s\S]*?return \(([\s\S]*?)\n    \)/)[1])
write('realtime.txt',realtime)
const profiles={}
for(const [,platform,block] of p.matchAll(/^    "(\w+)": \{\n([\s\S]*?)^    \},/gm)){
  const fields={}
  for(const [,key,value] of block.matchAll(/^        "(\w+)": ([\s\S]*?),(?=\n        "|\n$)/gm))
    fields['__'+key.toUpperCase()+'__']=literals(value)
  if(Object.keys(fields).length!==5)throw new Error('Bad profile '+platform)
  profiles[platform]=fields
}
const hint=literals(p.match(/_WINDOWS_RUN_BASH_HINT = \(([\s\S]*?)\n\)/)[1])
const coord=[{},{}]
for(const [,key,a,b] of p.matchAll(/\.replace\("(__\w+__)", "(.+?)" if normalized else "(.+?)"\)/g)){
  coord[1][key]=a
  coord[0][key]=b
}
if(Object.keys(profiles).length!==4||Object.keys(coord[0]).length!==4) throw new Error('Incomplete profiles')
const hashes={}
const digest=v=>createHash('sha256').update(v).digest('hex')
for(const [platform,fields] of Object.entries(profiles))for(const normalized of [0,1])for(const win of [0,1]){
  const values={...fields,...coord[normalized],__RUN_BASH_SHELL_HINT__:win?hint:''}
  const text=template.replace(/__\w+?__/g,k=>values[k]??k)
  if(/__\w+?__/.test(text))throw new Error('Unsubstituted placeholder')
  hashes[[platform,normalized,win].join('/')]=digest(text)
}
hashes.realtime=digest(realtime)
write('testdata/sha256.json',JSON.stringify(hashes,null,2)+'\n')
// Template slots are replaced exactly once by Go. Preserve upstream whitespace.
const slice=(s,a,b)=>s.split('\n').slice(a-1,b).join('\n')
const lines=(s,a,b)=>literals(slice(s,a,b))
const data={profiles,hint,coord,
 fastOutput:lines(run,48,49),
 partial:lines(run,1053,1061),
 watch:lines(run,1074,1080),
 initial:lines(run,1093,1098),
 next:lines(run,1104,1108),
 follow:lines(run,1145,1154),
 resume:lines(run,1191,1200),
 review:lines(reflect,127,138),
 recall:lines(reflect,160,167),
 shell:lines(reflect,190,197),
 cleanup:lines(reflect,218,223),
 rescue:lines(client,413,415)
}
write('templates.json',JSON.stringify(data,null,2)+'\n')
const parser=source('actions/parser','c2b64aeaa50ffe992d33f975fcaa04302b5b922e')
const keywords=parser.split('_INSTANT_APP_KEYWORDS:')[1].split('_INSTANT_APPS_BY_TARGET:')[0]
const apps={}
for(const [,platform,block] of keywords.matchAll(/^    "(\w+)": \(\n([\s\S]*?)^    \),/gm)){
 apps[platform]=[...block.matchAll(/\(r"([^"]+)", "([^"]+)"\)/g)].map(([,re,name])=>[re,name])
}
const sites=[...parser.split('_INSTANT_SITES:')[1].split('_INSTANT_APP_KEYWORDS:')[0].matchAll(/re\.compile\(r"([^"]+)", re.IGNORECASE\), "([^"]+)"/g)].map(([,re,name])=>[re,name])
if(sites.length!==6||Object.values(apps).flat().length!==47)throw new Error('Unexpected instant action list')
write('instant.json',JSON.stringify({apps,sites},null,2)+'\n')
