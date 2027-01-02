import { strings } from "../consts/strings"
import { i18n } from "../i18n"
import {useEffect,useState} from 'react'
import { ArrowUpRight, Check, Clock3, Copy, Download, FileInput, GitFork, Globe, Layers3, Plus, RefreshCw } from 'lucide-react'
import { useAtlas } from './context'
import { createWorld, loadWorld, workspace } from './client'
import {Modal} from './shared'
import type {Document,World} from './model'
import {messageOf} from './useWorkspace'
import {docKey} from './projection'
import './worlds.css'

import {download} from './download'

function GlobeArt({name}:{name:string}){
  const hue = Array.from(name).reduce((v,c)=>(v*31+c.charCodeAt(0))%360,0)
  return <svg viewBox="0 0 96 76" aria-hidden="true" className="globe-art" style={{color:`hsl(${hue},70%,68%)`}}>
    <g fill="none" stroke="currentColor" strokeWidth="0.9" transform={`rotate(${-20+hue%40} 48 38)`}>
      <circle cx="48" cy="38" r="32" fill="currentColor" fillOpacity=".06"/>
      {[0,1,2,3].map(n=><ellipse key={n} cx="48" cy="38" rx={n*9+1} ry="32"/>)}
      {[-20,-10,0,10,20].map(i=><ellipse key={i} cx="48" cy={38+i} rx={Math.sqrt(1024-i*i)} ry={5-Math.abs(i)/8}/>)}
      <ellipse cx="48" cy="38" rx="46" ry="12" transform="rotate(-25 48 38)"/>
      <circle cx="88" cy="19" r="3" fill="currentColor"/>
    </g>
  </svg>
}
type Mode='browse'|'blank'|'copy'|'import'
export function Worlds(){
  const {world,worlds,go,open,close,focus,refresh}=useAtlas()
  const [mode,pick]=useState<Mode>(focus==='new'?'blank':'browse')
  const [name,setName]=useState('')
  const [description,describe]=useState('')
  const [pending,setPending]=useState(false)
  const [error,fail]=useState('')
  const titles={browse:'Worlds',blank:'Create a world',copy:'Fork this world',import:'Import repository ontology'}
  async function submit(){
    setPending(true);fail('')
    try {
      const next=await createWorld(name,description,mode==='copy'?world:undefined,mode==='import')
      go({world:next.id},true)
    }catch(e){fail(messageOf(e))}
    finally{setPending(false)}
  }
  return <Modal title={titles[mode]} onClose={close} wide={mode==='browse'}
    subtitle={mode==='browse'?'Explore other ways the ecosystem could fit together.':undefined}>
    {mode==='browse'?<>
      <div className="world-actions row">
        <button className="btn primary" onClick={()=>pick('blank')}><Plus size={16}/>{i18n.t(strings.atlas.workspace.newWorld)}</button>
        <button className="btn" disabled={world.id==='scale'} onClick={()=>pick('copy')}><GitFork size={16}/>{i18n.t(strings.atlas.workspace.forkCurrent)}</button>
        <button className="btn" onClick={()=>pick('import')}><FileInput size={16}/>{i18n.t(strings.atlas.workspace.importOntology)}</button>
        <button className="icon-btn push" title={i18n.t(strings.atlas.workspace.refreshWorlds)} onClick={()=>void refresh()}><RefreshCw size={16}/></button>
      </div>
      <div className="world-library">
        {worlds.map(w=><button className="world-option" key={w.id} aria-pressed={w.id===world.id} onClick={()=>w.id===world.id?close():go({world:w.id},true)}>
          <div className="row"><GlobeArt name={w.name}/>{w.id===world.id?<Check className="push" size={18}/>:<ArrowUpRight className="push" size={16}/>}</div>
          <span className="eyebrow">{w.id==='scale'?'Scale study':w.id==='learning'?'Illustrative economics':w.sourceWorldId?'Fork':'Workspace'}</span>
          <h3>{w.name}</h3><p>{w.description||'A new space for planning.'}</p>
          <small>{w.id==='scale'?'Read only':`Revision ${w.revision} · ${w.documentCount?.toLocaleString()??'—'} records`}</small>
        </button>)}
      </div>
      {world.id!=='scale'&&<div className="row world-actions">
        <button className="btn" onClick={()=>open('history')}><Clock3 size={16}/>{i18n.t(strings.atlas.workspace.revisionHistory)}</button>
        <button className="btn" onClick={()=>go({view:'connect',focus:'worlds'},true)}><Layers3 size={16}/>{i18n.t(strings.atlas.workspace.compareWorlds)}</button>
      </div>}
    </>:<form className="stack" onSubmit={e=>{e.preventDefault();void submit()}}>
      <div className="row world-explainer"><Globe size={21}/><p>{mode==='copy'?`Start with an independent copy of ${world.name} at revision ${world.revision}. Later edits stay separate.`:mode==='import'?'Read a fresh copy of the existing capability ontology. Edits in the new world leave the original untouched.':'A world can describe one area of work, a whole society or a competing design.'}</p></div>
      <label className="field">{i18n.t(strings.atlas.workspace.name)}<input maxLength={80} required placeholder={i18n.t(strings.atlas.workspace.forExampleDistributedClassrooms)} value={name} onChange={e=>setName(e.target.value)}/></label>
      <label className="field">{i18n.t(strings.atlas.workspace.purposeAssumptions)}<textarea maxLength={1000} rows={3} placeholder={i18n.t(strings.atlas.workspace.whatShouldThisWorldMakePossible)} value={description} onChange={e=>describe(e.target.value)}/></label>
      {error&&<p role="alert">{error}</p>}
      <div className="row"><button className="btn" type="button" onClick={()=>pick('browse')}>{i18n.t(strings.atlas.workspace.back)}</button><button className="btn primary push" disabled={!name.trim()||pending}>{pending?'Saving…':titles[mode]}</button></div>
    </form>}
  </Modal>
}

interface Entry {revision:number; createdAt:string; changed:number; message:string}
function differences(oldDocs:Document[],newDocs:Document[]){
  const old=new Map(oldDocs.map(row=>[docKey(row),row]))
  const result:{name:string;before?:unknown;after?:unknown}[]=[]
  for(const row of newDocs) {
    const name=docKey(row)
    const prev=old.get(name)
    if(prev?.revision!==row.revision) result.push({name,before:prev?.data,after:row.data})
    old.delete(name)
  }
  old.forEach((row,name)=>result.push({name,before:row.data}))
  return result
}
export function History(){
  const {world,docs,close,go,open}=useAtlas()
  const [list,setList]=useState<Entry[]>([])
  const [cursor,setCursor]=useState('')
  const [error,setError]=useState('')
  const [selected,select]=useState<World>()
  const [changes,setChanges]=useState<ReturnType<typeof differences>>([])
  const [pending,busy]=useState(false)
  const [name,setName]=useState('')
  useEffect(()=>{
    const c=new AbortController()
    if(world.id!=='scale') void workspace.listHistory({worldId:world.id,limit:50},{signal:c.signal}).then(page=>{
      setList(page.commits); setCursor(page.nextCursor)
    }).catch((e:unknown)=>{if(!c.signal.aborted)setError(messageOf(e))})
    return ()=>c.abort()
  },[world.id,world.revision])
  async function run(action:()=>Promise<void>){
    busy(true);setError('')
    try{await action()}catch(e){setError(messageOf(e))}finally{busy(false)}
  }
  const head=list[0]?.revision??world.revision
  const inspect=(revision:number)=>run(async()=>{
    const snap=await loadWorld(world.id,revision)
    const latest=head===world.revision?docs:head===revision?snap.docs:(await loadWorld(world.id,head)).docs
    select(snap.world);setChanges(differences(snap.docs,latest));setName(`${world.name} · r${revision}`)
  })
  return <Modal title={i18n.t(strings.atlas.workspace.revisionHistory)} subtitle={world.name+' · r'+String(world.revision)} onClose={close} wide>
    {world.id==='scale'?<p>{i18n.t(strings.atlas.workspace.theScaleStudyIsReadOnly)}</p>:<>
      <div className="row world-actions"><button className="btn" onClick={()=>open('worlds')}><Globe size={15}/>{i18n.t(strings.atlas.workspace.worlds)}</button>
        <button className="btn push" onClick={()=>download(`atlas-${world.id}-r${world.revision}`,{world,docs})}><Download size={16}/>{i18n.t(strings.atlas.workspace.exportPrivateCopy)}</button>
      </div>
      {error&&<p role="alert">{error}</p>}
      <div className="past-grid">
        <div>{list.map(item=><button key={item.revision} className="palette-hit" aria-pressed={item.revision===selected?.revision} disabled={pending} onClick={()=>void inspect(item.revision)}>
          <b>{i18n.t(strings.atlas.workspace.r)}{item.revision}</b><span>{item.message}<small>{new Date(item.createdAt).toLocaleString()} · {i18n.t(item.changed===1?strings.atlas.workspace.singleChange:strings.atlas.workspace.changes,{count:item.changed})}</small></span>
        </button>)}
        {cursor&&<button className="btn" disabled={pending} onClick={()=>void run(async()=>{
          const page=await workspace.listHistory({worldId:world.id,cursor,limit:50})
          setList([...list,...page.commits]);setCursor(page.nextCursor)
        })}>{i18n.t(strings.atlas.workspace.earlierChanges)}</button>}</div>
        <section className="stack">{selected?<>
          <h3>{i18n.t(strings.atlas.workspace.revision)} {selected.revision}</h3>
          <p>{i18n.t(strings.atlas.workspace.recordsChangedSinceThisRevisionForkToRecover,{changed:changes.length,revision:head})}</p>
          <label className="field">{i18n.t(strings.atlas.workspace.forkName)}<input value={name} maxLength={100} onChange={e=>setName(e.target.value)}/></label>
          <button className="btn primary" disabled={pending||!name.trim()} onClick={()=>void run(async()=>{
            const created=await createWorld(name,'Recovered from '+world.name,selected)
            go({world:created.id},true)
          })}><Copy size={15}/>{i18n.t(strings.atlas.workspace.forkThisRevision)}</button>
          {changes.map(change=><details key={change.name}><summary>{change.name}</summary><pre>{JSON.stringify(change,null,2)}</pre></details>)}
        </>:<p>{i18n.t(strings.atlas.workspace.selectARevisionToCompareItWithYour)}</p>}</section>
      </div>
    </>}
  </Modal>
}
