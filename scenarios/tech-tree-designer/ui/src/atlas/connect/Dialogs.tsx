import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { Box, Check, ChevronRight, Map as MapIcon } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useAtlas } from '../context'
import { uid, type SystemItem, type Tile } from '../model'
import { hierarchy, labels } from '../plan/hierarchy'
import { Modal } from '../shared'
import { exportPacket } from '../systems/evidence'
import { assignmentError, isRelation, relations, removal, type Assignment, type Comparison, type Relation } from './decisions'
import { linkLabel, rank, systemTitle } from './matching'

interface CloseProps { close:()=>void }
export function PlanPicker({choose,close}:CloseProps & {choose:(id:string)=>void}) {
  const atlas = useAtlas()
  const tree = hierarchy(atlas)
  const [query,setQuery] = useState('')
  const [count,setCount] = useState(50)
  const input = useRef<HTMLInputElement>(null)
  useEffect(()=>input.current?.focus(),[])
  const results = useMemo(()=>{
    const term = query.toLowerCase().trim()
    const match = new Set<string>()
    for (const tile of atlas.tiles) {
      if (tree.has(tile.id) && (!term || [tile.name,tile.id].some(name=>name.toLowerCase().includes(term)))) match.add(tile.id)
    }
    return [...match]
  },[atlas.tiles,tree,query])
  return <Modal title={i18n.t(strings.atlas.connect.changePlan)} subtitle={atlas.world.name} onClose={close}>
    <div className="stack">
      <input type="search" ref={input} value={query} aria-label={i18n.t(strings.atlas.connect.findAPlan)} placeholder={i18n.t(strings.atlas.connect.searchByNameOrID)}
        onChange={e=>{setQuery(e.currentTarget.value); setCount(50)}}/>
      <div className="muted">{results.length.toLocaleString()} {i18n.t(strings.atlas.connect.results)}</div>
      <div className="cx-results">
        {results.slice(0,count).map(id=>{
          const tile = tree.byId.get(id)
          if (!tile) return null
          return <button key={id} onClick={()=>choose(id)}>
            <MapIcon size={17}/><span>{tile.name}<small>{labels[tile.kind]} · {tree.path(tile.parent).map(t=>t.name).join(' / ') || atlas.world.name}</small></span>
            <ChevronRight size={16}/>
          </button>
        })}
        {results.length > count && <button onClick={()=>setCount(count+50)}>{i18n.t(strings.atlas.connect.showMore)}</button>}
      </div>
    </div>
  </Modal>
}

interface MatchProps extends CloseProps {
  tile:Tile
  systems:SystemItem[]
  query:string
  select:(id:string,query:string)=>void
}
export function MatchPicker({tile,systems,query,select,close}: MatchProps) {
  const atlas = useAtlas()
  const tree = hierarchy(atlas)
  const [value,setValue] = useState(query)
  const [kind,setKind] = useState('')
  const input = useRef<HTMLInputElement>(null)
  useEffect(()=>input.current?.focus(),[])
  const ranked = useMemo(()=>rank(tile,systems,atlas.links,tree.byId,value)
    .filter(lead=>!kind || lead.item.kind===kind),[atlas.links,systems,tile,tree,value,kind])
  const apps = systems.filter(item=>item.kind==='scenario').length
  return <Modal title={`Match apps to ${tile.name}`} subtitle="Search by behavior or name. ≈ marks a related concept." onClose={close}>
    <div className="stack">
      <input type="search" ref={input} aria-label={i18n.t(strings.atlas.connect.matchBehavior)} placeholder={i18n.t(strings.atlas.connect.eGGrantAccessToADevice)}
        value={value} onChange={e=>setValue(e.currentTarget.value)}
        onKeyDown={e=>{const best=ranked[0]; if (e.key==='Enter' && best) select(best.item.id,value.trim())}}/>
      <select aria-label={i18n.t(strings.atlas.connect.findAnAppOrResource)} value={kind} onChange={e=>setKind(e.currentTarget.value)}>
        <option value="">{'All systems · '+String(systems.length)}</option>
        <option value="scenario">{i18n.t(strings.atlas.connect.apps)+' · '+String(apps)}</option>
        <option value="resource">{'Resources · '+String(systems.length-apps)}</option>
      </select>
      <div className="muted">{ranked.filter(item=>item.clear).length} {i18n.t(strings.atlas.connect.suggestions)} {ranked.length} {i18n.t(strings.atlas.connect.compared)}</div>
      <div className="cx-results">
        {ranked.map(lead=><button key={lead.item.id} onClick={()=>select(lead.item.id,value.trim())}>
          <Box size={17}/><span>{systemTitle(lead.item)}
            <small>{lead.item.name !== systemTitle(lead.item) && lead.item.name+' · '}{linkLabel(lead)}</small>
          </span>
          <ChevronRight size={16}/>
        </button>)}
      </div>
    </div>
  </Modal>
}

interface EditorProps extends CloseProps {
  tile: Tile
  systems: SystemItem[]
  initial: string[]
  selected?: string
  current?: Assignment
  mode: string
  saved:(draft: Assignment)=>void
}

export function AssignmentEditor({tile,systems,initial,selected,current,mode,saved,close}:EditorProps) {
  const atlas = useAtlas()
  const start = isRelation(mode) ? mode : current?.relation ?? (initial.length > 1 ? 'compose' : 'reuse')
  const [relation,setRelation] = useState<Relation>(start)
  const [filter,setFilter] = useState('')
  const [chosen,setChosen] = useState<string[]>(()=>removal(start) && selected && mode ? [selected] : initial)
  const [next,setNext] = useState(current?.successors ?? [])
  const [reason,setReason] = useState(current?.rationale ?? '')
  const [gap,setGap] = useState(current?.unresolved ?? false)
  const providers = relation === 'build' ? [] : chosen
  const successors = relation === 'replace' && !gap ? next : []
  const options = useMemo(()=>[...systems].sort((a,b)=>Number(initial.includes(b.id))-Number(initial.includes(a.id)) ||
    systemTitle(a).localeCompare(systemTitle(b))),[initial,systems])
  const byId = new Map(options.map(item=>[item.id,item]))
  const term = filter.trim().toLowerCase()
  const filtered = options.filter(item=>[item.name,item.id,systemTitle(item)].join(' ').toLowerCase().includes(term))
  const affected = atlas.links.filter(link=>link.target === tile.id && link.status === 'accepted' &&
    (removal(relation) ? providers.includes(link.system) : !providers.includes(link.system)))
  const importers = systems.filter(item=>item.imports?.some(id=>providers.includes(id)))
  const error = assignmentError(relation,providers,successors,relation==='replace' && gap)
  function toggle(ids:string[], id:string) {
    return ids.includes(id) ? ids.filter(s=>s!==id) : [...ids,id]
  }
  function change(value:string) {
    if (!isRelation(value)) return
    setRelation(value)
    if (value === 'reuse' || removal(value)) setChosen(selected ? [selected] : chosen.slice(0,1))
  }
  async function save() {
    if (error || !reason.trim()) return
    const draft:Assignment = {
      type:'assignment', id:uid(), status:'draft', target:tile.id, targetName:tile.name, worldRevision:atlas.world.revision,
      createdAt:new Date().toISOString(), author:atlas.prefs.reviewer, relation, providers, successors,
      versions:Object.fromEntries([...providers,...successors].map(id=>[id,byId.get(id)?.revision ?? ''])),
      unresolved:relation==='replace' && gap, rationale:reason.trim(),
    }
    try {
      await atlas.commit(`${relations[relation][0]} · ${tile.name}`,[{kind:'decision',id:draft.id,data:draft}])
      saved(draft)
    } catch { /* The workspace owns the error and retry notice. Preserve this form. */ }
  }
  return <Modal title={i18n.t(strings.atlas.connect.planAChange)} subtitle={atlas.world.name+' / '+tile.name} onClose={close}>
    <form className="stack cx-editor" onSubmit={e=>{e.preventDefault();void save()}}>
      <select aria-label={i18n.t(strings.atlas.connect.changeType)} value={relation} onChange={e=>change(e.currentTarget.value)}>
        {Object.entries(relations).map(([key,values])=><option key={key} value={key}>{values[0]}</option>)}
      </select>
      <p>{relations[relation][1]}</p>
      {relation !== 'build' && <>
        <input type="search" placeholder={i18n.t(strings.atlas.connect.filterProviders)} aria-label={i18n.t(strings.atlas.connect.filterProviders)}
          value={filter} onChange={e=>setFilter(e.currentTarget.value)}/>
        {relation==='replace' && <label className="row">
          <input type="checkbox" checked={gap} onChange={e=>setGap(e.currentTarget.checked)}/>{i18n.t(strings.atlas.connect.recordAnUnresolvedGap)}</label>}
        <div className="cx-providers">
          {filtered.map(item=><div className="row" key={item.id}>
            <label><input type="checkbox" checked={providers.includes(item.id)}
              onChange={()=>setChosen(toggle(providers,item.id))}/>{systemTitle(item)}</label>
            {relation==='replace' && !gap && <label className="push"><input type="checkbox"
              aria-label={`Successor · ${systemTitle(item)}`} checked={next.includes(item.id)}
              onChange={()=>setNext(toggle(next,item.id))}/>{i18n.t(strings.atlas.connect.successor)}</label>}
          </div>)}
          {!filtered.length && <p>{i18n.t(strings.atlas.connect.noProvidersMatch)}</p>}
        </div>
        <p>{providers.length} {i18n.t(strings.atlas.connect.selected)} {importers.length} {i18n.t(strings.atlas.connect.knownImporters)}</p>
      </>}
      {affected.length > 0 && <p className="cx-warning">{i18n.t(strings.atlas.connect.reviewWouldRemove)} {affected.map(link=>byId.get(link.system)?.name ?? link.system).join(', ')} {i18n.t(strings.atlas.connect.fromThisTarget)}</p>}
      <label className="field">{i18n.t(strings.atlas.connect.reason)}<textarea rows={3} required maxLength={800} value={reason} onChange={e=>setReason(e.currentTarget.value)}
          placeholder={i18n.t(strings.atlas.connect.whyThisScopeWhatWouldChangeYourMind)}/>
      </label>
      <p>{error || 'Draft only. Review the provider changes separately. Software stays in place.'}</p>
      <button type="submit" className="btn primary" disabled={atlas.busy || !!error || !reason.trim()}>
        <Check size={16}/>{i18n.t(strings.atlas.connect.saveProposal)}</button>
    </form>
  </Modal>
}

export function RankingMethod({close}:CloseProps) {
  return <Modal title={i18n.t(strings.atlas.connect.howMatchingWorks)} onClose={close}>
    <p>{i18n.t(strings.atlas.connect.atlasComparesThePlanNameAliasesOutcomeAnd)}</p>
    <p>{i18n.t(strings.atlas.connect.rareTermsWeighMoreRelatedConceptsCountAt)}</p>
    <p>{i18n.t(strings.atlas.connect.exactNamesAndAuthoredLinksAddOnePoint)}</p>
    <p>{i18n.t(strings.atlas.connect.aSuggestionNeedsAnExactNameAnAuthored)}</p>
  </Modal>
}

export function DecisionLog({history,close,select}:CloseProps & {
  history:(Assignment|Comparison)[]
  select:(record:Assignment|Comparison)=>void
}) {
  const atlas = useAtlas()
  const latest = history[0]
  async function undo() {
    if (!latest || (latest.type === 'assignment' && latest.status !== 'draft')) return
    try {
      await atlas.commit('Undid '+latest.targetName+' decision',[{kind:'decision',id:latest.id,data:{},remove:true}])
      close()
    } catch { /* Preserve the ledger on conflicts. */ }
  }
  return <Modal title={latest?.type === 'comparison' ? 'World decisions' : 'Decisions'} subtitle={atlas.world.name} onClose={close}>
    {latest ? <div className="stack">
      <div className="cx-actions">
        {(latest.type === 'comparison' || latest.status==='draft') && <button className="btn" disabled={atlas.busy} onClick={()=>void undo()}>{i18n.t(strings.atlas.connect.undoLatest)}</button>}
        <button className="btn" onClick={()=>exportPacket('atlas-decisions',{world:atlas.world,history})}>{i18n.t(strings.atlas.connect.exportJSON)}</button>
      </div>
      <div className="cx-results">
        {history.map(item=><button key={item.id} onClick={()=>select(item)}>
          <span>{item.targetName}{item.type === 'comparison' && ' ↔ '+item.peerName}
            <small>{item.type==='assignment' ? `${relations[item.relation][0]} · ${item.status}` :
              `${item.fromWorld} r${item.fromRevision} → ${item.toWorld} r${item.toRevision} · ${item.relation}`}</small>
            <small>{item.rationale}</small>
            <small>{item.author && item.author+' · '}{new Date(item.createdAt).toLocaleString()}</small>
          </span>
          <ChevronRight size={16}/>
        </button>)}
      </div>
    </div> : <p>{i18n.t(strings.atlas.connect.noDecisionsRecordedYet)}</p>}
  </Modal>
}
