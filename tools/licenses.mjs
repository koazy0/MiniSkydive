// SPDX-License-Identifier: Apache-2.0
// Run from the project root with the locked frontend packages and Go modules installed.
import fs from 'node:fs'
import path from 'node:path'
import {execFileSync} from 'node:child_process'
if(process.argv.includes('--bundle')){
 fs.mkdirSync('bin',{recursive:true})
 for(const filename of ['LICENSE','NOTICE','UPSTREAM-LICENSE','THIRD-PARTY-NOTICES.txt'])fs.copyFileSync(filename,path.join('bin',filename))
 process.exit(0)
}
const go=(...args)=>execFileSync('go',args,{encoding:'utf8'}).trim()
const read=f=>fs.readFileSync(f,'utf8').replaceAll('\r\n','\n').trimEnd()
const modcache=go('env','GOMODCACHE')
const modules=JSON.parse(go('mod','edit','-json')).Require
let output='Third-party license texts for MiniSkydive-Go\n\nIncludes the Go runtime, modules listed in go.mod (also cross-platform modules),\nand the npm production dependency tree. Build-only npm tools are excluded.\nMiniSkydive attribution and modifications are in NOTICE and UPSTREAM-LICENSE.\n'
const add=(name,dir,files)=>{
  if(!files.length) throw new Error('Missing license for '+name)
  output+='\n'+'='.repeat(72)+'\n'+name+'\n'
  for(const file of files.sort())output+='\n--- '+file+' ---\n'+read(path.join(dir,file))+'\n'
}
const licenses=dir=>fs.readdirSync(dir).filter(f=>/^(licen[cs]e|notice|copyright|copying|patents)([.-].*)?$/i.test(f)&&fs.statSync(path.join(dir,f)).isFile())
const goRoot=go('env','GOROOT')
add('Go standard library and runtime',goRoot,['LICENSE','PATENTS'].filter(f=>fs.existsSync(path.join(goRoot,f))))
let wails
for(const m of modules){
 const name=m.Path+'@'+m.Version
 const dir=path.join(modcache,name.replace(/[A-Z]/g,c=>'!'+c.toLowerCase()))
 const files=licenses(dir)
 if(m.Path==='modernc.org/sqlite')files.push('SQLITE-LICENSE')
 if(m.Path==='github.com/wailsapp/wails/v3'){
  wails={dir,version:m.Version}
  files.push('internal/go-common-file-dialog/LICENSE','internal/webview2/webviewloader/LICENSE')
 }
 add(name,dir,files)
}
const packages=JSON.parse(read('frontend/package-lock.json')).packages
const base=process.argv[2]&&!process.argv[2].startsWith('--')?process.argv[2]:'frontend'
for(const [key,pkg] of Object.entries(packages)){
 if(!key||pkg.dev)continue
 const dir=path.join(base,key)
 const {name,version,license}=JSON.parse(read(path.join(dir,'package.json')))
 if(version!==pkg.version||!key.endsWith('/'+name))throw new Error('Version mismatch '+key)
 const label=name+'@'+version+' ('+license+')'
 if(name==='@wailsio/runtime'&&!licenses(dir).length){
  if(wails.version!=='v'+version||license!=='MIT')throw new Error('Verify upstream Wails license')
  add(label+' — matching Wails project license',wails.dir,['LICENSE'])
 } else add(label,dir,licenses(dir))
}
const file='THIRD-PARTY-NOTICES.txt'
if(process.argv.includes('--check')){
 if(read(file)!==output.trimEnd())throw new Error('License bundle changed')
}else fs.writeFileSync(file,output)
