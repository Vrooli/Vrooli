import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import {
  ArrowUpRight, ChartNoAxesCombined, ChevronDown, FileCheck2, FlaskConical, GitCompare,
  List, ListChecks, Map as MapIcon, Network, Plus, Search, SlidersHorizontal,
} from 'lucide-react'
import {useEffect, useState, type ReactNode} from 'react'
import {useAtlas} from '../context'
import {Travel} from '../shared'
import {Diagram, Register, type BoardProps} from './Diagram'
import {available, estimate, initialRelease, limit, money, price, trail} from './graph'
import {contractFor, receiptFor, subject} from './evidence'
import {usePlan} from './usePlan'

export function SystemTabs() {
  const {system, systems, go, target} = useAtlas()
  const inventory = !!system
  const fallback = systems.find(s => s.id === 'agent-manager' && !s.missing) ?? systems.find(s => !s.missing) ?? systems[0]
  const {active} = usePlan()
  const match = active.find(a => a.id === target && a.providers.includes(system)) ??
    active.find(a => a.providers.includes(system))
  const candidate = active.find(a => a.id === target)?.providers[0]
  return <div className="sys-segment" role="group" aria-label={i18n.t(strings.atlas.systems.systemView)}>
    <button aria-pressed={!inventory} onClick={() => go({system:'', target:match?.id ?? target})}>{i18n.t(strings.atlas.systems.planned)}</button>
    <button aria-pressed={inventory} onClick={() => {
      if (!inventory) go({system:candidate ?? fallback?.id ?? 'inventory'})
    }}>{i18n.t(strings.atlas.systems.inventory)}</button>
  </div>
}

interface ActionProps {children: ReactNode; after?: ReactNode; onClick: () => void}
function Action({children, after, onClick}: ActionProps) {
  return <button className="sys-action" onClick={onClick}>
    {children}{after !== undefined && <span className="push muted">{after}</span>}
  </button>
}

function Details({selected, summary, name, select, edit, draft}: BoardProps) {
  const atlas = useAtlas()
  const {docs, open, go} = atlas
  const preview = atlas.world.id === 'scale'
  const {index, settings} = usePlan()
  const id = selected.id
  const tile = index.get(id)
  const path = trail(index, id).slice(0, -1).map(t => t.name).join(' / ')
  const count = summary.items.length - 1
  const unknown = summary.items.find(a => a.costUnknown)
  const delta = summary.cost - settings.budget
  const longer = settings.delay + summary.weeks - settings.horizon
  const prior = receiptFor(id, docs)
  const check = prior && subject(atlas, index, contractFor(id, docs, index)) !== prior.subject ? 'Retest' : prior?.result
  return <section className="sys-side" aria-label={i18n.t(strings.atlas.systems.proposalDetails)}>
    <button className="sys-location" onClick={() => go({view:'plan', target:id})}><MapIcon size={16}/>{path || 'Locate in Plan'} ↗</button>
    <h2>{name(id)}</h2>
    <p>{tile?.description || (preview ? atlas.world.description : 'Define the outcome and responsibilities of this app in Plan.')}</p>
    <button className="btn sys-change" onClick={() => edit(id)}>
      {preview ? i18n.t(strings.atlas.systems.searchPlannedApps) : draft ? <><Plus size={16}/>{i18n.t(strings.atlas.systems.addToShortlist)}</> : <><SlidersHorizontal size={16}/>{i18n.t(strings.atlas.systems.editDependencies)}</>}
    </button>
    {preview ? null : draft ? <p>{i18n.t(strings.atlas.systems.addThisProposalToEstimateItsCostAnd)}</p> : summary.error ?
      <div className="sys-warning">
        <p>{summary.error}</p>
        <button className="btn" onClick={() => edit(summary.consumer ?? id)}>{i18n.t(strings.atlas.systems.reviewDependency)}</button>
        <button className="btn" onClick={() => open('plan-archive')}>{i18n.t(strings.atlas.systems.restoreArchivedApp)}</button>
      </div> : <>
      <div className="sys-price">
        <small className="eyebrow">{count ? `With ${count} ${count === 1 ? 'prerequisite' : 'prerequisites'}` : 'No prerequisites'}</small>
        <div>{price(summary)} <span>· {summary.weeks} {i18n.t(strings.atlas.systems.wk)}</span></div>
        {delta > 0 && <p className="sys-warning">{money(delta)} {i18n.t(strings.atlas.systems.overBudgetBeforeOtherLaunches)}</p>}
        {longer > 0 && <p className="sys-warning">{longer} {i18n.t(strings.atlas.systems.wkBeyondTheComparisonHorizon)}</p>}
        {unknown && <p className="sys-warning">{name(unknown.id) + ' needs a cost estimate. Review the default effort before comparing paths.'}</p>}
        <details><summary>{i18n.t(strings.atlas.systems.estimatedEffortOneTeam)}</summary>
          {summary.items.map(a => <button key={a.id} onClick={() => select(a.id)}>
            {name(a.id)} <span>{price(a)} · {a.weeks} {i18n.t(strings.atlas.systems.wk)}</span>
          </button>)}
        </details>
      </div>
      <button className="btn primary sys-compare" onClick={() => unknown ? open('value',unknown.id) : open('routes',id)}>
        {unknown ? 'Set cost · ' + name(unknown.id) : i18n.t(strings.atlas.systems.comparePaths)} <ArrowUpRight size={17}/>
      </button>
      {unknown?.id !== id && <Action onClick={() => open('value', id)}><ChartNoAxesCombined size={16}/>{i18n.t(strings.atlas.systems.editValueCost)}</Action>}
    </>}
    <Action onClick={() => open('simulate',id)} after={check ?? 'Sketch'}><FlaskConical size={16}/>{i18n.t(strings.atlas.systems.simulateApp)}</Action>
    <Action onClick={() => open('contracts',id)}><FileCheck2 size={16}/>{i18n.t(strings.atlas.systems.checkContracts)}</Action>
    <Action onClick={() => selected.providers.length ? open('providers', id) : go({view:'connect', target:id})}
      after={selected.providers.length ? `${selected.providers.length} proposed` : ''}>
      <GitCompare size={16}/>{i18n.t(strings.atlas.systems.compareProviders)}</Action>
    {trail(index,id).some(t => t.id === 'seat-handoff') && <Action onClick={() => open('assessment',id)}>
      <FileCheck2 size={16}/>{i18n.t(strings.atlas.systems.testAFieldChange)}</Action>}
    {!draft && !summary.error && <Action onClick={() => open('briefs',id)}
      after={`${summary.items.length} ${count ? 'apps' : 'app'}`}><ListChecks size={16}/>{i18n.t(strings.atlas.systems.assignWork)}</Action>}
    {!draft && <button className="sys-remove" onClick={() => open('unlist',id)}>{i18n.t(strings.atlas.systems.removeFromShortlist)}</button>}
  </section>
}

export function Planned() {
  const {target, world, open, go, docs, panel} = useAtlas()
  const [graph, showGraph] = useState(true)
  const preview = world.id === 'scale'
  const {list, active, index, name, supplier} = usePlan()
  const targetTile = index.get(target)
  // Start on the most connected release so both prerequisites and downstream
  // effects are visible even when the server sends documents in ID order.
  const degree = (id: string) => active.reduce((n,a) => n + (a.id === id ?
    a.deps.length + a.providers.length : Number(a.deps.includes(id))), 0)
  const central = [...active].sort((a,b) => degree(b.id) - degree(a.id))[0]
  const focus = targetTile?.kind === 'app' && available(index,target) ? target :
    active.find(a => target && trail(index, a.id).some(t => t.id === target))?.id ??
    central?.id
  const saved = active.find(a => a.id === focus)
  const selected = saved ?? (focus ? initialRelease(focus, docs) : undefined)
  const visible = !saved && selected ? [...active,selected] : active
  const reserved = list.length - active.length
  useEffect(() => {
    if (focus && focus !== target && !panel) go({target:focus}, true)
  }, [focus, target, go, panel])
  const select = (id: string) => {
    if (available(index,id)) go({target:id})
    else open('inactive')
  }
  const held = reserved > 0 && <button className="sys-held" onClick={() => open('inactive')}>{reserved} {i18n.t(strings.atlas.systems.inactive)}</button>
  const add = () => open(list.length >= limit ? 'inactive' : 'shortlist')
  const props: BoardProps | undefined = selected ? {
    list:visible, selected, draft:!saved, preview,
    summary:estimate(visible, index, selected.id), name, supplier, select,
    inspect:id => go({system:id}), edit:id => preview ? open('shortlist') : open('release',id),
  } : undefined

  return <section className="sys-root sys-planned">
    <div className="toolbar sys-toolbar">
      <Travel/><SystemTabs/>
      <span>{world.name} · {preview ? 'Read only' : `Revision ${world.revision}`}</span>
      <button className="btn push" onClick={add}>{preview ? <><Search size={16}/>{i18n.t(strings.atlas.systems.findAnApp)}</> : <><Plus size={16}/>{i18n.t(strings.atlas.systems.addApp)}</>}</button>
    </div>
    {props ? <div className="sys-workspace">
      <section className="sys-board">
        <div className="sys-heading">
          <div>
            <small className="eyebrow">{preview ? world.name : `${i18n.t(strings.atlas.systems.shortlist)} ${list.length} / ${limit}`}</small>{held}
            {preview ? <button className="sys-pick" onClick={add}><b>{name(props.selected.id)}</b><ChevronDown size={18}/></button> : <label className="sys-pick">
              <b>{name(props.selected.id)}</b><ChevronDown size={18}/>
              <select aria-label={i18n.t(strings.atlas.systems.selectProposal)} value={props.selected.id} onChange={e => select(e.target.value)}>
                {visible.map(v => <option key={v.id} value={v.id}>{name(v.id)}{props.draft && props.selected.id === v.id ? ' · outside shortlist' : ''}</option>)}
              </select>
            </label>}
          </div>
          <div className="sys-segment" role="group" aria-label={i18n.t(strings.atlas.systems.dependencyView)}>
            <button aria-label={i18n.t(strings.atlas.systems.graph)} aria-pressed={graph} onClick={() => showGraph(true)}><Network size={16}/><span>{i18n.t(strings.atlas.systems.graph)}</span></button>
            <button aria-label={i18n.t(strings.atlas.systems.list)} aria-pressed={!graph} onClick={() => showGraph(false)}><List size={16}/><span>{i18n.t(strings.atlas.systems.list)}</span></button>
          </div>
        </div>
        {graph ? <Diagram {...props}/> : <Register {...props}/>}
        <footer className="sys-legend"><span>{i18n.t(strings.atlas.systems.requiredApp)}</span><span>{i18n.t(strings.atlas.systems.candidateProvider)}</span>
          <em>{i18n.t(strings.atlas.systems.proposedLinksReuseUnverified)}</em>
        </footer>
      </section>
      <Details key={props.selected.id} {...props}/>
    </div> : preview ? <div className="sys-empty">
      <h2>{world.name}</h2>
      <p>{world.description}</p>
      <button className="btn primary" onClick={add}>{i18n.t(strings.atlas.systems.searchPlannedApps)}</button>
    </div> : <div className="sys-empty">
      <h2>{i18n.t(strings.atlas.systems.startAShortlist)}</h2>
      <p>{i18n.t(strings.atlas.systems.chooseAnAppInPlanOrDesignOne)}</p>
      <button className="btn primary" onClick={add}>{i18n.t(strings.atlas.systems.addFirstApp)}</button>{held}
    </div>}
  </section>
}
