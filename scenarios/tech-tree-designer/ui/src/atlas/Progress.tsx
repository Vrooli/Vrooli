import { ArrowLeft, ArrowUpRight, Layers } from 'lucide-react'
import { useEffect, useState } from 'react'
import { i18n } from '../i18n'
import { strings } from '../consts/strings'
import { workspace } from './client'
import type { Tile, World } from './model'
import { project } from './projection'
import { messageOf } from './useWorkspace'

interface ProgressProps {
  progress:{world:World; read:number}
  select:(id:string)=>void
}

// The outline reads only immediate children at the same pinned revision as
// the pending full read. The partial cut must never feed decision metrics.
export function Progress({progress:{world,read},select}:ProgressProps){
  const [path,trail]=useState<Tile[]>([])
  const scope=path.at(-1)
  const [tiles,show]=useState<Tile[]>([])
  const [cursor,page]=useState('')
  const [next,offer]=useState('')
  const [error,warn]=useState('')
  const [pending,load]=useState(true)
  const {id:worldId,revision}=world
  const parent=scope?.id??''
  const {workspace:copy}=strings.atlas
  useEffect(()=>{
    const handle=new AbortController()
    warn(''); load(true); offer('')
    if(!cursor) show([])
    if(scope?.kind==='app'){load(false);return}
    void workspace.loadWorld({worldId,revision,kind:'tile',parent,cursor,limit:60},{signal:handle.signal}).then(result=>{
      if(handle.signal.aborted)return
      if(result.world?.revision!==revision||result.world.id!==worldId) throw new Error('The revision changed.')
      const part=project(result.documents.map(({kind,id,json})=>{
        const data:unknown=JSON.parse(json)
        return {kind,id,data}
      })).tiles.filter(tile=>!tile.archived)
      show(before=>cursor?[...before,...part]:part)
      offer(result.nextCursor)
    }).catch((err:unknown)=>{if(!handle.signal.aborted) warn(messageOf(err))})
      .finally(()=>{if(!handle.signal.aborted)load(false)})
    return ()=>handle.abort()
  },[parent,cursor,scope,worldId,revision])
  function focus(places:Tile[]){
    page('');show([]);trail(places);select(places.at(-1)?.id??'')
  }
  return <main className="atlas-outline">
    <header className="row">
      <Layers size={23}/><h1>{world.name}</h1>
      <span className="push muted">{i18n.t(copy.revision)} {revision}</span>
    </header>
    <progress value={read} max={world.documentCount}/>
    <div className="row muted"><span>{i18n.t(copy.readingRevision)}</span>
      <small className="push">{read.toLocaleString()} / {world.documentCount?.toLocaleString()}</small>
    </div>
    {scope&&<section>
      <button className="btn" onClick={()=>focus(path.slice(0,-1))}><ArrowLeft size={15}/>{path.at(-2)?.name??world.name}</button>
      <h2>{scope.name}</h2><p>{scope.description??scope.outcome}</p>
    </section>}
    {error&&<p role="alert">{error}</p>}
    <div className="outline-tiles">
      {tiles.map(tile=><button key={tile.id} onClick={()=>focus([...path,tile])}>
        <span>{tile.name}</span><ArrowUpRight size={15}/></button>)}
    </div>
    {pending&&<p role="status">{i18n.t(copy.openingView)}</p>}
    {next&&<button className="btn" onClick={()=>page(next)}>{i18n.t(copy.showMore)}</button>}
  </main>
}
