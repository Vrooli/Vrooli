import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import {ArrowUpRight, GitCompare, RefreshCw, ShieldCheck} from 'lucide-react'
import {useEffect, useLayoutEffect, useMemo, useRef, useState} from 'react'
import {systemTitle} from '../connect/matching'
import {useAtlas} from '../context'
import type {SystemItem} from '../model'
import {Modal, Travel} from '../shared'
import {Pager} from './Editor'
import {SystemTabs} from './Planned'
import {inventory, traceImpact, type Inventory as Graph, type Peer, type Source} from './graph'
import {usePlan} from './usePlan'
import './inventory.css'

const color = (peer: Peer) => ['#6ae8cd','#ffb16c','#89bdff','#b69bf6','#ff92bb','#e3ed86'][peer.n % 6]
const number = (n: number) => String(n).padStart(2, '0')
const clean = (s: string) => s.trim().toLowerCase().replace(/[-_]+/g, ' ')
// A consumer can both declare a provider and import its Go package.
// In the combined view each piece of evidence gets a separate row.
const labels = (source: Source) => source === 'import' ? ['Importers','Imports'] as const :
  source === 'all' ? ['Incoming links','Outgoing links'] as const : ['Dependents','Dependencies'] as const
const known = (item: SystemItem, source: Source) => source === 'import' ? item.scanned : !item.missing
const match = (p: Peer, q: string) => clean([p.item.id,p.item.name,systemTitle(p.item)].join(' ')).includes(clean(q))
const byIncoming = (a: Peer,b: Peer) => b.incoming.length - a.incoming.length || a.n - b.n

// The scale fixture is isolated from the repository, the URL and commit pipeline.
function samples(): SystemItem[] {
  return Array.from({length:5000}, (_,i) => ({
    id:`sample-${i+1}`, name:`Sample ${i+1}`, kind:'fixture', source:'Synthetic',
    dependencies:[1,5,17,37,125].map(d => `sample-${1 + (i+d) % 5000}`),
  }))
}

interface NetworkProps {
  graph: Graph
  peer: Peer
  source: Source
  select: (id: string) => void
}

function Chord({graph, peer, source, select}: NetworkProps) {
  const [page, setPage] = useState(0)
  const [hover, setHover] = useState<Peer>()
  const [incoming, outgoing] = labels(source)
  const {ring, links, total} = useMemo(() => {
    const ids = new Set([...peer.incoming.map(e => e.from), ...peer.outgoing.map(e => e.to)])
    ids.delete(peer.item.id)
    const order = [...graph.nodes.values()].sort(byIncoming)
    const neighbors = order.filter(p => ids.has(p.item.id))
    const context = order.filter(p => p !== peer && !ids.has(p.item.id) && known(p.item,source))
    const ring = [peer,...neighbors.slice(page*33,(page+1)*33),...context].slice(0,34)
    const position = new Map(ring.map((p,i) => [p.item.id,i]))
    const links = ring.flatMap((p,i) => p.outgoing.flatMap(e => {
      const j = position.get(e.to)
      return j !== undefined ? [{i,j,kind:e.kind}] : []
    })).sort((a,b) => Number(!a.i || !a.j) - Number(!b.i || !b.j))
    return {ring, links, total:neighbors.length}
  }, [peer, graph, page, source])
  const max = Math.max(...ring.map(p => p.incoming.length),1)
  const point = (i: number) => {
    const angle = i * 2 * Math.PI / ring.length
    return `${Math.sin(angle) * 178} ${-Math.cos(angle) * 178}`
  }
  const describe = (p: Peer) => {
    const count = (n: number) => n || (known(p.item, source) ? 0 : '—')
    return `${number(p.n)} · ${systemTitle(p.item)} · ${count(p.incoming.length)} ${incoming.toLowerCase()} · ${count(p.outgoing.length)} ${outgoing.toLowerCase()}`
  }
  return <section className="sys-plot">
    <div><h2>{systemTitle(peer.item)}</h2>
      <div className="sys-readout" aria-live="polite">
        {hover ? describe(hover) : `${ring.length} of ${graph.nodes.size.toLocaleString()} entries · ${total} direct neighbors`}
      </div>
    </div>
    <svg className="sys-chord" viewBox="-231 -231 462 462" role="group" aria-label={i18n.t(strings.atlas.systems.dependencyChordSelectedAppAtTwelveOClock)}>
      <circle r="166" stroke="#526076" fill="none" strokeDasharray="1 6"/>
      {links.map(({i,j,kind},n) => {
        const active = hover === ring[i] || hover === ring[j]
        const direct = !i || !j
        return <path key={`${i}/${j}/${kind}/${n}`} d={'M' + point(i) + ' Q0 0 ' + point(j)} fill="none"
          stroke={active ? '#f7fcff' : !i ? '#ffb16c' : !j ? '#6ae8cd' : '#849cc4'}
          opacity={active ? 1 : direct ? .84 : .15} strokeWidth={active ? 2 : direct ? 1.7 : 1}/>
      })}
      {ring.map((p,i) => {
        const angle = 360*i/ring.length, h = 6 + 21*p.incoming.length/max
        const choose = () => select(p.item.id)
        return <g key={p.item.id} transform={`rotate(${angle})`} role="button" tabIndex={0} aria-label={describe(p)}
          onPointerEnter={() => setHover(p)} onPointerLeave={() => setHover(undefined)}
          onFocus={() => setHover(p)} onBlur={() => setHover(undefined)}
          onClick={choose} onKeyDown={e => {
            if (e.key === 'Enter' || e.key === ' ') {e.preventDefault(); choose()}
          }}>
          <title>{describe(p)}</title>
          <rect x="-16" y="-229" width="32" height="56" fill="transparent"/>
          <rect x="-12" y={-178-h} width="24" height={h} rx="3" fill={i && hover !== p ? color(p) : '#fff'}/>
          <text y="-211" fill="#dde5f2" fontSize={p.n > 999 ? 10 : 13} textAnchor="middle"
            transform={`rotate(${angle > 90 && angle < 270 ? 180 : 0} 0 -215)`}>{number(p.n)}</text>
        </g>
      })}
    </svg>
    <div>
      {total > 33 && <Pager total={total} size={33} label={i18n.t(strings.atlas.systems.neighbors)} page={page} setPage={setPage}/>}
      <div className="sys-key"><span>● {incoming}</span><span>● {outgoing}</span>{i18n.t(strings.atlas.systems.barLength)} {incoming.toLowerCase()}</div>
    </div>
  </section>
}

function Directory({graph, peer, source, select}: NetworkProps) {
  const size = 50
  const [query,setQuery] = useState('')
  const [page,setPage] = useState(Math.floor((peer.n - 1)/size))
  const index = useRef<HTMLDivElement>(null)
  const results = useMemo(() => {
    const term = clean(query)
    const all = [...graph.nodes.values()]
    if (!term) return all
    const exact = (item: SystemItem) => [item.id,item.name,systemTitle(item)].some(text => clean(text) === term)
    return all.filter(p => match(p,query)).sort((a,b) =>
      Number(exact(b.item)) - Number(exact(a.item)) || Number(!!a.item.missing) - Number(!!b.item.missing))
  }, [graph,query])
  const last = useRef(peer)
  useEffect(() => {
    if (last.current === peer) return
    last.current = peer
    if (match(peer,query)) setPage(Math.floor(results.indexOf(peer)/size))
    else {setQuery(''); setPage(Math.floor((peer.n - 1)/size))}
  }, [peer, query, results])
  useLayoutEffect(() => {
    const box = index.current
    if (box) box.scrollTop = (box.querySelector<HTMLElement>('[aria-pressed=true]')?.offsetTop ?? 0) - 64
  }, [peer, page, query])
  const shown = results.slice(page * size,(page + 1) * size)
  return <section className="sys-catalog">
    <input type="search" placeholder={i18n.t(strings.atlas.systems.findAnApp)} aria-label={i18n.t(strings.atlas.systems.filterApps)} value={query}
      onChange={e => {setQuery(e.target.value); setPage(0)}}
      onKeyDown={e => {if (e.key === 'Enter' && shown[0]) select(shown[0].item.id)}}/>
    <div className="sys-count">{results.length.toLocaleString()} {query ? results.length === 1 ? 'result' : 'results' : 'entries'} · {labels(source)[0]}</div>
    <div ref={index} className="sys-index">
      {shown.map(p => <button key={p.item.id} aria-pressed={peer === p} onClick={() => select(p.item.id)}>
        <small>{number(p.n)}</small><i style={{background:color(p)}}/>
        <span>{systemTitle(p.item)}{p.item.missing ? ' (missing)' : ''}</span>
        <b>{known(p.item,source) || p.incoming.length ? p.incoming.length : '—'}</b>
      </button>)}
      {!shown.length && <p>{i18n.t(strings.atlas.systems.noMatches)}</p>}
    </div>
    {results.length > size && <Pager total={results.length} size={size} setPage={setPage} page={page} label={i18n.t(strings.atlas.systems.apps)}/>}
  </section>
}

function Evidence({graph,peer,source,select}: NetworkProps) {
  const [inbound,setInbound] = useState(!!peer.incoming.length)
  const {links,open,go,observedAt} = useAtlas()
  const {name,active} = usePlan()
  const {item} = peer
  const fixture = item.kind === 'fixture'
  const targets = links.filter(l => l.system === item.id)
  const proposals = active.filter(a => a.providers.includes(item.id))
  const present = known(item,source)
  const date = observedAt && new Date(observedAt).toLocaleDateString()
  const origin = source === 'declared' ? 'Manifest declarations' : source === 'import' ? 'Go imports' : 'Declarations and imports'
  const edges = inbound ? peer.incoming : peer.outgoing
  const [from,to] = labels(source)
  const count = (n:number) => n || (present ? 0 : '—')
  return <section className="sys-evidence">
    <div>
      <strong>{fixture ? 'Synthetic fixture' : item.name}</strong>
      {item.description && <p>{item.description}</p>}
      <p className="sys-note">{fixture ? 'Synthetic links only. This study is separate from your work.' :
        (origin + (date ? ' · ' + date : '') + '. ' + (present ? 'Runtime use is unverified.' :
        'Outside this source. Missing relationships are inconclusive.'))}</p>
      {item.warnings?.map(warning => <p key={warning} className="sys-warning">{warning}</p>)}
      {!fixture && proposals.length > 0 && <div className="sys-reuse">
        <small>{i18n.t(strings.atlas.systems.proposedReuse)}</small>
        {proposals.map(a => <button key={a.id} className="sys-action" onClick={() => go({target:a.id, system:''})}>{name(a.id)} ↗</button>)}
      </div>}
    </div>
    <div className="sys-edges">
      <div className="row">
        <button className="btn" aria-pressed={inbound} onClick={() => setInbound(true)}>{from} · {count(peer.incoming.length)}</button>
        <button className="btn" aria-pressed={!inbound} onClick={() => setInbound(false)}>{to} · {count(peer.outgoing.length)}</button>
      </div>
      {edges.map((edge,i) => {
        const id = inbound ? edge.from : edge.to
        const other = graph.nodes.get(id)
        const title = other ? systemTitle(other.item) : id
        const suffix = edge.kind === 'import' ? `${edge.evidence?.length ?? 0} refs` :
          fixture ? 'sample' : edge.required ? 'required' : 'optional'
        return <details key={`${id}/${edge.kind}/${i}`}>
          <summary>{title}<span>{suffix}</span></summary>
          {other && <button className="btn" onClick={() => select(id)}>{i18n.t(strings.atlas.systems.follow)} {title}</button>}
          {edge.description && <p>{edge.description}</p>}
          {edge.evidence?.map((e,j) => <p key={j}><code>{e}</code></p>)}
        </details>
      })}
      {!edges.length && <p>{present ? 'No links recorded in this direction.' : 'No coverage for this app.'}</p>}
    </div>
    {!fixture && <div>
      <strong>{i18n.t(strings.atlas.systems.planTargets)} {targets.length}</strong>
      {targets.map(l => <button className="sys-action" key={l.id} onClick={() => go({view:'connect',target:l.target,system:item.id})}>
        <GitCompare size={16}/>{name(l.target)}<span className="push muted">{l.relation}</span>
      </button>)}
      <div className="row">
        <button className="btn" onClick={() => go({view:'connect', system:item.id, panel:'choose-plan', focus:'keep-system'})}>{i18n.t(strings.atlas.systems.chooseTarget)}</button>
        <button className="btn" onClick={() => open('impact',item.id)}>{i18n.t(strings.atlas.systems.traceImpact)}</button>
      </div>
      <p className="sys-note">{i18n.t(strings.atlas.systems.impactFollowsBothDeclarationsAndImports)}</p>
    </div>}
  </section>
}

export function Inventory() {
  const {go, system, focus, systems, source:status, open, refreshSource, warnings} = useAtlas()
  const [source,setSource] = useState<Source>(focus === 'import' || focus === 'all' ? focus : 'declared')
  const [sample,setSample] = useState('')
  const fixture = !!sample
  const graph = useMemo(() => inventory(fixture ? samples() : systems, source), [fixture,systems,source])
  const peer = graph.nodes.get(sample || system) ?? (system === 'inventory' ? graph.nodes.values().next().value : undefined)
  useEffect(() => {
    if (!fixture && peer && system === 'inventory') go({system:peer.item.id},true)
  }, [peer, fixture, system, go])
  useEffect(() => {
    if (focus === 'import' || focus === 'all' || focus === 'declared') setSource(focus)
  }, [focus])
  const current = peer?.item
  const select = (id: string) => fixture ? setSample(id) : go({system:id,focus:source})
  const change = (value: string) => {
    if (value === 'fixture') {setSample('sample-1'); setSource('declared'); return}
    if (value === 'declared' || value === 'import' || value === 'all') {
      setSample('')
      setSource(value)
      go({focus:value},true)
    }
  }
  const props = peer && {graph,peer,source,select}
  return <section className="sys-root sys-inventory">
    <div className="toolbar sys-toolbar">
      <Travel/><SystemTabs/>
      <select aria-label={i18n.t(strings.atlas.systems.relationshipSource)} value={fixture ? 'fixture' : source} onChange={e => change(e.target.value)}>
        <option value="import">{i18n.t(strings.atlas.systems.goImports)}</option>
        <option value="declared">{i18n.t(strings.atlas.systems.declared)}</option>
        <option value="all">{i18n.t(strings.atlas.systems.allLinks)}</option>
        <option value="fixture">{i18n.t(strings.atlas.systems.label5000Fixture)}</option>
      </select>
      <span>{graph.nodes.size.toLocaleString()} {i18n.t(strings.atlas.systems.entries)} {graph.total.toLocaleString()} {i18n.t(strings.atlas.systems.links)}</span>
      {fixture ? <button className="btn push" onClick={() => change('declared')}>{i18n.t(strings.atlas.systems.exitFixture)}</button> : current && <>
        <button className="btn push sys-propose" aria-label={i18n.t(strings.atlas.systems.planWithThisApp)} disabled={current.missing}
          onClick={() => open('shortlist',current.id)}>{i18n.t(strings.atlas.systems.plan)}<span> {i18n.t(strings.atlas.systems.withThisApp)}</span></button>
        <button className="btn" onClick={() => go({view:'connect',system:current.id})}>{i18n.t(strings.atlas.systems.connect)}<span> {i18n.t(strings.atlas.systems.toPlan)}</span></button>
        <button className="btn primary" onClick={() => open('inspect',current.id)}>{i18n.t(strings.atlas.systems.inspect)}<span> {i18n.t(strings.atlas.systems.app)}</span></button>
      </>}
    </div>
    {props ? <div className="sys-layout">
      <Directory key={fixture ? 'fixture' : source} {...props}/>
      <Chord key={'graph' + source + props.peer.item.id} {...props}/>
      <Evidence key={'details' + source + props.peer.item.id} {...props}/>
    </div> : <div className="sys-empty">
      {graph.nodes.size ? <>
        <h2>{i18n.t(strings.atlas.systems.inventoryUnavailable)}</h2>
        <p>{system} {i18n.t(strings.atlas.systems.isOutsideTheCurrentInventory)}</p>
        <button className="btn" onClick={() => select('inventory')}>{i18n.t(strings.atlas.systems.inventory)}</button>
      </> : <h2>{status}</h2>}
      <button className="btn" onClick={() => void refreshSource()}><RefreshCw size={16}/>{i18n.t(strings.atlas.systems.refreshInventory)}</button>
      {!!warnings?.length && <details>
        <summary>{i18n.t(strings.atlas.systems.repositoryInventory)} · {warnings.length}</summary>
        {warnings.map(w => <p key={w}>{w}</p>)}
      </details>}
    </div>}
  </section>
}

export function Impact({id}: {id: string}) {
  const {links, close, go, systems} = useAtlas()
  const {active, name, supplier} = usePlan()
  const [source,setSource] = useState<Source>('all')
  const paths = useMemo(() => traceImpact(inventory(systems,source),id),[systems,id,source])
  const affected = (key: string) => key === id || paths.has(key)
  const targets = new Map(links.filter(link => affected(link.system)).map(link => [link.target,link.system]))
  for (const release of active) {
    const provider = release.providers.find(affected)
    if (provider && !targets.has(release.id)) targets.set(release.id,provider)
  }
  return <Modal title={'Impact of retiring ' + supplier(id)} onClose={close}>
    <div className="sys-impact">
      <div className="sys-segment" role="group" aria-label={i18n.t(strings.atlas.systems.traceSource)}>
        {(['all','declared','import'] as const).map(v =>
          <button key={v} aria-pressed={source === v} onClick={() => setSource(v)}>{v === 'declared' ? 'Declared' : v === 'import' ? 'Go imports' : 'All links'}</button>)}
      </div>
      <p>{paths.size} {i18n.t(strings.atlas.systems.directOrIndirectDependents)} {targets.size} {i18n.t(strings.atlas.systems.planTargetsToReviewOneShortestPathPer)}</p>
      <small className="eyebrow">{i18n.t(strings.atlas.systems.planTargets2)}</small>
      {[...targets].map(([target,system]) => <button key={target} className="sys-action"
        onClick={() => go({view:'connect',target,system})}>
        <GitCompare size={16}/>{name(target)}<span className="push muted">{supplier(system)}</span>
      </button>)}
      <small className="eyebrow">{i18n.t(strings.atlas.systems.dependencyPaths)}</small>
      {[...paths].map(([key,path]) => <button key={key} className="sys-action"
        onClick={() => go({view:'systems',system:key,focus:source})}>{path.map(supplier).join(' → ')}
        <span className="push muted">{path.length - 1} {i18n.t(strings.atlas.systems.hops)}</span></button>)}
    </div>
  </Modal>
}

export function Inspect({id}: {id: string}) {
  const {open, go, close, refreshSource, warnings, source, observedAt} = useAtlas()
  const {systemsById,supplier} = usePlan()
  const item = systemsById.get(id)
  if (!item) return <Modal title={i18n.t(strings.atlas.systems.inventoryUnavailable)} onClose={close}>
    <p>{id} {i18n.t(strings.atlas.systems.isOutsideTheCurrentInventory)}</p>
    <button className="btn" onClick={() => void refreshSource()}>{i18n.t(strings.atlas.systems.refreshInventory)}</button>
  </Modal>
  const url = item.url && /^https?:\/\//i.test(item.url) ? item.url : undefined
  return <Modal title={supplier(id)} subtitle={item.kind + ' · ' + id} onClose={close} wide>
    <div className="sys-inspect">
      <section>
        <small className="eyebrow">{i18n.t(strings.atlas.systems.repositoryInventory)}</small>
        <h2>{item.name}</h2><p>{item.description}</p>
        {url ? <>
          <a className="btn primary" href={url} target="_blank" rel="noreferrer">{i18n.t(strings.atlas.systems.openInPortal)} <ArrowUpRight size={16}/>
          </a>
          <p>{i18n.t(strings.atlas.systems.mayWakeASleepingApp)}</p>
          <input readOnly value={url} onFocus={e => e.target.select()} aria-label={i18n.t(strings.atlas.systems.appAddress)}/>
        </> : <p>{item.hasUi ? 'Portal address unavailable.' : 'No UI declared.'}</p>}
        <button className="btn" onClick={() => go({view:'connect',system:id})}>{i18n.t(strings.atlas.systems.connectToPlan)}</button>
        <button className="btn" onClick={() => open('impact',id)}>{i18n.t(strings.atlas.systems.traceImpact)}</button>
      </section>
      <section>
        <h3><ShieldCheck size={18}/>{i18n.t(strings.atlas.systems.evidence)}</h3>
        <p>{source}{observedAt && ' · ' + new Date(observedAt).toLocaleString()}</p>
        <p>{i18n.t(strings.atlas.systems.manifestAndImportEvidenceDoesNotEstablishRuntime)}</p>
        {item.manifest && <p><code>{item.manifest}</code></p>}
        {item.revision && <details><summary>{i18n.t(strings.atlas.systems.sourceRevision)}</summary><code>{item.revision}</code></details>}
        <button className="sys-action" onClick={() => go({view:'systems',system:id,focus:'declared'})}>{i18n.t(strings.atlas.systems.declaredDependencies)}<span className="push muted">{item.declared?.length ?? '—'}</span></button>
        <button className="sys-action" onClick={() => go({view:'systems',system:id,focus:'import'})}>{i18n.t(strings.atlas.systems.goImports)}<span className="push muted">{item.scanned ? item.imports?.length : 'Outside scan'}</span></button>
        {[...(item.warnings ?? []),...(warnings ?? [])].map((w,i) => <p className="sys-warning" key={i}>{w}</p>)}
        <button className="btn" onClick={() => void refreshSource()}><RefreshCw size={16}/>{i18n.t(strings.atlas.systems.refreshInventory)}</button>
      </section>
    </div>
  </Modal>
}
