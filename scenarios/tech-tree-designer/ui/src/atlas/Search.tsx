import {hierarchy} from './plan/hierarchy'
import { strings } from "../consts/strings"
import { i18n } from "../i18n"
import { useDeferredValue, useEffect, useMemo, useRef, useState } from 'react'
import { ArrowUpRight, Bookmark, Box, Command, Orbit, PencilLine, Search as Lens, X } from 'lucide-react'
import { useAtlas } from './context'
import { searchRecords } from './searchRecords'
import { Modal } from './shared'
import type { Place } from './model'

export function SearchPanel(){
  const atlas=useAtlas()
  const {go,close,tiles,docs,links,systems,target,open}=atlas
  const [term,set]=useState('')
  const [cursor,change]=useState(0)
  const [limit,setLimit]=useState(25)
  const q=useDeferredValue(term)
  const {hits,total}=useMemo(()=>searchRecords({tiles,docs,links,systems},q,limit),[tiles,docs,links,systems,q,limit])
  const field=useRef<HTMLInputElement>(null)
  const current=useRef<HTMLButtonElement>(null)
  useEffect(()=>{field.current?.focus()},[])
  useEffect(()=>{current.current?.scrollIntoView({block:'nearest'})},[cursor])
  function visit(place:Place){go(place,true)}
  return <Modal title={i18n.t(strings.atlas.workspace.searchAtlas)} onClose={close} className="atlas-search">
    <div className="row query-field"><Lens size={18}/><input ref={field} type="search" aria-label={i18n.t(strings.atlas.workspace.findAnything)} value={term}
      placeholder={i18n.t(strings.atlas.workspace.appsCapabilitiesThoughtsOrActions)} onChange={e=>{set(e.target.value);change(0);setLimit(25)}}
      onKeyDown={e=>{
        if(e.key==='ArrowDown'||e.key==='ArrowUp'){
          e.preventDefault()
          change(n=>Math.max(0,Math.min(hits.length-1,n+(e.key==='ArrowDown'?1:-1))))
        }
        if(e.key==='Enter' && q===term){
          const hit=hits[cursor]
          if(hit) visit(hit.place)
          else open('capture',target)
        }
      }}/>
    </div>
    <div className="search-list">
      <div className="eyebrow" role="status">{q?`${total.toLocaleString()} matches`:'Actions & places'}</div>
      {hits.map(({label,kind,detail,place},i)=><button key={i} ref={cursor===i?current:undefined}
        className={cursor===i?'palette-hit active':'palette-hit'} onClick={()=>visit(place)}>
        {kind==='Command'?<Command size={15}/>:kind==='Thought'?<PencilLine size={16}/>:place.system?<Box size={16}/>:<Orbit size={16}/>}
        <span><b>{label}</b>{detail&&<small>{detail}</small>}</span><em className="push">{kind}</em>
      </button>)}
      {total>hits.length&&<button className="btn" onClick={()=>setLimit(l=>l+50)}>{i18n.t(strings.atlas.workspace.showMore)}</button>}
      {!total&&<p>{i18n.t(strings.atlas.workspace.noResultsInThisWorldSaveANew)}</p>}
    </div>
    <button className="palette-hit capture-action" onClick={()=>open('capture',target)}><PencilLine size={17}/>{i18n.t(strings.atlas.workspace.captureAThought)}<ArrowUpRight size={16} className="push"/></button>
  </Modal>
}

export function SavedPanel(){
  const atlas=useAtlas()
  const {target,close,pinned,pin,go,open}=atlas
  const tree=hierarchy(atlas)
  const index=tree.byId
  return <Modal title={i18n.t(strings.atlas.workspace.savedPlaces)} subtitle="Shortcuts for this world on this browser" onClose={close}>
    <div className="stack">
      {target&&!pinned.includes(target)&&<button className="btn" onClick={()=>pin(target)}><Bookmark size={16}/>{i18n.t(strings.atlas.workspace.save)} {index.get(target)?.name}</button>}
      {!pinned.length&&<p>{i18n.t(strings.atlas.workspace.keepYourMostImportantQuestionsInReachBy)}</p>}
      {pinned.map(id=><div className="row" key={id}>
        <button className="palette-hit" disabled={!tree.has(id)} onClick={()=>go({target:id,view:'plan'},true)}>
          <Bookmark size={15}/><span>{index.get(id)?.name??id}</span>
          <small className="push">{index.get(id)?.kind}</small>
        </button>
        <button className="icon-btn" aria-label={i18n.t(strings.atlas.workspace.removeSavedPlace)} onClick={()=>pin(id)}><X size={16}/></button>
      </div>)}
      {pinned.filter(id=>tree.has(id)).length>1&&<button className="btn" onClick={()=>open('plan-pins')}>{i18n.t(strings.atlas.workspace.compareSaved)}</button>}
      <button className="btn" onClick={()=>open('search')}>{i18n.t(strings.atlas.workspace.searchYourWorld)}</button>
    </div>
  </Modal>
}
