import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { ArrowDown, ArrowUp, ChevronsDown, ChevronsUp, GripVertical, RotateCcw } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { useAtlas } from '../context'
import { Modal } from '../shared'
import { uid, type Change, type NodeKind, type Tile } from '../model'
import {
  changeTile, childKind, fmt, hierarchy, kinds, labels, normalize, placementChanges, sectors,
  validateTile, type Hierarchy,
} from './hierarchy'
import type { Placement } from './hierarchy'
import './edit.css'

function readDrop(input: string): Placement | undefined {
  try {
    const data: unknown = JSON.parse(input)
    if (data && typeof data === 'object' && 'parent' in data && typeof data.parent === 'string') {
      return {parent:data.parent, before:'before' in data && typeof data.before === 'string' ? data.before : undefined}
    }
  } catch { /* A malformed shared URL should still leave the original placement intact. */ }
}

function positionOf(tree: Hierarchy, parent: string, tile?: Tile, drop?: Placement) {
  const children = tree.children(parent)
  if (drop?.before) {
    const index = children.filter(t=>t.id !== tile?.id).findIndex(t=>t.id === drop.before)
    if (index >= 0) return index
  }
  const original = children.findIndex(t=>t.id === tile?.id)
  if (original < 0) return children.length
  return drop ? children.length-1 : original
}

function Destination({kind,tree,current,onChoose}: {
  kind: NodeKind; tree: Hierarchy; current: string; onChoose: (id:string)=>void
}) {
  const [query,setQuery] = useState('')
  const [page,setPage] = useState(0)
  const {world} = useAtlas()
  const parentKind = kinds[kinds.indexOf(kind)-1]
  const matches = useMemo(()=>{
    const q = normalize(query)
    return Array.from(tree.byId.values()).filter(t=>t.kind===parentKind && tree.has(t.id)
      && (!q || normalize(tree.path(t.id).map(p=>p.name).join(' ')).includes(q)))
  },[tree,query,parentKind])
  const size = 60
  return <>
    <div className="row"><strong>{i18n.t(strings.atlas.plan.chooseAParent)}</strong>
      <button type="button" className="push" onClick={()=>onChoose(current)}>{i18n.t(strings.atlas.plan.cancel)}</button>
    </div>
    <input type="search" aria-label={i18n.t(strings.atlas.plan.findAParent)} placeholder={i18n.t(strings.atlas.plan.searchByNameOrPath)} value={query}
      onChange={e=>{setQuery(e.target.value);setPage(0)}}/>
    <div className="plan-places" key={page}>
      {matches.slice(page*size,(page+1)*size).map(item=><button type="button" key={item.id} onClick={()=>onChoose(item.id)}>
        <i style={{background:tree.color(item)}}/>
        <span><small>{tree.path(item.parent).map(t=>t.name).join(' / ') || world.name}</small>{item.name}</span>
        {item.id===current && <b>{i18n.t(strings.atlas.plan.current)}</b>}
      </button>)}
      {!matches.length && <p>{i18n.t(strings.atlas.plan.noMatchingParents)}</p>}
    </div>
    {matches.length>size && <div className="row">
      <button type="button" className="btn" disabled={!page} onClick={()=>setPage(page-1)}>{i18n.t(strings.atlas.plan.previous)}</button>
      <button type="button" className="btn push" disabled={matches.length <= (page+1)*size} onClick={()=>setPage(page+1)}>{i18n.t(strings.atlas.plan.next)}</button>
    </div>}
  </>
}

function PlacementOrder({tree,tile,at,move}: {tree:Hierarchy;tile:Tile;at:number;move: (position:number)=>void}) {
  const current = useRef<HTMLButtonElement>(null)
  const [dragging,setDragging] = useState(false)
  const [over,setOver] = useState<number>()
  const rows = useMemo(()=>{
    const result = tree.children(tile.parent).filter(t=>t.id!==tile.id)
    result.splice(at,0,tile)
    return result
  },[tree,tile,at])
  useEffect(()=>{current.current?.scrollIntoView({block:'nearest'})},[at])
  const n = rows.length
  const start = Math.min(Math.max(0,at-50),Math.max(0,n-101))
  const parent = tree.byId.get(tile.parent)
  const color = parent ? tree.color(parent) : tile.color
  return <>
    <div className="row plan-order">
      <strong>{i18n.t(strings.atlas.plan.order)} {fmt(at+1)} {i18n.t(strings.atlas.plan.of)} {fmt(n)}</strong>
      <button type="button" className="btn push" aria-label={i18n.t(strings.atlas.plan.first)} disabled={at===0} onClick={()=>move(0)}><ChevronsUp size={16}/></button>
      <button type="button" className="btn" aria-label={i18n.t(strings.atlas.plan.moveUp)} disabled={at===0} onClick={()=>move(at-1)}><ArrowUp size={16}/></button>
      <button type="button" className="btn" aria-label={i18n.t(strings.atlas.plan.moveDown)} disabled={at>=n-1} onClick={()=>move(at+1)}><ArrowDown size={16}/></button>
      <button type="button" className="btn" aria-label={i18n.t(strings.atlas.plan.last)} disabled={at>=n-1} onClick={()=>move(n-1)}><ChevronsDown size={16}/></button>
    </div>
    <div className="plan-places">
      {rows.slice(start,start+101).map((t,index)=>{
        const i = start + index, active = i===at
        return <button key={t.id} type="button" aria-current={active?'location':undefined} ref={active?current:undefined}
          draggable={active} data-over={dragging && over===i} onDragStart={()=>setDragging(true)}
          onDragOver={e=>{if (dragging) {e.preventDefault();setOver(i)}}}
          onDrop={e=>{if (dragging) {e.preventDefault();move(i);setDragging(false)}}}
          onDragEnd={()=>{setDragging(false);setOver(undefined)}} onClick={()=>move(i)}>
          <small>{i+1}</small><i style={{background:active?color:tree.color(t)}}/>
          {t.name.trim() || 'New '+labels[t.kind].toLowerCase()}
          {active && <GripVertical size={16} className="push"/>}
        </button>
      })}
    </div>
    <small>{i18n.t(strings.atlas.plan.tapARowToTakeItsPosition)}</small>
    {n > 101 && <label className="field">{i18n.t(strings.atlas.plan.goToPosition)}<input type="number" min="1" max={n} value={at+1} onChange={e=>move(Math.min(n,Math.max(1,Number(e.target.value)))-1)}/>
    </label>}
  </>
}

function EditForm({original,initial}: {original?: Tile; initial:Tile}) {
  const a = useAtlas()
  const tree = hierarchy(a)
  const {panel,focus,busy,world,commit,go,close} = a
  const [revision] = useState(world.revision)
  const [tile,setTile] = useState(initial)
  const [position,move] = useState(()=>positionOf(tree,initial.parent,original,panel==='arrange'?readDrop(focus):undefined))
  const [choosing,choose] = useState(false)
  const [placement,showPlacement] = useState(panel==='arrange')
  const [archiving,setArchive] = useState(false)
  const [error,setError] = useState('')
  const input = useRef<HTMLInputElement>(null)
  const kind = tile.kind
  const parent = tree.byId.get(tile.parent)
  const title = (original ? 'Edit ' : 'Add ') + labels[kind].toLowerCase()
  useEffect(()=>{if (panel!=='arrange') input.current?.select()},[panel])
  const patch = (values:Partial<Tile>) => {
    setTile({...tile,...values})
    setError('')
  }
  const destination = (id:string) => {
    choose(false)
    if (id===tile.parent) return
    patch({parent:id})
    move(positionOf(tree,id,original))
  }
  async function save(message:string,changes:Change[],target:string) {
    if (world.revision !== revision) {
      setError('The world changed while you were editing. Reopen this item before saving.')
      return
    }
    try {
      await commit(message,changes)
      go({view:'plan',target,system:''},true)
    } catch (e) { setError(e instanceof Error ? e.message : 'The workspace could not save these changes.') }
  }
  const submit = (event:FormEvent) => {
    event.preventDefault()
    const problem = validateTile(tree,tile)
    if (problem) {setError(problem); showPlacement(false);return}
    const item: Tile = {...tile,name:tile.name.trim(),description:tile.description?.trim()}
    const moved = original && (original.parent!==item.parent || positionOf(tree,item.parent,original)!==position)
    const message = !original ? 'Added ' : moved ? 'Moved ' : 'Updated '
    void save(message + item.name,placementChanges(tree,item,position),item.id)
  }
  const text = (name:'description'|'notes'|'outcome'|'excludes',title:string,hint:string) =>
    <label className="field">{title}
      <textarea value={tile[name] ?? ''} rows={3} maxLength={5000} placeholder={hint} onChange={e=>patch({[name]:e.target.value})}/>
    </label>
  if (original && archiving) {
    const total = tree.summary(original.id)
    return <Modal title={'Archive '+original.name+'?'} onClose={()=>setArchive(false)}>
      <p>{i18n.t(strings.atlas.plan.thisHides)} {original.kind==='app'?'this application':fmt(total.apps)+' applications in this branch'} {i18n.t(strings.atlas.plan.fromPlanExistingRecordsAndLinksAreRetained)}</p>
      {error && <p role="alert">{error}</p>}
      <div className="row"><button className="btn" onClick={()=>setArchive(false)}>{i18n.t(strings.atlas.plan.cancel)}</button>
        <button className="btn primary push" disabled={busy}
          onClick={()=>void save('Archived '+original.name,[changeTile({...original,archived:true})],original.parent)}>{i18n.t(strings.atlas.plan.archiveBranch)}</button>
      </div>
    </Modal>
  }
  return <Modal title={title} onClose={close} wide className="plan-editor">
    <form onSubmit={submit} noValidate>
      <div className="plan-edit-tabs">
        <button type="button" aria-pressed={!placement} onClick={()=>showPlacement(false)}>{i18n.t(strings.atlas.plan.details)}</button>
        <button type="button" aria-pressed={placement} onClick={()=>showPlacement(true)}>{i18n.t(strings.atlas.plan.placement)}</button>
      </div>
      <div className="plan-edit-columns" data-placement={placement}>
        <section className="plan-edit-details">
          <label className="field">{i18n.t(strings.atlas.plan.name)}<input ref={input} required maxLength={160} autoComplete="off" value={tile.name}
            onChange={e=>patch({name:e.target.value})} placeholder={'New '+labels[kind].toLowerCase()}/></label>
          {text('description','Scope','What belongs here? What falls outside it?')}
          {text('notes','Rationale','Why does this belong in this branch?')}
          <label className="field">{i18n.t(strings.atlas.plan.source)}<input value={tile.source ?? tile.ref ?? ''} maxLength={2000} placeholder={i18n.t(strings.atlas.plan.referencePathOrURL)}
            onChange={e=>patch({source:e.target.value})}/></label>
          <label className="plan-check"><input type="checkbox" checked={tile.locked ?? false}
            onChange={e=>patch({locked:e.target.checked})}/>{i18n.t(strings.atlas.plan.protectThisBranchFromGeneration)}</label>
          <details>
            <summary>{labels[kind]} {i18n.t(strings.atlas.plan.details2)}</summary>
            {text('outcome','Successful outcome','What would show that it works?')}
            {text('excludes','Exclusions','Where does responsibility pass to someone else?')}
            <label className="field">{i18n.t(strings.atlas.plan.aliases)}<input value={tile.aliases?.join(',') ?? ''} placeholder={i18n.t(strings.atlas.plan.commaSeparatedNames)}
              onChange={e=>patch({aliases:e.target.value.split(',')})}
              onBlur={()=>patch({aliases:tile.aliases?.map(alias=>alias.trim()).filter(Boolean)})}/></label>
          </details>
        </section>
        <section className="plan-edit-placement">
          {choosing ? <Destination tree={tree} kind={kind} current={tile.parent} onChoose={destination}/> : <>
            {tile.kind==='sector' ? <>
              <strong>{i18n.t(strings.atlas.plan.sectorColor)}</strong>
              <div className="plan-colors">
                {sectors.slice(0,6).map(color=><button type="button" aria-pressed={tile.color===color} aria-label={'Use '+color} key={color}
                  style={{backgroundColor:color}} onClick={()=>patch({color})}/>)}
                <input type="color" aria-label={i18n.t(strings.atlas.plan.customSectorColor)} value={tile.color ?? tree.color(tile)}
                  onChange={e=>patch({color:e.target.value})}/>
              </div>
            </> : <>
              <strong>{i18n.t(strings.atlas.plan.parent)} {parent ? labels[parent.kind].toLowerCase() : ''}</strong>
              <button className="btn plan-destination" type="button" onClick={()=>choose(true)}>
                <span><small>{tree.path(parent?.parent ?? '').map(t=>t.name).join(' / ') || world.name}</small>
                  {parent?.name ?? 'Choose a parent'}</span>
                <b>{i18n.t(strings.atlas.plan.change)}</b>
              </button>
              {original && original.parent!==tile.parent && <button className="plan-revert" type="button" onClick={()=>destination(original.parent)}>
                <RotateCcw size={14}/>{i18n.t(strings.atlas.plan.returnTo)} {tree.byId.get(original.parent)?.name}
              </button>}
            </>}
            <PlacementOrder tree={tree} tile={tile} at={position} move={move}/>
          </>}
        </section>
      </div>
      {error && <div role="alert" className="plan-error">{error}</div>}
      <footer className="plan-edit-footer">
        {original && <button type="button" className="plan-archive-btn" onClick={()=>setArchive(true)}>{i18n.t(strings.atlas.plan.archive)}</button>}
        <button type="button" className="btn push" onClick={close}>{i18n.t(strings.atlas.plan.cancel)}</button>
        <button type="submit" className="btn primary" disabled={busy || choosing}>{original?'Save changes':title}</button>
      </footer>
    </form>
  </Modal>
}

export function Editor() {
  const a = useAtlas()
  const tree = hierarchy(a)
  const id = a.panel==='arrange' ? a.target : a.focus || a.target
  const adding = a.panel==='add'
  const item = tree.byId.get(id)
  const kind = adding ? childKind(item) : item?.kind
  const [newId] = useState(uid)
  if (!kind || !tree.has(id)) return <Modal title={i18n.t(strings.atlas.plan.unavailablePlacement)} onClose={a.close}>
    <p>{i18n.t(strings.atlas.plan.chooseAnActiveBranchInPlanToContinue)}</p>
    <button className="btn" onClick={()=>a.go({view:'plan',target:''},true)}>{i18n.t(strings.atlas.plan.returnToPlan)}</button>
  </Modal>
  const placement = a.panel==='arrange' ? readDrop(a.focus) : undefined
  const initial:Tile = !adding && item ? {...item,parent:placement?.parent ?? item.parent}
    : {id:newId,parent:id,name:'',kind,color:kind==='sector' ? sectors[tree.children().length%sectors.length] : undefined}
  return <EditForm original={adding ? undefined : item} initial={initial}/>
}

export function ArchivePanel() {
  const a = useAtlas()
  const tree = hierarchy(a)
  const [error,setError] = useState('')
  const [rename,setRename] = useState<Tile>()
  const restore = async (t:Tile) => {
    const tile = {...t,name:t.name.trim(),archived:false}
    const issue = validateTile(tree,tile)
    if (issue) {setRename(tile);setError(issue);return}
    try {
      await a.commit('Restored '+tile.name,[changeTile(tile)])
      a.go({view:'plan',target:tile.id},true)
    } catch (e) { setError(e instanceof Error ? e.message : 'Could not restore this branch.') }
  }
  return <Modal title={i18n.t(strings.atlas.plan.archivedItems)} onClose={a.close}>
    {!tree.archived.length && <p>{i18n.t(strings.atlas.plan.noArchivedItemsIn)} {a.world.name}.</p>}
    {error && <div className="plan-error" role="alert">{error}</div>}
    {rename && <form className="stack" onSubmit={e=>{e.preventDefault();void restore(rename)}}>
      <label className="field">{i18n.t(strings.atlas.plan.name)}
        <input value={rename.name} maxLength={160} required onChange={e=>setRename({...rename,name:e.target.value})}/>
      </label>
      <div className="row">
        <button className="btn" type="button" onClick={()=>{setRename(undefined);setError('')}}>{i18n.t(strings.atlas.plan.cancel)}</button>
        <button className="btn primary push" disabled={a.busy}>{a.busy?'Restoring…':'Restore'}</button>
      </div>
    </form>}
    {!rename && <div className="plan-actions">{tree.archived.map(item=><button key={item.id} disabled={a.busy || !tree.has(item.parent)}
      onClick={()=>void restore(item)}>
      <span>{tree.path(item.id).map(t=>t.name).join(' / ')}</span>
      <span className="push muted">{tree.has(item.parent)?'Restore':'Restore parent first'}</span>
    </button>)}</div>}
  </Modal>
}
