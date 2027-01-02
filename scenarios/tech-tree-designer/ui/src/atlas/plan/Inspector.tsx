import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import {
  ArrowUpRight, Bookmark, Box, ChartColumn, ChartNoAxesCombined, ChevronDown, ChevronLeft,
  ChevronRight, Crosshair, FileCheck2, FlaskConical, GitCompare, Layers, Lightbulb, Link2, Network,
  Plus, Search, SlidersHorizontal, type LucideIcon,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { useAtlas } from '../context'
import { Modal } from '../shared'
import type { Tile } from '../model'
import { ValueSummary } from '../strategy/Value'
import { valueMetric } from '../strategy/model'
import { childKind, fmt, hierarchy, labels, normalize, plural, type Hierarchy } from './hierarchy'
import { metrics, type Palette } from './palette'
import type { Point } from './layout'

function Distribution({tree, tile}: {tree:Hierarchy; tile?:Tile}) {
  const items = tree.children(tile?.id)
  const [message, setMessage] = useState('')
  const kind = childKind(tile)
  if (!kind || !items.length || (kind === 'app' && items.length < 7)) return null
  const stride = Math.ceil(items.length / (kind === 'app' ? 6 : 24))
  const bars = []
  let peak = 1
  for (let start = 0; start < items.length; start += stride) {
    const group = items.slice(start,start+stride), first = group[0]
    if (!first) continue
    let count = 0, mapped = 0
    for (const t of group) {
      const item = tree.summary(t.id)
      count += item.apps
      mapped += item.mapped
    }
    peak = Math.max(peak,count)
    const name = group.length === 1 ? first.name : plural[kind]+' '+fmt(start+1)+'–'+fmt(start+group.length)
    bars.push({id:first.id,count,mapped,color:tree.color(first),text:name+' · '+fmt(mapped)+' mapped of '+fmt(count)})
  }
  return <section className="plan-distribution">
    <div className="row"><span className="eyebrow">{kind === 'app' ? 'Mapped share by group' : 'Apps by '+labels[kind].toLowerCase()}</span>
      <ChartColumn className="push" size={14}/></div>
    <div className="plan-bars">{bars.map(({id,count,mapped,color,text})=>{
      const gap = 100 - 100*mapped/Math.max(1,count)
      return <button key={id} aria-label={text} onPointerEnter={()=>setMessage(text)} onFocus={()=>setMessage(text)} onClick={()=>setMessage(text)}>
        <i style={{height:String(Math.max(4,count*100/peak))+'%',background:'linear-gradient('+color+'59 '+String(gap)+'%,'+color+' '+String(gap)+'%)'}}/>
      </button>
    })}</div>
    <output>{message || (stride>1 ? 'Up to '+fmt(stride)+' '+plural[kind].toLowerCase()+' per bar' : 'Height shows app count')+' · Solid shows mapped'}</output>
  </section>
}

function Action({icon:Icon, label, value, onClick}: {icon:LucideIcon; label:string; value?:string; onClick: ()=>void}) {
  return <button type="button" className="plan-action" onClick={onClick}>
    <Icon size={17}/>{label}{value ? <span>{value}</span> : <ArrowUpRight size={13} className="push"/>}
  </button>
}

function AppDetails({tile}: {tile:Tile}) {
  const a = useAtlas()
  const tree = hierarchy(a)
  const match = tree.firstMatch.get(normalize(tile.name))
  const connections = a.links.filter(l=>l.target === tile.id)
  const link = connections.find(l=>l.status === 'accepted' && ['compose','reuse','merge'].includes(l.relation))
    ?? connections.find(l=>l.status === 'accepted') ?? connections[0]
  const total = tree.summary(tile.id)
  const system = link?.system ?? match ?? ''
  return <>
    <div className="plan-passport" style={{backgroundImage:'radial-gradient(ellipse at 0% 0%,'+tree.color(tile)+'32,transparent 75%), repeating-linear-gradient(-45deg,transparent 0 6px,#99aaff08 6px 7px)'}}>
      <div className="row"><Box size={31} color={tree.color(tile)}/><span className="push">{total.mapped ? 'Mapped' : 'Planned'} · {a.world.name}</span></div>
      <p>{tile.description || 'Define who will use this app, what it owns and how to recognize a successful outcome.'}</p>
    </div>
    <div className="plan-signals">
      <Action label={i18n.t(strings.atlas.plan.providers)} icon={GitCompare} value={link?.relation ?? (match ? 'Name match' : 'Find matches')}
        onClick={()=>a.go({view:'connect',target:tile.id,system})}/>
      <Action label={i18n.t(strings.atlas.plan.mappingReview)} icon={FileCheck2} value={link?.status ?? 'Unreviewed'} onClick={()=>a.go({view:'connect',target:tile.id,system})}/>
      {a.world.id !== 'scale' && <>
        {!valueMetric(a.metric) && <Action icon={Network} label={i18n.t(strings.atlas.plan.planDependencies)} onClick={()=>a.go({view:'systems',target:tile.id,system:''})}/>}
        <Action icon={FlaskConical} label={i18n.t(strings.atlas.plan.simulation)} onClick={()=>a.open('simulate',tile.id)}/>
        <Action icon={Lightbulb} label={i18n.t(strings.atlas.plan.understanding)} onClick={()=>a.open('knowledge',tile.id)}/>
      </>}
    </div>
  </>
}

function Basis({tile}: {tile:Tile}) {
  const reference = tile.source || tile.ref
  const importedKind = 'legacyKind' in tile && typeof tile.legacyKind === 'string' ? tile.legacyKind : ''
  if (!importedKind && !reference && !tile.notes && !tile.generatedBy && !tile.outcome && !tile.excludes) return null
  return <details className="plan-basis">
    <summary>{i18n.t(strings.atlas.plan.basisSources)}</summary>
    {tile.notes && <p>{tile.notes}</p>}
    {importedKind && <p>{importedKind} · {tile.ref ?? tile.id}</p>}
    {reference && <p>{/^https?:\/\//i.test(reference)
      ? <a href={reference} target="_blank" rel="noopener noreferrer">{reference}</a> : reference}</p>}
    {tile.outcome && <p>{i18n.t(strings.atlas.plan.outcome)} {tile.outcome}</p>}
    {tile.excludes && <p>{i18n.t(strings.atlas.plan.excluded)} {tile.excludes}</p>}
    {typeof tile.generatedBy==='string' && tile.generatedBy && <p>{i18n.t(strings.atlas.plan.draftedWith)} {tile.generatedBy}</p>}
  </details>
}

interface ListProps { palette: Palette; flat?:boolean; select: (id:string)=>void }
export function PlanList({palette,flat,select}: ListProps) {
  const {target,world} = useAtlas()
  const tree = palette.tree
  const current = tree.byId.get(target)
  const parent = flat && current?.kind === 'app' ? current.parent : target
  const children = tree.children(parent)
  const [offset, setOffset] = useState(0)
  const [query, setQuery] = useState('')
  const page = flat ? 100 : 40
  const rows = useMemo(()=>{
    const q = normalize(query)
    return q ? children.filter(t=>normalize(t.name+' '+t.id+' '+(t.aliases ?? []).join(' ')).includes(q)) : children
  },[children,query])
  const peak = useMemo(()=>children.reduce((max,child)=>Math.max(max,tree.count(child.id)),1),[children,tree])
  const kind = childKind(tree.byId.get(parent))
  const showCounts = tree.count(parent)>0
  const start = offset >= rows.length ? 0 : offset
  if (!kind) return null
  const next = (n:number) => setOffset(Math.max(0,Math.min(n,rows.length)))
  return <section className={'plan-children'+(flat ? ' plan-list' : '')}>
    {flat && <div className="row"><h2>{tree.byId.get(parent)?.name ?? world.name}</h2>
      <span className="push muted">{fmt(children.length)} {plural[kind].toLowerCase()}</span></div>}
    {(flat || children.length > page) && <input type="search" aria-label={i18n.t(strings.atlas.plan.filterThisBranch)} placeholder={i18n.t(strings.atlas.plan.filterThisBranch)} value={query}
      onChange={e=>{setOffset(0);setQuery(e.target.value)}}/>}
    <div className="row plan-list-label"><span className="eyebrow">{plural[kind]}</span>
      <span className="push">{palette.active ? metrics[palette.metric][0] : kind==='app' ? 'Status' : showCounts ? 'Apps' : ''}</span></div>
    {rows.slice(start,start+page).map(t=>{
      const {label} = palette.get(t)
      return <button className="plan-child" key={t.id} onClick={()=>select(t.id)} aria-current={t.id===target?'location':undefined}>
        <i style={{backgroundColor:palette.active ? 'var(--accent)' : tree.color(t)}}/><span>{t.name}</span>
        {!palette.active && kind!=='app' && showCounts && <span className="plan-strip"><i style={{background:tree.color(t),width:String(100*tree.count(t.id)/peak)+'%'}}/></span>}
        <span className="plan-reading">{label}</span>
      </button>
    })}
    {!rows.length && <p>{children.length ? 'No matching items here.' : 'This branch is empty.'}</p>}
    {rows.length>page && <div className="row plan-pages">
      <button className="icon-btn" aria-label={i18n.t(strings.atlas.plan.previousItems)} disabled={!start} onClick={()=>next(start-page)}><ChevronLeft size={16}/></button>
      <span>{fmt(start+1)}–{fmt(Math.min(rows.length,start+page))} {i18n.t(strings.atlas.plan.of)} {fmt(rows.length)}</span>
      <button className="icon-btn" aria-label={i18n.t(strings.atlas.plan.nextItems)} disabled={start+page>=rows.length} onClick={()=>next(start+page)}><ChevronRight size={16}/></button>
    </div>}
  </section>
}

export function ComparePins() {
  const a = useAtlas()
  const tree = hierarchy(a)
  const metric = a.metric
  const title = 'Compare saved branches'
  return <Modal title={title} subtitle={a.world.name} onClose={a.close}>
    <p>{a.pinned.length ? 'Each row counts its own applications, including any saved sub-branches.' : 'Save a branch from its inspector to add it here.'}</p>
    {a.pinned.map(id=>{
      const tile = tree.byId.get(id)
      const total = tree.summary(id)
      const active = tree.has(id)
      const planned = total.apps-total.mapped
      const share = total.apps ? planned/total.apps : 0
      const status = !active ? 'Unavailable' : total.apps
        ? fmt(planned)+' / '+fmt(total.apps)+' planned · '+String(Math.round(share*100))+'%'
        : tree.childLabel(id) || 'No apps yet'
      return <div className="row plan-saved" key={id}>
        <button disabled={!active} onClick={()=>a.go({view:'plan',target:id,system:''},true)}>
          <small>{tree.path(id).slice(0,-1).map(t=>t.name).join(' / ')}</small>
          <b>{tile?.name ?? id}</b>
          <span>{status}</span>
          {total.apps>0 && tile && <i style={{background:'linear-gradient(90deg,'+tree.color(tile)+' '+String(share*100)+'%,var(--line) 0)'}}/>}
          {metric!=='count' && active && <span>{metrics[metric][0]+' · '+a.measure(id).label}</span>}
        </button>
        <button className="icon-btn" aria-label={'Unsave '+(tile?.name ?? id)} onClick={()=>a.pin(id)}><Bookmark size={16} fill="currentColor"/></button>
      </div>
    })}
  </Modal>
}

interface InspectorProps {
  palette: Palette
  select: (id:string)=>void
  tools: (point: Point)=>void
  sheet?:boolean
}
export function Inspector({palette,select,tools,sheet}: InspectorProps) {
  const a = useAtlas()
  const {target:id,world,open,go,pin,pinned,metric} = a
  const tree = palette.tree
  const tile = tree.byId.get(id)
  const total = tree.summary(id)
  const app = tile?.kind === 'app'
  const economic = valueMetric(metric)
  const scale = world.id === 'scale'
  const child = childKind(tile)
  const current = a.measure(id,metric)
  const control = {onClick:()=>go({world:scale ? 'learning' : 'scale'})}
  const title = tile ? labels[tile.kind] : world.id==='learning' && economic ? 'Sample markets' : world.name
  const sample = !tile && world.id==='learning' && tree.has('seat-handoff')
  return <div className="plan-subject">
    {!sheet && <div className="row plan-label">
      <span className="eyebrow">{title}</span>
      {tile ? <button className="icon-btn push" aria-label={i18n.t(strings.atlas.plan.saveBranch)} aria-pressed={pinned.includes(id)} onClick={()=>pin(id)}>
        <Bookmark size={17} fill={pinned.includes(id)?'currentColor':'none'}/>
      </button> : <button type="button" className="push plan-switch" {...control}>{scale ? 'Learning systems' : 'Scale example'} <ArrowUpRight size={12}/></button>}
    </div>}
    {!sheet && tile && <h2>{tile.name}</h2>}
    {economic && <ValueSummary/>}
    {!economic && metric !== 'count' && <div className="plan-scope">
      <button className="plan-select-metric" onClick={()=>open('plan-metrics')}>{metrics[metric][0]}<ChevronDown size={14}/></button>
      <strong>{current.label}</strong>
      <p>{current.detail ?? metrics[metric][1]}</p>
      {metric==='links' && total.matches>0 && <p>{fmt(total.matches)} {i18n.t(strings.atlas.plan.matchingInventoryNamesUnverified)}</p>}
      <button className="btn primary" onClick={()=>metric==='links' ? go({view:'connect',target:id,system:''}) : open('knowledge',id)}>
        {metric==='links' ? <><Link2 size={16}/>{i18n.t(strings.atlas.plan.reviewProviders)}</> : <><Lightbulb size={16}/>{i18n.t(strings.atlas.plan.exploreUnderstanding)}</>}
      </button>
    </div>}
    {metric==='count' && !app && <>
      {total.apps ? <>
      <div className="plan-quantity">{fmt(total.apps)} <span>{total.apps===1 ? 'app' : 'apps'}</span></div>
      <div className="plan-meter"><i style={{width:String(total.apps ? total.mapped*100/total.apps : 0)+'%'}}/><i/></div>
      <div className="row plan-breakdown"><span>{fmt(total.mapped)} {i18n.t(strings.atlas.plan.mapped)}</span><span className="push">{fmt(total.apps-total.mapped)} {i18n.t(strings.atlas.plan.planned)}</span></div>
      <Distribution tree={tree} tile={tile}/>
      </> : <>
        <div className="plan-quantity">{tree.childLabel(id) || 'No apps yet'}</div>
        {child && <p>{tree.children(id).length
          ? 'This branch contains no applications yet. Select a '+labels[child].toLowerCase()+' to continue planning.'
          : 'Add '+(child==='app'?'an ':'a ')+labels[child].toLowerCase()+' or review a proposed branch.'}</p>}
        {!tile && world.description && <p>{world.description}</p>}
      </>}
      {tile?.description && <p>{tile.description}</p>}
      {!scale && <button className="btn primary plan-lead" onClick={()=>open('grow',id)}><Layers size={17}/>{i18n.t(strings.atlas.plan.generateBranch)}</button>}
    </>}
    {app && !economic && <AppDetails tile={tile}/>}
    {metric==='count' && app && !scale && <button className="btn primary plan-lead" onClick={()=>open('release',id)}>
      <Box size={16}/>{i18n.t(strings.atlas.plan.planThisRelease)}</button>}
    {!economic && !scale && <Action label={i18n.t(strings.atlas.plan.comparePaths)} icon={ChartNoAxesCombined} onClick={()=>open('routes')}/>}
    <div className="plan-quick">
      {tile && !scale && <button className="btn" onClick={()=>open('edit',id)}><SlidersHorizontal size={15}/>{i18n.t(strings.atlas.plan.edit)}</button>}
      {child && !scale && <button className="btn" onClick={()=>open('add',id)}><Plus size={15}/>{i18n.t(strings.atlas.plan.add)}</button>}
      <button className="btn" onClick={e=>{
        const rect = e.currentTarget.getBoundingClientRect()
        tools({x:rect.right,y:rect.bottom})
      }}>{i18n.t(strings.atlas.plan.tools)} <ChevronDown size={14}/></button>
    </div>
    {!app && <Action label={i18n.t(strings.atlas.plan.findProviders)} icon={Search} onClick={()=>go({view:'connect',target:id,system:'',panel:'match'})}/>}
    {!app && id==='seat-handoff' && <Action label={i18n.t(strings.atlas.plan.simulation)} icon={FlaskConical} onClick={()=>open('simulate',id)}/>}
    {sample && <Action label={i18n.t(strings.atlas.plan.exploreSeatHandoff)} icon={Crosshair} onClick={()=>select('seat-handoff')}/>}
    {app && economic && <AppDetails tile={tile}/>}
    {!app && tile?.description && metric !== 'count' && <p>{tile.description}</p>}
    {tile && <Basis tile={tile}/>}
    {scale && <p>{i18n.t(strings.atlas.plan.generatedForNavigationAtScaleSwitchToAn)}</p>}
    {child && tree.children(id).length>0 && <PlanList palette={palette} select={select}/>}
  </div>
}
