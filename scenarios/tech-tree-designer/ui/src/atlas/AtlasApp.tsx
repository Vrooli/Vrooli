import { Progress } from './Progress'
import { strings } from "../consts/strings"
import { i18n } from "../i18n"
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { selectors } from '../consts/selectors'
import { SaveStatus, AtlasContext, useAtlas } from './context'
import { useNavigation } from './navigation'
import { useInventory, useWorkspace } from './useWorkspace'
import { useLocalView, usePreferences } from './preferences'
import { useMeasure } from './measures'
import { project } from './projection'
import {ConflictNotice} from './shared'
import { Header, Mark } from './Header'
import type { Snapshot } from './client'
import type { Atlas } from './model'
import { PlanPanel, PlanView } from './plan'
import './shell.css'

const Assessment=lazy(()=>import('./assessment'))
const ConnectView=lazy(()=>import('./connect').then(m=>({default:m.ConnectView})))
const SystemsView=lazy(()=>import('./systems').then(m=>({default:m.SystemsView})))
const SystemsPanel=lazy(()=>import('./systems').then(m=>({default:m.SystemsPanel})))
const InsightPanel=lazy(()=>import('./insight').then(m=>({default:m.InsightPanel})))
const ReviewPanel=lazy(()=>import('./review').then(m=>({default:m.ReviewPanel})))
const StrategyPanel=lazy(()=>import('./strategy').then(m=>({default:m.StrategyPanel})))
const SearchPanel=lazy(()=>import('./Search').then(m=>({default:m.SearchPanel})))
const SavedPanel=lazy(()=>import('./Search').then(m=>({default:m.SavedPanel})))
const Settings=lazy(()=>import('./Settings').then(m=>({default:m.Settings})))
const Worlds=lazy(()=>import('./Worlds').then(m=>({default:m.Worlds})))
const History=lazy(()=>import('./Worlds').then(m=>({default:m.History})))

function Panels() {
  const {panel}=useAtlas()
  switch(panel){
    case '': return null
    case 'assessment': return <Assessment/>
    case 'worlds': return <Worlds/>
    case 'history': return <History/>
    case 'settings': case 'help': case 'imports': case 'capabilities': return <Settings key={panel}/>
    case 'search': return <SearchPanel/>
    case 'saved': return <SavedPanel/>
    case 'routes': case 'value': case 'proof': case 'contracts': return <StrategyPanel/>
    case 'inspect': case 'fixture': case 'impact': case 'release': case 'simulate': case 'new-system': case 'unlist': case 'providers': case 'inactive': case 'shortlist': return <SystemsPanel/>
    case 'capture': case 'knowledge': case 'briefs': return <InsightPanel/>
    case 'proposals': return <ReviewPanel/>
    default: return <PlanPanel/>
  }
}

function Keyboard(){
  const {target,open,close,panel,busy,undo,redo}=useAtlas()
  useEffect(()=>{
    const key=(event: KeyboardEvent)=>{
      if(event.defaultPrevented) return
      if(event.key==='Escape' && panel && !document.querySelector('dialog[open]')){close();return}
      if(!event.ctrlKey&&!event.metaKey) return
      if(event.target instanceof HTMLElement && event.target.closest('input,select,textarea,[contenteditable=true]')) return
      if(event.key.toLowerCase()==='k'){event.preventDefault();open('search')}
      if(event.key.toLowerCase()==='i'){event.preventDefault();open('capture',target)}
      if(!busy && !panel && event.key.toLowerCase()==='z'){
        event.preventDefault();void (event.shiftKey?redo():undo()).catch(()=>undefined)
      }
    }
    window.addEventListener('keydown',key)
    return ()=>window.removeEventListener('keydown',key)
  },[busy,close,open,panel,redo,target,undo])
  return null
}

type LoadedProps = {
  nav: ReturnType<typeof useNavigation>
  store: ReturnType<typeof useWorkspace>
  scan: ReturnType<typeof useInventory>
  settings: ReturnType<typeof usePreferences>
  snapshot: Snapshot
  notify: (message:string)=>void
  message:string
}
function Workspace({nav,store,scan,settings,snapshot,notify,message}:LoadedProps){
  const {world,docs}=snapshot
  const {tiles,links}=useMemo(()=>project(docs),[docs])
  const local = useLocalView(world.id)
  const {systems,source,warnings,observedAt,revision:sourceRevision}=scan.data
  const {view,panel}=nav.place
  const measure = useMeasure({tiles,links,docs,systems,world,metric:local.metric})
  const {commit,refresh,busy,undo,redo,canUndo,canRedo,worlds,conflict}=store
  const {prefs,updatePrefs} = settings
  const atlas:Atlas={...nav,...nav.place,...local,prefs,updatePrefs,world,docs,worlds,systems,source,warnings,observedAt,sourceRevision,
    inventoryOpening:scan.initializing,refreshSource:scan.refreshSource,tiles,links,commit,refresh,busy,undo,redo,canUndo,canRedo,measure,notify}
  const {refreshSource}=scan
  useEffect(()=>{
    function refetch(){if(!document.hidden) void refreshSource()}
    if(prefs.refreshSource) document.addEventListener('visibilitychange',refetch)
    return ()=>document.removeEventListener('visibilitychange',refetch)
  },[prefs.refreshSource,refreshSource])
  return <AtlasContext.Provider value={atlas}>
    <SaveStatus.Provider value={{message,conflict,keepDraft:store.keepDraft,reload:()=>{nav.close();void refresh()}}}>
    <div className="atlas-root"  data-testid={selectors.layout.shell}>
      <Keyboard/>
      <Header/>
      <ConflictNotice/>
      <main className="atlas-work" aria-label={i18n.t(strings.atlas.workspace.workspace)} data-testid={view==='plan'?selectors.pages.ontology:view==='systems'?selectors.pages.graph:'page-connect'}>
        <Suspense fallback={<p className="atlas-notice" role="status">{i18n.t(strings.atlas.workspace.openingView)}</p>}>
          {panel!=='routes' && (view==='plan'?<PlanView/>:view==='connect'?<ConnectView/>:<SystemsView/>)}
        </Suspense>
          <Suspense fallback={null}><Panels/></Suspense>
      </main>
      <div role="status" className="atlas-toast">{message}</div>
    </div>
    </SaveStatus.Provider>
  </AtlasContext.Provider>
}

export default function AtlasApp(){
  const nav=useNavigation()
  const [message,setMessage]=useState('')
  const timer=useRef<number>()
  const notify=useCallback((text:string)=>{
    setMessage(text)
    clearTimeout(timer.current)
    timer.current=window.setTimeout(()=>setMessage(''),4200)
  },[])
  useEffect(()=>()=>clearTimeout(timer.current),[])
  const settings=usePreferences()
  const store=useWorkspace(nav.place.world,notify)
  const scan=useInventory()
  if(!store.error && !store.snapshot && store.progress?.world.id===nav.place.world) {
    return <Progress progress={store.progress} select={target=>nav.go({view:'plan',target},true)}/>
  }
  if(!store.snapshot || store.error) return <div className="atlas-entry" role="status"><Mark/>
    {store.error?<><h1>{i18n.t(strings.atlas.workspace.couldnTLoadThisWorld)}</h1><p>{store.error}</p>
      <button className="btn primary" onClick={()=>void store.refresh()}>{i18n.t(strings.errorBoundary.retry)}</button>
      {store.worlds.map(world=><button className="btn" key={world.id} onClick={()=>nav.go({world:world.id},true)}>{world.name}</button>)}
    </>:<p>{i18n.t(strings.atlas.workspace.openingAtlas)}</p>}</div>
  return <Workspace key={store.snapshot.world.id+String(store.generation)} nav={nav} settings={settings} store={store}
    scan={scan} snapshot={store.snapshot} notify={notify} message={message}/>
}
