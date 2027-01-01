import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import {
  ChartNoAxesCombined, ChevronDown, ChevronRight, Layers, List, PanelRight, PanelsTopLeft, Plus,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useAtlas } from '../context'
import type { Tile } from '../model'
import { Modal, Travel } from '../shared'
import { Flyout, MetricMenu, Tools, ViewMenu } from './Controls'
import { ArchivePanel, Editor } from './Editor'
import { Grow } from './Grow'
import { ComparePins, Inspector, PlanList } from './Inspector'
import { PlanMap } from './Map'
import { hierarchy, labels } from './hierarchy'
import type { Layout, Point } from './layout'
import { metrics, Palette, type Tint } from './palette'
import './plan.css'

type Menu = {kind:'view'|'metrics'|'tools'|'context'; point:Point; tile?:Tile}

function usePalette(tint:Tint) {
  const a = useAtlas()
  const tree = hierarchy(a)
  const {metric,measure,docs} = a
  return useMemo(()=>new Palette(tree,{metric,measure,docs},tint),[tree,metric,measure,docs,tint])
}

function Crumbs({select}: {select: (id:string)=>void}) {
  const a = useAtlas()
  const tree = hierarchy(a)
  return <div className="plan-crumbs">
    <button onClick={()=>select('')} title={a.world.name}><span>{a.world.name}</span></button>
    {a.target && <button className="plan-lineage" aria-label={'Path to '+(tree.byId.get(a.target)?.name ?? a.world.name)} onClick={()=>a.open('plan-path')}>…</button>}
    {tree.path(a.target).map(tile=><button key={tile.id} title={tile.name} onClick={()=>select(tile.id)}>
      <ChevronRight size={12}/><span>{tile.name}</span>
    </button>)}
  </div>
}

export function PlanView() {
  const a = useAtlas()
  const {target,metric,world,setMetric,go,open,panel} = a
  const [mode,setMode] = useState<Layout>('Tiles')
  const [tint, setTint] = useState<Tint>('Sector')
  const [dense,setDense] = useState(false)
  const [arranging,setArranging] = useState(false)
  const [wide,setWide] = useState(false)
  const [menu,setMenu] = useState<Menu>()
  const [base,setBase] = useState('')
  const [fit,setFit] = useState(0)
  const palette = usePalette(tint)
  const tree = palette.tree
  const tile = tree.byId.get(target)
  const scale = world.id === 'scale'
  const selectedBase = base && tree.path(target).some(t=>t.id===base) ? base : ''
  const zoom = useCallback(()=>setMode('Tiles'),[])
  const hide = () => setMenu(undefined)
  const choose = (next:Layout) => {
    setMode(next)
    if (next !== 'Tiles') setArranging(false)
    if (next === 'Overview') go({target:''})
    if (next !== 'Branches') setBase('')
    hide()
  }
  const arrange = () => {
    if (!arranging) {
      choose('Tiles')
      a.notify('Drag a tile to preview its new placement, or select it to edit.')
    }
    setArranging(!arranging)
    hide()
  }
  const select = (id:string) => {
    const sheet = tree.byId.get(id)?.kind==='app' && innerWidth <= 960
    if (mode==='Overview') setMode('Tiles')
    if (!id && !target) setFit(n=>n+1)
    go({target:id,system:'',panel:sheet?'plan-inspect':''})
    hide()
  }
  const toggle = (kind:Menu['kind'],el:HTMLElement) => {
    const rect = el.getBoundingClientRect()
    setMenu(current=>current?.kind === kind ? undefined : {kind, point:{x:rect.right,y:rect.bottom}})
  }
  useEffect(()=>{
    if (panel) {setMenu(undefined);return}
    const key = (e:KeyboardEvent) => {
      if (e.target instanceof Element && e.target.closest('input,select,textarea,[contenteditable]')) return
      if (e.key === 'Escape') setArranging(false)
      if (e.key === 'F2' && target && !scale) {
        e.preventDefault()
        open('edit',target)
      }
    }
    window.addEventListener('keydown',key)
    return ()=>window.removeEventListener('keydown',key)
  },[target,panel,open,scale])
  useEffect(()=>{
    if (target && mode==='Overview') setMode('Tiles')
  },[mode,target])
  useEffect(()=>{
    // Undo, another writer, or a saved URL can point at an inactive branch.
    if (!target || panel || tree.has(target)) return
    const parent = tree.path(target).reverse().find(t=>tree.has(t.id))
    go({target:parent?.id ?? '', system:''},true)
  },[go,target,panel,tree])

  return <section className={'plan-view'+(wide?' plan-wide':'')} aria-label={i18n.t(strings.atlas.plan.plan)}>
    <div className="plan-main">
      <div className="toolbar plan-toolbar">
        <Travel/>
        <Crumbs select={select}/>
        <button type="button" className="btn plan-metric" aria-label={'Map metric · '+metrics[metric][0]} aria-expanded={menu?.kind==='metrics'}
          onClick={e=>toggle('metrics',e.currentTarget)}>
          <ChartNoAxesCombined size={16}/><span>{metrics[metric][0]}
            {world.id==='learning' && ['tam','earn','paid'].includes(metric) && <small>{i18n.t(strings.atlas.plan.sampleUSD)}</small>}</span>
          <ChevronDown size={13}/>
        </button>
        {!scale && <button type="button" className="btn plan-arrange" aria-pressed={arranging} aria-label={arranging?'Finish arranging':'Arrange tiles'} onClick={arrange}>
          <PanelsTopLeft size={17}/><span>{arranging?'Done':'Arrange'}</span>
        </button>}
        <button type="button" className="btn plan-view-options" onClick={e=>toggle('view',e.currentTarget)} aria-label={i18n.t(strings.atlas.plan.viewOptions)} aria-expanded={menu?.kind==='view'}>
          <Layers size={17}/><span>{i18n.t(strings.atlas.plan.view)}</span><ChevronDown size={16}/>
        </button>
        <button type="button" className="icon-btn" onClick={()=>open('plan-inspect')} aria-label={i18n.t(strings.atlas.plan.inspectSelection)}><List size={17}/></button>
        <button type="button" className="icon-btn plan-side" onClick={()=>setWide(!wide)} aria-label={i18n.t(strings.atlas.plan.toggleInspector)} aria-pressed={!wide}><PanelRight size={17}/></button>
      </div>
      {!tree.children().length ? <div className="plan-empty">
        <h2>{i18n.t(strings.atlas.plan.whatShouldThisWorldContain)}</h2>
        <p>{i18n.t(strings.atlas.plan.addYourFirstSectorOrReviewAProposed)}</p>
        <div className="row">
          <button className="btn primary" onClick={()=>open('add')}><Plus size={17}/>{i18n.t(strings.atlas.plan.addSector)}</button>
          <button className="btn" onClick={()=>open('grow')}><Layers size={17}/>{i18n.t(strings.atlas.plan.generateBranch)}</button>
        </div>
        {tree.archived.length>0 && <button className="btn" onClick={()=>open('plan-archive')}>{i18n.t(strings.atlas.plan.restoreArchivedItems)}</button>}
      </div> : mode==='List' ? <PlanList palette={palette} flat select={select} key={target}/>
        : <PlanMap key={fit} palette={palette} mode={mode} dense={dense} arranging={arranging} base={selectedBase}
          onCenter={id=>{setBase(id);select(id)}} onSelect={select} onZoom={zoom} onPlace={(item,place)=>go({target:item.id,panel:'arrange',focus:JSON.stringify(place)})}
          onMenu={(subject,point)=>setMenu({kind:'context',point,tile:subject})}/>}
    </div>
    {!wide && <section key={target} className="plan-inspector" aria-label={i18n.t(strings.atlas.plan.planInspector)}>
      <Inspector palette={palette} select={select} tools={point=>setMenu({kind:'tools',point,tile})}/>
    </section>}
    {menu && <Flyout point={menu.point} onClose={hide}>
      {menu.kind==='metrics' && <MetricMenu pick={key=>{setMetric(key);setTint('Sector');hide()}}/>}
      {menu.kind==='view' && <ViewMenu mode={mode} dense={dense} arranging={arranging} tint={tint} setMode={choose}
        setTint={value=>{setMetric('count');setTint(value);hide()}} toggleArrange={arrange}
        toggleDensity={()=>{setDense(!dense);if (mode!=='Branches') setMode('Tiles');hide()}} dismiss={hide}/>}
      {(menu.kind==='tools' || menu.kind==='context') && <>
        <div className="eyebrow">{menu.tile?.name ?? world.name}</div>
        <Tools tile={menu.tile} dismiss={hide} focus={menu.kind==='context' ? ()=>select(menu.tile?.id ?? '') : undefined}
          center={mode==='Branches' ? ()=>{
            const id = menu.tile && menu.tile.kind!=='app' ? menu.tile.id : ''
            setBase(id)
            select(id)
          } : undefined}/>
      </>}
    </Flyout>}
  </section>
}

function InspectSheet() {
  const {target,world,close,go,open,pin,pinned} = useAtlas()
  const palette = usePalette('Sector')
  const tile = palette.tree.byId.get(target)
  return <Modal title={tile?.name ?? world.name} subtitle={tile ? labels[tile.kind] : world.description} onClose={close} className="plan-sheet">
    <Inspector key={target} palette={palette} sheet
      select={id=>go({target:id,panel:'plan-inspect'},true)} tools={()=>open('plan-tools',target)}/>
    {tile && <button className="btn" onClick={()=>pin(target)}>{pinned.includes(target)?'Unsave':'Save branch'}</button>}
  </Modal>
}

export function PlanPanel() {
  const a = useAtlas()
  const {world,target,panel,focus,close} = a
  if (panel==='plan-pins') return <ComparePins/>
  if (panel==='plan-path') return <Modal title={world.name} onClose={close}>
    <div className="plan-actions">
      <button onClick={()=>a.go({target:''},true)}>{world.name}</button>
      {hierarchy(a).path(target).map(t=><button key={t.id} onClick={()=>a.go({target:t.id},true)}>
        <ChevronRight size={14}/>{t.name}
      </button>)}
    </div>
  </Modal>
  if (panel==='plan-inspect') return <InspectSheet/>
  if (panel==='plan-metrics') return <Modal title={i18n.t(strings.atlas.plan.mapMetric)} subtitle="Area stays tied to app count." onClose={close}>
    <MetricMenu pick={key=>{a.setMetric(key);close()}}/>
  </Modal>
  if (panel==='plan-tools') {
    const tile = hierarchy(a).byId.get(target)
    return <Modal title={tile?.name ?? world.name} onClose={close}>
      <Tools tile={tile}/>
    </Modal>
  }
  if (panel==='plan-archive') return <ArchivePanel/>
  if (!['edit','add','arrange','grow'].includes(panel)) return null
  if (world.id==='scale') return <Modal title={i18n.t(strings.atlas.plan.scaleStudy)} onClose={close}>{i18n.t(strings.atlas.plan.switchToAnEditableWorldToSaveChanges)}</Modal>
  const key = [world.id,panel,target,focus].join('/')
  if (panel==='grow') return <Grow key={key}/>
  return <Editor key={key}/>
}
