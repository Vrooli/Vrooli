import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import {
  Archive, ArrowDownUp, Bookmark, Check, Crosshair, FileCheck2, FlaskConical, Globe, Layers,
  Lightbulb, List, Menu, Network, NotebookPen, PanelsTopLeft, Plus, ScanLine, Settings2,
  SlidersHorizontal, UsersRound, Waypoints,
} from 'lucide-react'
import { useLayoutEffect, useRef, type ReactNode } from 'react'
import { useAtlas } from '../context'
import type { Metric, Tile } from '../model'
import { childKind, hierarchy, labels } from './hierarchy'
import type { Layout, Point } from './layout'
import { gradient, metrics, metricKeys, tints, type Tint } from './palette'

export function Flyout({point, children, onClose}: {point:Point; children:ReactNode; onClose: ()=>void}) {
  const ref = useRef<HTMLDivElement>(null)
  const close = useRef(onClose)
  useLayoutEffect(() => { close.current = onClose })
  useLayoutEffect(() => {
    const layer = ref.current
    if (!layer) return
    const trigger = document.activeElement
    const rect = layer.getBoundingClientRect()
    layer.style.left = String(Math.max(6,Math.min(innerWidth - rect.width - 8,point.x - rect.width))) + 'px'
    const top = Math.max(8, point.y - 54)
    const bottom = Math.max(8, innerHeight - point.y - 13)
    const above = rect.height > bottom && top > bottom
    // Keep the launching control reachable while the menu scrolls.
    layer.style.maxHeight = String(Math.max(96, above ? top : bottom)) + 'px'
    layer.style.top = String(above ? Math.max(8, top + 4 - rect.height) : point.y + 5) + 'px'
    const candidates = () => [...layer.querySelectorAll<HTMLButtonElement>('button:enabled')]
    const outside = (e: Event) => {
      if (!(e.target instanceof Node) || layer.contains(e.target)) return
      // A second press on the opening button is handled by its toggle.
      if (trigger?.getAttribute('aria-expanded') === 'true' && trigger.contains(e.target)) return
      close.current()
    }
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        close.current()
        if (trigger instanceof HTMLElement) trigger.focus({preventScroll:true})
      }
      if (!['ArrowDown','ArrowUp','Home','End'].includes(e.key)) return
      e.preventDefault()
      const items = candidates()
      const current = items.findIndex(el => el === document.activeElement)
      const index = e.key === 'Home' ? 0 : e.key === 'End' ? items.length-1 : current + (e.key === 'ArrowDown' ? 1 : -1)
      items[(items.length+index)%items.length]?.focus()
    }
    candidates()[0]?.focus({preventScroll:true})
    document.addEventListener('pointerdown',outside)
    document.addEventListener('focusin',outside)
    layer.addEventListener('keydown',key)
    const dismiss = () => close.current()
    window.addEventListener('resize',dismiss)
    return () => {
      document.removeEventListener('pointerdown',outside)
      document.removeEventListener('focusin',outside)
      layer.removeEventListener('keydown',key)
      window.removeEventListener('resize',dismiss)
    }
  },[point])
  return <div className="plan-flyout plan-actions" ref={ref}>{children}</div>
}

export function MetricMenu({pick}: {pick: (key:Metric)=>void}) {
  const { metric } = useAtlas()
  const group = (key: Metric) => key === 'tam' ? 'Market & delivery' : key === 'links' ? 'Plan' : key === 'gaps' ? 'Understanding' : null
  return <div className="plan-actions plan-metrics">
    {metricKeys.map(key=><div key={key}>
      {group(key) && <div className="eyebrow">{group(key)}</div>}
      <button onClick={()=>pick(key)} aria-pressed={metric===key}>
        <i style={{background:gradient(key)}}/>
        <span>{metrics[key][0]}<small>{metrics[key][1]}</small></span>
        {metric===key && <Check className="push" size={16}/>}
      </button>
    </div>)}
  </div>
}

interface ViewProps {
  mode: Layout
  dense: boolean
  arranging: boolean
  tint: Tint
  setMode: (mode: Layout)=>void
  setTint: (tint: Tint)=>void
  toggleDensity: ()=>void
  toggleArrange: ()=>void
  dismiss: ()=>void
}
export function ViewMenu({mode,dense,arranging,tint,setMode,setTint,toggleDensity,toggleArrange,dismiss}: ViewProps) {
  const {metric,world,open,pinned} = useAtlas()
  const modes: Layout[] = ['Tiles','Overview','Branches','List']
  return <>
    <div className="eyebrow">{i18n.t(strings.atlas.plan.layout)}</div>
    <div className="plan-layouts">
      {modes.map(name=><button key={name} aria-pressed={mode===name} onClick={()=>setMode(name)}>
        {name==='List' ? <List size={30}/> : <i/>}{name}
      </button>)}
    </div>
    <hr/>
    <div className="eyebrow">{i18n.t(strings.atlas.plan.colorBy)}</div>
    {tints.map((entry,i)=><button key={entry} onClick={()=>setTint(entry)} aria-pressed={metric==='count' && entry===tint}>
      <i className={'plan-swatch swatch-'+String(i)}/>{entry}{metric==='count' && entry===tint && <Check className="push" size={16}/>}
    </button>)}
    <hr/>
    {world.id !== 'scale' && <button onClick={toggleArrange}><PanelsTopLeft size={17}/>{arranging ? 'Finish arranging' : 'Arrange tiles'}</button>}
    <button onClick={toggleDensity}><ScanLine size={17}/>{dense ? 'Less detail' : 'More detail'}</button>
    <button onClick={()=>{dismiss();open('plan-inspect')}}><Menu size={17}/>{i18n.t(strings.atlas.plan.inspectSelection)}</button>
    {pinned.length>0 && <button onClick={()=>{dismiss();open('plan-pins')}}><Bookmark size={17}/>{'Compare saved branches · '+String(pinned.length)}</button>}
    <button onClick={()=>{dismiss();open('plan-archive')}}><Archive size={17}/>{i18n.t(strings.atlas.plan.archivedItems)}</button>
    <button onClick={()=>{dismiss();open('settings')}}><Settings2 size={17}/>{i18n.t(strings.atlas.plan.mapPreferences)}</button>
  </>
}

export function Tools({tile, dismiss, center, focus}: {
  tile?: Tile; dismiss?: ()=>void; center?: ()=>void; focus?: ()=>void
}) {
  const a = useAtlas()
  const tree = hierarchy(a)
  const id = tile?.id ?? ''
  const child = childKind(tile)
  const editable = a.world.id !== 'scale'
  // Only the floating menu needs a local dismissal. A modal is replaced by
  // the destination in one navigation, without scheduling a history back.
  const run = (f: () => void) => () => { dismiss?.(); f() }
  // The selection stays with the tile. Panel focus can name a separate
  // resource, such as a proposal revision or a specific release.
  const show = (panel:string, subject = id) => run(()=>a.go({target:id,system:'',panel,focus:subject},!!a.panel))
  const release = tile?.kind==='app' && a.docs.some(d=>d.kind==='release' && d.id===id)
  return <div className="plan-actions">
    {focus && <button onClick={run(focus)}><Crosshair size={17}/>{i18n.t(strings.atlas.plan.focus)}</button>}
    {editable && <>
      {tile && <button onClick={show('edit')}><SlidersHorizontal size={17}/>{i18n.t(strings.atlas.plan.edit)} {labels[tile.kind].toLowerCase()}</button>}
      {child && <button onClick={show('add')}><Plus size={17}/>{i18n.t(strings.atlas.plan.add)} {labels[child].toLowerCase()}</button>}
      <button onClick={show('grow')}><Layers size={17}/>{child ? 'Generate branch' : 'Generate description'}</button>
    </>}
    {id && <button onClick={run(()=>{a.pin(id);if (a.panel) a.close()})}><Bookmark size={17}/>{a.pinned.includes(id) ? 'Unsave' : 'Save'}</button>}
    {center && <button onClick={run(center)}><Crosshair size={17}/>{child && id ? 'Center branch' : 'Show full tree'}</button>}
    <button onClick={run(()=>a.go({target:id,view:'connect',system:''},!!a.panel))}><Waypoints size={17}/>{i18n.t(strings.atlas.plan.findProviders)}</button>
    <button onClick={run(()=>a.go({target:id,view:'systems',system:''},!!a.panel))}><Network size={17}/>{i18n.t(strings.atlas.plan.planDependencies)}</button>
    {editable && <>
      <hr/>
      <button onClick={show('value',tile?.kind==='app'?id:'')}><SlidersHorizontal size={17}/>{tile?.kind==='app' ? 'Edit assumptions' : 'Market budgets'}</button>
      {tile?.kind==='app' && <button onClick={show('release')}><Network size={17}/>{i18n.t(strings.atlas.plan.planThisRelease)}</button>}
      <button onClick={show('proof')}><FileCheck2 size={17}/>{i18n.t(strings.atlas.plan.rulesEvidence)}</button>
      {tile && <button onClick={show('simulate')}><FlaskConical size={17}/>{i18n.t(strings.atlas.plan.simulate)}</button>}
      <button onClick={show('knowledge')}><Lightbulb size={17}/>{i18n.t(strings.atlas.plan.understanding)}</button>
      <button onClick={show('capture')}><NotebookPen size={17}/>{i18n.t(strings.atlas.plan.captureAThought)}</button>
      <button onClick={show('briefs',release?id:'')}><UsersRound size={17}/>{i18n.t(strings.atlas.plan.contributors)}</button>
      <button onClick={show('proposals','')}><ArrowDownUp size={17}/>{i18n.t(strings.atlas.plan.designProposals)}</button>
      <hr/>
      <button onClick={show('worlds','')}><Globe size={17}/>{i18n.t(strings.atlas.plan.compareOrForkWorlds)}</button>
      <button onClick={show('plan-archive')}><Archive size={17}/>{i18n.t(strings.atlas.plan.archivedItems)}<span className="push muted">{tree.archived.length}</span></button>
    </>}
  </div>
}
