import { i18n } from "../i18n"
import {strings} from '../consts/strings'
import {useTranslation} from '../i18n'
import {Bookmark, ChevronDown, Globe, Menu, NotebookPen, Search, Command, X, ChevronRight, Undo2, Redo2} from 'lucide-react'
import {actions} from './commands'
import { useEffect, useRef, useState } from 'react'
import { selectors } from '../consts/selectors'
import { useAtlas } from './context'
import type {View} from './model'

export function Mark() {
  return <svg width="31" height="31" viewBox="0 0 32 32" fill="currentColor" aria-hidden="true"><path d="M1 28 13 4h6L7 28zm10 0 10-20 3 6-7 14zm10 0 5-10 5 10z"/></svg>
}
const perspectives: [View, typeof strings.atlas.workspace.plan | typeof strings.atlas.workspace.connect | typeof strings.atlas.workspace.systems, string][] = [
  ['plan',strings.atlas.workspace.plan,'M3 4h18v16H3zM11 4v16m0-10h10'],
  ['connect',strings.atlas.workspace.connect,'M3 5h3c6 0 6 14 12 14h3M3 19h3c6 0 6-14 12-14h3M18 2l3 3-3 3m0 8 3 3-3 3'],
  ['systems',strings.atlas.workspace.systems,'M3 7l9-5 9 5v10l-9 5-9-5zM3 7l9 5 9-5m-9 5v10M7.5 4.5l9 5v5']
]

export function Header(){
  const {t}=useTranslation()
  const {go,view,open,panel,world,undo,redo,canUndo,canRedo,target,busy}=useAtlas()
  const [menu,show]=useState(false)
  const ref=useRef<HTMLDivElement>(null)
  const button=useRef<HTMLButtonElement>(null)
  useEffect(()=>{
    if(!menu) return
    const outside=(e:Event)=>{ if(e.target instanceof Node&&!ref.current?.contains(e.target)) show(false) }
    const keys=(e:KeyboardEvent)=>{if(e.key==='Escape'){show(false);button.current?.focus()}}
    document.addEventListener('pointerdown',outside)
    document.addEventListener('focusin',outside)
    document.addEventListener('keydown',keys)
    return ()=>{
      document.removeEventListener('pointerdown',outside)
      document.removeEventListener('focusin',outside)
      document.removeEventListener('keydown',keys)
    }
  },[menu])
  useEffect(()=>{show(false)},[view,panel])
  return <header className="atlas-top">
    <button className="atlas-brand" aria-label={i18n.t(strings.atlas.workspace.atlasHome)} data-testid={selectors.app.title} onClick={()=>go({view:'plan',target:'',system:''})}><Mark/><span>{t(strings.app.title)}</span></button>
    <button className="atlas-world" title={world.name} onClick={()=>open('worlds')}><Globe size={17}/><span>{world.name}</span><ChevronDown size={13}/></button>
    <nav aria-label={i18n.t(strings.atlas.workspace.atlasViews)}>
      {perspectives.map(([name,label,path])=><button key={name} type="button" aria-current={view===name?'page':undefined} onClick={()=>go({view:name})}>
        <svg width="17" height="17" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinejoin="round" strokeLinecap="round"><path d={path}/></svg>
        {t(label)}</button>)}
    </nav>
    <button className="atlas-find" onClick={()=>open('search')} aria-label={i18n.t(strings.atlas.workspace.searchAtlas)}><Search size={17}/><span>{i18n.t(strings.atlas.workspace.searchAppsCapabilitiesOrIDs)}</span><kbd className="push"><Command size={11}/> {i18n.t(strings.atlas.workspace.k)}</kbd></button>
    <button className="atlas-pin" onClick={()=>open('saved')}><Bookmark size={17}/>{i18n.t(strings.atlas.workspace.saved)}</button>
    <button className="icon-btn atlas-new" title={i18n.t(strings.atlas.workspace.captureAThought)} aria-label={i18n.t(strings.atlas.workspace.captureAThought)} onClick={()=>open('capture',target)}><NotebookPen size={17}/></button>
    <div ref={ref} className="atlas-pop">
      <button ref={button} type="button" aria-label={i18n.t(strings.atlas.workspace.workspaceMenu)} aria-expanded={menu} onClick={()=>show(!menu)} className="icon-btn">{menu?<X size={18}/>:<Menu size={18}/>}</button>
      {menu && <div className="workspace-menu">
        <div className="row workspace-summary"><div><b>{world.name}</b><small>{world.id==='scale'?'Generated · read only':`Revision ${world.revision}`}</small></div>
          <button className="icon-btn push" title={i18n.t(strings.atlas.workspace.undo)} disabled={!canUndo||busy} onClick={()=>void undo().catch(()=>undefined)}><Undo2 size={16}/></button>
          <button className="icon-btn" title={i18n.t(strings.atlas.workspace.redo)} disabled={!canRedo||busy} onClick={()=>void redo().catch(()=>undefined)}><Redo2 size={16}/></button></div>
        {actions().map(([label,Icon,key,focus])=><button className={'menu-action menu-'+key} key={label} onClick={()=>{show(false);open(key,focus??(key==='capture'?target:''))}}>
          <Icon size={17}/>{label}<ChevronRight className="push" size={13}/></button>)}
      </div>}
    </div>
  </header>
}
