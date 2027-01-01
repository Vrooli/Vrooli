import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { Map as MapIcon, Menu, Search } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useAtlas } from '../context'
import type { Tile } from '../model'
import { hierarchy } from '../plan/hierarchy'
import { proposeChanges } from '../review/client'
import { Modal, Travel } from '../shared'
import { decisions, outdated, relations, removal, reviewChanges, type Assignment, type Comparison } from './decisions'
import { AssignmentEditor, DecisionLog, MatchPicker, PlanPicker, RankingMethod } from './Dialogs'
import { Evidence, ResponsibilityTrace, ScopeComparison } from './Evidence'
import { Flow, PlanCard, type Branch } from './Flow'
import { defaultTarget, linkLabel, rank, systemTitle } from './matching'
import { Matrix } from './Matrix'
import { WorldComparison } from './Worlds'
import './connect.css'

export function ConnectView() {
  const atlas = useAtlas()
  const tree = hierarchy(atlas)
  const {assignments,comparisons} = useMemo(()=>decisions(atlas.docs,atlas.world),[atlas.docs,atlas.world])
  const across = atlas.focus === 'worlds' || atlas.focus.startsWith('worlds?')
  const matrix = atlas.focus === 'matrix'
  const [tools,showTools] = useState<'more'|'log'>()
  const history = across ? comparisons : assignments
  const target = atlas.target || defaultTarget(atlas.tiles,atlas.links,id=>tree.has(id),atlas.system)
  const tile = target && tree.has(target) ? tree.byId.get(target) : undefined
  function navigate(focus:string) {
    showTools(undefined)
    atlas.go({target:tile?.id ?? '',focus})
  }
  function compare(target:string,world:string,entry = '') {
    showTools(undefined)
    atlas.go({target,focus:'worlds?'+new URLSearchParams({world,entry}).toString()})
  }
  function selectRecord(record:Assignment|Comparison) {
    showTools(undefined)
    if (record.type === 'comparison') compare(record.target,record.to,record.peer)
    else atlas.go({target:record.target,system:record.providers[0] ?? ''})
  }
  const options = <>
    {!across && <button className="btn" onClick={()=>navigate(matrix ? '' : 'matrix')}>{matrix ? 'Flow view' : 'Matrix view'}</button>}
    <button className="btn" onClick={()=>showTools('log')}>{tools && across ? 'World decisions' : 'Decisions · '+String(history.length)}</button>
  </>
  return <section className="cx" aria-label={i18n.t(strings.atlas.connect.connect)}>
    <div className="toolbar cx-tools">
      <Travel/>
      <div className="cx-tabs">
        <button aria-pressed={!across} onClick={()=>navigate('')}>{i18n.t(strings.atlas.connect.planApps)}</button>
        <button aria-pressed={across} onClick={()=>navigate('worlds')}>{i18n.t(strings.atlas.connect.acrossWorlds)}</button>
      </div>
      <div className="cx-wide">{options}</div>
      <button className="icon-btn cx-more" aria-label={i18n.t(strings.atlas.connect.moreConnectionTools)} onClick={()=>showTools('more')}><Menu size={18}/></button>
    </div>
    <div className="cx-scroll">
      <div className="cx-wrap">
        {tile ? across ? <WorldComparison tile={tile} compare={compare} history={comparisons}/> :
          <PlanAndApps key={tile.id} tile={tile} assignments={assignments} matrix={matrix}/> :
          atlas.target ? <section className="cx-plot cx-single">
            <h2>{'Plan unavailable in '+atlas.world.name}</h2>
            <p>{atlas.target}</p>
            <button className="btn" onClick={()=>navigate('')}>{i18n.t(strings.atlas.connect.changePlan)}</button>
          </section> : <section className="cx-plot cx-single"><h2>{i18n.t(strings.atlas.connect.startWithAPlan)}</h2>
            <p>{i18n.t(strings.atlas.connect.addAResponsibilityToCompareItWithThe)}</p>
            <button className="btn" onClick={()=>atlas.go({view:'plan'})}>{i18n.t(strings.atlas.connect.openPlan)}</button>
          </section>}
      </div>
    </div>
    {tools==='more' && <Modal title={i18n.t(strings.atlas.connect.connectionTools)} onClose={()=>showTools(undefined)}><div className="stack">{options}</div></Modal>}
    {tools==='log' && <DecisionLog history={history} close={()=>showTools(undefined)} select={selectRecord}/>}
  </section>
}

function PlanAndApps({tile,assignments,matrix}:{tile:Tile;assignments:Assignment[];matrix:boolean}) {
  const atlas = useAtlas()
  const tree = hierarchy(atlas)
  const [query,setQuery] = useState('')
  const [reviewing,setReviewing] = useState(false)
  const available = useMemo(()=>atlas.systems.filter(s=>!s.planned && !s.missing),[atlas.systems])
  const byId = useMemo(()=>new Map(atlas.systems.map(item=>[item.id,item])),[atlas.systems])
  const links = useMemo(()=>atlas.links.filter(link=>link.target===tile.id &&
    ['proposed','accepted'].includes(link.status)).sort((a,b)=> Number(a.order ?? 0)-Number(b.order ?? 0)),
    [atlas.links,tile])
  const decision = assignments.find(x=>x.target===tile.id)
  const draft = decision?.status==='draft' ? decision : undefined
  const stale = draft && outdated(draft,byId)
  // Keep historical references inspectable, without including all unknown
  // analyzer nodes in the candidate pool or granting them provider status.
  const systems = useMemo(()=>{
    const ids = new Set([atlas.system,...links.map(l=>l.system),...(draft?.providers ?? [])])
    return [...available,...atlas.systems.filter(s=>s.missing && ids.has(s.id))]
  },[atlas.systems,atlas.system,draft,links,available])
  const ranked = useMemo(()=>rank(tile,systems,atlas.links,tree.byId,query),[atlas.links,tile,tree,systems,query])
  const comparison = new Map(ranked.map(lead=>[lead.item.id,lead]))
  const pinned = draft ? [...draft.providers,...draft.successors] : links.map(link=>link.system)
  const filtered = query || (!decision && !pinned.length)
  const group = filtered ? ranked.filter(lead=>lead.clear).slice(0,3).map(lead=>lead.item.id) : [...new Set(pinned)]
  const selected = comparison.get(atlas.system) ?? comparison.get(group[0] ?? '') ?? (query ? ranked[0] : undefined)
  const id = selected?.item.id ?? ''
  const start = Math.max(0,Math.floor(group.indexOf(id)/5)*5)
  const page = group.slice(start,start+5)
  if (id && !page.includes(id)) {
    if (page.length===5) page.pop()
    page.push(id)
  }
  const branches: Branch[] = page.flatMap(key=>{
    const lead = comparison.get(key)
    if (!lead) return []
    const removed = !query && draft && removal(draft.relation) && draft.providers.includes(key)
    return [{id:key,name:systemTitle(lead.item),label:removed ? 'Proposed removal' :
      draft?.successors.includes(key) ? 'Successor' : linkLabel(lead),
      style:!group.includes(key) || lead.item.missing ? 'weak' : removed ? 'remove' : undefined}]
  })
  const missing = group.filter(k=>!byId.has(k))
  function choose(target:string, system = '', grid = matrix) {
    atlas.go({target,system,focus:grid ? 'matrix' : ''})
  }
  function pick(system:string) {choose(tile.id,system)}
  function act(panel:string,focus='') {
    const preserveMatrix = matrix && ['choose-plan','match'].includes(panel)
    atlas.go({target:tile.id,system:id,panel,focus:preserveMatrix ? 'matrix' : focus})
  }
  function closePicker() {
    if (matrix) atlas.go({focus:'matrix'},true)
    else atlas.close()
  }
  async function review() {
    if (!draft || stale || reviewing) return
    setReviewing(true)
    try {
      const changes = reviewChanges(draft,atlas.links,byId)
      const focus = await proposeChanges(atlas.world,changes,relations[draft.relation][0]+' · '+tile.name)
      act('proposals',focus)
    } catch (err) {
      atlas.notify(err instanceof Error ? err.message : 'Unable to prepare the review.')
    } finally { setReviewing(false) }
  }
  const primary = selected ? 'Plan a change' : 'Plan a new build'
  const independent = decision?.relation==='build' && !query
  const showProvider = !matrix && !!selected
  if (!atlas.systems.length) return <section className="cx-plot cx-single">
    <h2>{tile.name}</h2><p role="status">{atlas.source}</p>
    <button className="btn" onClick={()=>void atlas.refreshSource()}>{i18n.t(strings.atlas.connect.refreshInventory)}</button>
  </section>
  return <>
    <div className="cx-left">
      <section className="cx-plot">
        <div className="cx-head">
          <button className="btn" onClick={()=>act('choose-plan')}><MapIcon size={16}/>{i18n.t(strings.atlas.connect.changePlan)}</button>
          <button className="btn" onClick={()=>act('match')}><Search size={16}/>{i18n.t(strings.atlas.connect.matchApps)} {available.filter(item=>item.kind==='scenario').length}</button>
        </div>
        {matrix ? <Matrix tile={tile} selected={selected?.item} systems={systems} decisions={assignments} choose={choose}/> :
          <Flow plan={<PlanCard tile={tile}/>} branches={branches} selected={id} choose={pick}
            empty={!showProvider && <>
              <span className="eyebrow">{available.length} {i18n.t(strings.atlas.connect.systemsCompared)}</span>
              <h2>{independent ? 'Build new' : missing.length ? 'Provider unavailable' : decision && !query ? 'Unassigned' : 'No clear match'}</h2>
              <p>{tile.description || 'Describe the behavior to narrow your search.'}</p>
              <button className="btn" onClick={()=>act('match')}>{i18n.t(strings.atlas.connect.refineSearch)}</button>
            </>}/>}
        <div className="cx-caption">
          {query ? <>{i18n.t(strings.atlas.connect.matching)}{query}”. <button className="btn" onClick={()=>{setQuery('');pick('')}}>{i18n.t(strings.atlas.connect.clearSearch)}</button></> :
            decision ? <><b>{relations[decision.relation][0]}</b> · {decision.rationale}</> :
            links.length > 1 ? `${links.length} providers share this responsibility. Select one to check its role.` :
            !selected ? 'A similar word or design reference alone is weak evidence. No link was proposed.' :
            selected.link ? (selected.link.status==='accepted' ? 'Accepted provider. Recheck the evidence when the source changes.' :
              'Proposed provider. Check the operation and its failure cases.') :
            selected.exact ? 'The plan and app share a name. Check that the behavior fits.' :
            selected.clear ? 'Suggested by text similarity. Select an app to check its fit.' :
            'No clear match. This provider is shown for comparison.'}
          {!!missing.length && <div>{i18n.t(strings.atlas.connect.missingFromInventory)} {missing.join(', ')}</div>}
          {stale && <div>{i18n.t(strings.atlas.connect.sourceChangedReviseThisProposalBeforeReview)}</div>}
          {!query && selected && !group.includes(id) && !!pinned.length && <div>{systemTitle(selected.item)} {i18n.t(strings.atlas.connect.isOutsideThisGroup)}</div>}
        </div>
        {group.length > 5 && !matrix && <div className="cx-actions">
          {group.filter((_,i)=>i%5===0).map((key,i)=><button key={key} className="btn" aria-pressed={start===i*5} onClick={()=>pick(key)}>{i+1}</button>)}
        </div>}
      </section>
      <div className="cx-actions">
        <button className="btn primary" onClick={()=>act('change',!selected && !draft ? 'build' : '')}>
          {draft ? 'Revise proposal' : primary}
        </button>
        {draft?.status==='draft' && <button className="btn" disabled={!!stale || reviewing}
          onClick={()=>void review()}>{reviewing ? 'Preparing review…' : 'Review providers ↗'}</button>}
        {decision?.status==='accepted' && <span className="cx-accepted">{i18n.t(strings.atlas.connect.accepted)}</span>}
        {atlas.world.id!=='scale' && (links.length>1 || ['app','capability'].includes(tile.kind)) &&
          <button className="btn" onClick={()=>act('assessment',tile.id)}>{tile.id==='seat-handoff' ? i18n.t(strings.atlas.connect.testAFieldChange2) : 'Assess a release ↗'}</button>}
        {links.length>1 && <button className="btn" onClick={()=>act('trace-owners')}>{i18n.t(strings.atlas.connect.traceHandoff)}</button>}
        <button className="btn" onClick={()=>act('compare-scopes')}>{i18n.t(strings.atlas.connect.compareScopes)}</button>
        {['app','capability'].includes(tile.kind) &&
          <button className="btn" onClick={()=>act('simulate',tile.id)}>{i18n.t(strings.atlas.connect.designProposedApp)}</button>}
      </div>
    </div>
    <Evidence tile={tile} matches={ranked} lead={selected} query={query} explore={pick}
      choose={target=>choose(target,id)} method={()=>act('ranking')} retire={()=>act('change','archive')}/>
    {atlas.panel==='choose-plan' && <PlanPicker close={closePicker}
      choose={target=>choose(target,atlas.focus==='keep-system' ? id : '')}/>}
    {atlas.panel==='match' && <MatchPicker tile={tile} systems={available} query={query} close={closePicker}
      select={(system,value)=>{setQuery(value);pick(system)}}/>}
    {atlas.panel==='ranking' && <RankingMethod close={atlas.close}/>}
    {atlas.panel==='change' && (atlas.world.id==='scale' ?
      <Modal title={i18n.t(strings.atlas.plan.scaleStudy)} onClose={atlas.close}>{i18n.t(strings.atlas.plan.switchToAnEditableWorldToSaveChanges)}</Modal> :
      <AssignmentEditor systems={available} tile={tile} selected={id} current={draft}
      mode={atlas.focus} initial={[...new Set([...(draft?.providers ?? group),id])].filter(key=>available.some(item=>item.id===key))}
      close={atlas.close} saved={data=>{setQuery('');pick(data.providers[0] ?? '')}}/>)}
    {atlas.panel==='trace-owners' && <ResponsibilityTrace tile={tile} links={links} choose={pick}/>}
    {atlas.panel==='compare-scopes' && <ScopeComparison tile={tile} choose={choose}/>}
  </>
}
