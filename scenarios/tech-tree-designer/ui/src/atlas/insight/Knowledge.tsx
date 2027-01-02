import { findPassage } from './find'
import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useMemo, useRef, useState } from 'react'
import { ArrowRight, ArrowUpRight, ChevronLeft, List, Plus, Search, Waypoints } from 'lucide-react'
import { useAtlas } from '../context'
import { Modal } from '../shared'
import { checkScope } from '../systems/evidence'
import { Digest } from './Digest'
import { Refine, type Editing } from './Refine'
import { affected, insightLabels, metrics } from './measures'
import {
  challenged, fields, questions, settled, stateOf, title, unfiled,
  type Thread, type Understanding,
} from './records'
import { related } from './suggestions'

const when = (date:string) => new Date(date).toLocaleString(undefined,{dateStyle:'medium',timeStyle:'short'})

const chapters = new Map([
  ['readiness','Commissioning decision'], ['field','Two readers of one reply'], ['matching','Matching capabilities'],
  ['logic','Decision mathematics'], ['models','World models'], ['assurance','Lean and simulation'],
  ['team','Contributor handoff'], ['compass','Compass tour'], ['contract','Identity and evidence'],
  ['foundation','Foundation and rollout'],
])
function Reference({value}:{value:string}) {
  let url: URL
  try {url = new URL(value)} catch {return <>{value}</>}
  if (!['http:','https:'].includes(url.protocol) || url.username || url.password) return <>{value}</>
  const chapter = url.hostname === 'localhost' && url.pathname === '/preview/atlas-living-systems--terrain/research.html'
    ? chapters.get(url.hash.slice(1)) : undefined
  return <a className="ins-reference" href={url.href} title={url.href} target="_blank" rel="noopener noreferrer">
    {chapter ? 'Web Studio · '+chapter : value}<ArrowUpRight size={15}/>
  </a>
}

function Jump({name,detail,onClick}:{name:string; detail?:string; onClick:()=>void}) {
  return <button type="button" className="ins-jump" onClick={onClick}>
    <span><strong>{name}</strong>{detail && <small>{detail}</small>}</span><ArrowUpRight size={16}/>
  </button>
}
function History({thread,edit}:{thread:Thread;edit:(next:Editing)=>void}) {
  const atlas = useAtlas()
  const entries = [...thread.beliefs,...thread.evidence,...thread.decisions,...thread.outcomes].sort((a,b) => b.at.localeCompare(a.at))
  if (!entries.length) return null
  return <section className="ins-group">
    <h3>{i18n.t(strings.atlas.insight.howItEvolved)}</h3>
    <ol className="ins-timeline">
      {entries.map(item => {
        if ('structure' in item) {
          const links = [
            ...item.targets.map(id => atlas.tiles.find(t => t.id===id)?.name ?? id),
            ...item.systems.map(id => atlas.systems.find(s => s.id===id)?.name ?? id),
          ]
          return <li key={item.id}>
            <small>{when(item.at)}</small>
            <details>
              <summary>{item.id===thread.belief.id ? 'Current interpretation' : 'Earlier interpretation'}</summary>
              <dl className="ins-properties">
                {fields.filter(k => item.structure[k]).map(k => <div key={k}><dt>{questions[k]}</dt><dd>{item.structure[k]}</dd></div>)}
                {!!links.length && <div><dt>{i18n.t(strings.atlas.insight.affectedAreasAndSystems)}</dt><dd>{links.join(', ')}</dd></div>}
                {!!item.priority && <div><dt>{i18n.t(strings.atlas.insight.importance)}</dt><dd>{item.priority} / 5</dd></div>}
              </dl>
            </details>
          </li>
        }
        const old = 'stance' in item && !thread.current.includes(item)
        const label = 'choice' in item ? item.id === thread.latest?.id ? 'Latest decision' : 'Earlier decision' :
          'stance' in item ? item.stance + (old ? thread.expired.includes(item) ? ' · Expired' : ' · Replaced' : '') :
          'Outcome · '+item.result
        return <li key={item.id} data-alert={'stance' in item && item.stance==='Challenges' && !old}>
          <div className="ins-row"><b>{label}</b><small className="muted">{when(item.at)}</small></div>
          {'choice' in item ? <>
            <p className="ins-literal">{item.choice}</p>
            <p>{item.reason}</p>
            <small>{i18n.t(strings.atlas.insight.reconsiderWhen)} {item.trigger}{item.review && ' · '+item.review}</small>
          </> : <>
            <p className="ins-literal">{item.finding}</p>
            <small><Reference value={item.source}/></small>
            {'stance' in item ? <>
              {!!item.expires && <small>{i18n.t(strings.atlas.insight.validThrough)} {item.expires}</small>}
              <div className="ins-row">
                {item.brief && <button className="btn ins-plain" onClick={() => atlas.open('briefs',item.brief)}>{i18n.t(strings.atlas.insight.reviewWork)}</button>}
                {(!old || thread.expired.includes(item)) &&
                  <button className="btn ins-plain" onClick={() => edit({mode:'Evidence',replacing:item})}>{i18n.t(strings.atlas.insight.updateEvidence)}</button>}
              </div>
            </> : <small>{i18n.t(strings.atlas.insight.decision)} {thread.decisions.find(d => d.id===item.resolution)?.choice ?? 'Unavailable'}</small>}
          </>}
        </li>
      })}
    </ol>
  </section>
}

function ThreadView({data,thread,scroll}:{data:Understanding;thread:Thread;scroll:()=>void}) {
  const atlas = useAtlas()
  const {thought,belief} = thread
  const [editing,setEditing] = useState<Editing>()
  const others = useMemo(() => related(data,thread),[data,thread])
  function edit(next?: Editing) {
    setEditing(next)
    scroll()
  }
  if (editing) return <Refine data={data} thread={thread} {...editing} done={() => edit()}/>
  const structure = fields.filter(key => belief.structure[key]?.trim())
  const attention = !!thread.reasons.length || challenged(thread) && !settled(thread)
  const challenge = attention && thread.current.find(e => e.stance === 'Challenges')
  return <div className="stack ins-section">
    <div className="ins-row">
      <span className="eyebrow">{thought.source} · {when(thought.at)}</span>
      <span className="ins-state" data-state={stateOf(thread)}>{stateOf(thread)}</span>
    </div>
    <h2 className="ins-title">{title(thread)}</h2>
    {thought.reference && <small className="muted"><Reference value={thought.reference}/></small>}
    {thread.comparisonIssue ? <div className="ins-warning" role="alert">
      <p>{thread.comparisonIssue}</p>
      <button className="btn" onClick={() => atlas.open('routes')}>{i18n.t(strings.atlas.insight.comparePaths)}</button>
    </div> : attention && <div className="ins-warning">
      {challenge ? <><b>{challenge.finding}</b>{challenge.source !== thought.reference && <><br/><Reference value={challenge.source}/></>}</> : thread.reasons.join(' · ')}
    </div>}
    {thread.latest && <div className="ins-note">
      <span className="eyebrow">{settled(thread) ? 'Current decision' : 'Decision under review'}</span>
      <p className="ins-literal">{thread.latest.choice}</p>
      <small>{i18n.t(strings.atlas.insight.reconsiderWhen)} {thread.latest.trigger}</small>
    </div>}
    <div className="ins-row">
      <button className={attention ? 'btn' : 'btn primary'} onClick={() => edit({mode:'Structure'})}>
        <Waypoints size={16}/>{structure.length ? 'Edit structure' : 'Add structure'}
      </button>
      <button className="btn" onClick={() => edit({mode:'Evidence'})}>{i18n.t(strings.atlas.insight.addEvidence)}</button>
      <button disabled={!!thread.comparisonIssue} className={attention ? 'btn primary' : 'btn'} onClick={() => edit({mode:'Decision'})}>{thread.latest ? 'Reconsider' : 'Decide'}</button>
      {thread.latest && <button className="btn" onClick={() => edit({mode:'Outcome'})}>{i18n.t(strings.atlas.insight.addOutcome)}</button>}
      <button className="btn ins-plain" disabled={!!thread.comparisonIssue} onClick={() => atlas.open('briefs',thought.id)}>{i18n.t(strings.atlas.insight.investigate)}<ArrowRight size={16}/></button>
    </div>
    <details open={!structure.length && thought.body.length < 2400 || thought.body.length < 450 && thought.source === 'Conversation'} className="ins-original">
      <summary>{i18n.t(strings.atlas.insight.originalThought)}{thought.by ? ' · '+thought.by : ''}</summary>
      <p className="ins-literal">{thought.body}</p>
    </details>
    {!unfiled(belief) && <div className="ins-row">
      {belief.targets.map(id => <button key={id} className="btn" onClick={() => atlas.open('knowledge',id)}>
        {data.index.tree.byId.get(id)?.name ?? 'Unavailable area'}<ArrowUpRight size={14}/>
      </button>)}
      {belief.systems.map(id => <button key={id} className="btn" onClick={() => atlas.open('knowledge','system:'+id)}>
        {data.index.bySystem.get(id)?.name ?? id}<ArrowUpRight size={14}/>
      </button>)}
    </div>}
    {structure.length > 0 && <dl className="ins-properties">
      {structure.filter(key => key !== 'hypothesis' || belief.structure.hypothesis !== title(thread)).map(key => <div key={key}><dt>{questions[key]}</dt><dd>{belief.structure[key]}</dd></div>)}
      {belief.priority > 0 && <div><dt>{i18n.t(strings.atlas.insight.importance)}</dt><dd>{belief.priority} / 5</dd></div>}
    </dl>}
    <History thread={thread} edit={edit}/>
    {others.length>0 && <section className="ins-group">
      <h3>{i18n.t(strings.atlas.insight.relatedThoughts)}</h3>
      {others.map(({other}) => <Jump key={other.thought.id} name={title(other)} detail={stateOf(other)}
        onClick={() => atlas.open('knowledge',other.thought.id)}/>)}
    </section>}
  </div>
}

function Profile({data,focus}:{data:Understanding;focus:string}) {
  const atlas = useAtlas()
  const {index} = data
  const root = !focus
  const tile = index.tree.byId.get(focus)
  const system = index.bySystem.get(focus.replace(/^system:/,''))
  const id = tile?.id ?? ''
  const links = tile ? (tile.kind === 'app' ? index.links.get(id) ?? [] :
    atlas.links.filter(l => index.tree.path(l.target).some(parent => parent.id === id))) : atlas.links.filter(l => l.system===system?.id)
  const subjects = [...data.threads.values()].filter(t => {
    if (root) return true
    if (system && !tile) return t.belief.systems.includes(system.id) || links.some(l => t.belief.targets.includes(l.target))
    return [...affected(index,t)].some(key => index.tree.path(key).some(a => a.id===id))
  }).sort((a,b) => b.revision-a.revision)
  const check = tile?.kind==='app' && checkScope(atlas,index.tree.byId,id).rows.find(r => r.id===id)
  if (!tile && !system && !root) return <p>{i18n.t(strings.atlas.insight.thisAreaOrSystemIsUnavailableInThe)}</p>
  return <div className="stack ins-section">
    <span className="eyebrow">{tile?.kind ?? system?.kind ?? i18n.t(strings.atlas.insight.understanding)}</span>
    <h1>{tile?.name ?? system?.name ?? atlas.world.name}</h1>
    <p>{root ? atlas.world.description || 'Explore what we know, where evidence is missing and which decisions need attention.' :
      tile?.outcome || tile?.description || system?.description || 'Purpose has not been recorded.'}</p>
    {tile?.source && <small className="muted"><Reference value={tile.source}/></small>}
    <div className="ins-row">
      <button className="btn primary" onClick={() => atlas.go({view:system && !tile?'systems':'plan',target:id,system:tile?'':system?.id ?? '',panel:'capture',focus:id})}>
        <Plus size={16}/>{i18n.t(strings.atlas.insight.captureAThought)}</button>
      {root && <button className="btn" onClick={() => atlas.open('knowledge','digest')}>{i18n.t(strings.atlas.insight.whatChanged)}</button>}
      {tile && <button className="btn" onClick={() => atlas.go({view:'plan',target:id})}>{i18n.t(strings.atlas.insight.showOnMap)}</button>}
      <button className="btn" onClick={() => atlas.go({view:'connect',target:id,system:tile?'':system?.id ?? ''})}>{i18n.t(strings.atlas.insight.connect)}</button>
      <button className="btn" onClick={() => atlas.go({view:'systems',target:id,system:tile?'':system?.id ?? ''})}>{i18n.t(strings.atlas.insight.systems)}</button>
    </div>
    <section className="ins-group">
      <h3>{i18n.t(strings.atlas.insight.ideasAndDecisions)}</h3>
      {!subjects.length && <p>{i18n.t(strings.atlas.insight.noThoughtsAreLinkedHereYet)}</p>}
      {(root ? subjects.slice(0,5) : subjects).map(t => <Jump name={title(t)} key={t.thought.id} detail={stateOf(t)} onClick={() => atlas.open('knowledge',t.thought.id)}/>)}
    </section>
    {!root && <section className="ins-group">
      <h3>{i18n.t(strings.atlas.insight.implementationAndDependencies)}</h3>
      {!links.length && <p>{i18n.t(strings.atlas.insight.noConnectionsInThisWorld)}</p>}
      {links.map(l => <Jump key={l.id}
        name={(tile ? index.bySystem.get(l.system)?.name : index.tree.byId.get(l.target)?.name) ?? l.system}
        detail={[l.status,l.relation,l.rationale].join(' · ')}
        onClick={() => atlas.go({view:'connect',target:l.target,system:l.system})}/>)}
      {!tile && system && <>
        <p>{system.source}{system.revision && ' · '+system.revision}</p>
        <div className="ins-row">{system.dependencies.map(s => <button className="btn" key={s}
          onClick={() => atlas.open('knowledge','system:'+s)}>{index.bySystem.get(s)?.name ?? s}</button>)}</div>
      </>}
      {check && <Jump name="Contract and simulation" detail={['Prior simulation',check.prior,...check.issues].join(' · ')}
        onClick={() => atlas.open('contracts',id)}/>}
    </section>}
    {(tile || root) && <>
      <section className="ins-group">
        <h3>{i18n.t(strings.atlas.insight.economicsAndAlternatives)}</h3>
        <Jump name="Market and value" detail={atlas.measure(id,'tam').label+' · '+atlas.measure(id,'earn').label+' sales potential'}
          onClick={() => atlas.open('value',id)}/>
        <Jump name="Compare paths" onClick={() => atlas.open('routes',id)}/>
      </section>
      <section className="ins-group">
        <h3>{i18n.t(strings.atlas.insight.understandingOnTheMap)}</h3>
        {metrics.map(key => {
          const reading = atlas.measure(id,key)
          return <Jump key={key} name={insightLabels[key]+' · '+reading.label} detail={reading.detail}
            onClick={() => {atlas.setMetric(key); atlas.go({view:'plan',target:id})}}/>
        })}
      </section>
    </>}
  </div>
}

export function Knowledge({data}:{data:Understanding}) {
  const atlas = useAtlas()
  const {focus, target, system} = atlas
  const thread = data.threads.get(focus)
  const [filter,sort] = useState('All thoughts')
  const [query,search] = useState('')
  const [list,showList] = useState(false)
  const pane = useRef<HTMLElement>(null)
  const scroll = () => { if (pane.current) pane.current.scrollTop = 0 }
  function pick(id:string) {showList(false);atlas.open('knowledge',id);scroll()}
  const visible = useMemo(() => {
    const q = query.toLocaleLowerCase().trim()
    return [...data.threads.values()].filter(t => {
      if (q && !findPassage(t,q)) return false
      if (filter==='Unfiled') return unfiled(t.belief)
      if (filter==='Challenged') return challenged(t)
      if (filter==='Revisit') return !!t.reasons.length
      if (filter==='Open') return !settled(t)
      if (filter==='Decided') return settled(t)
      return true
    }).sort((a,b) => b.revision-a.revision)
  },[data,filter,query])
  const area = data.index.tree.byId.get(target)
  const context = focus || (atlas.view==='systems' && system ? 'system:'+system : area?.id ?? '')
  const overview = context === 'digest'
  return <Modal className="ins-modal ins-wide" wide title={i18n.t(strings.atlas.insight.understanding)} subtitle={atlas.world.name} onClose={() => atlas.close()}>
    <div className="ins-shell" data-list={list}>
      <section className="ins-list" aria-label={i18n.t(strings.atlas.insight.thoughts)}>
        <div className="ins-row">
          <button className="btn ins-plain" aria-pressed={overview} onClick={() => pick('digest')}>{i18n.t(strings.atlas.insight.whatChanged)}</button>
          <button className="btn primary push" onClick={() => atlas.open('capture')}><Plus size={14}/>{i18n.t(strings.atlas.insight.capture)}</button>
        </div>
        {area && <button className="ins-context" onClick={() => pick(area.id)}>{area.name}<ArrowUpRight size={16}/></button>}
        {system && atlas.view !== 'plan' && <button className="ins-context" onClick={() => pick('system:'+system)}>
          {data.index.bySystem.get(system)?.name ?? system}<ArrowUpRight size={16}/>
        </button>}
        <label className="ins-search">
          <Search size={16}/><input aria-label={i18n.t(strings.atlas.insight.searchThoughts)} type="search" placeholder={i18n.t(strings.atlas.insight.searchThoughts)} value={query} onChange={e => search(e.target.value)}/>
        </label>
        <div className="ins-row">
          <select aria-label={i18n.t(strings.atlas.insight.filterThoughts)} value={filter} onChange={e => sort(e.target.value)}>
            {['All thoughts','Unfiled','Open','Challenged','Revisit','Decided'].map(name => <option key={name}>{name}</option>)}
          </select>
          <small className="muted push">{visible.length}</small>
        </div>
        {data.unreadable > 0 && <p role="alert">{data.unreadable} {i18n.t(strings.atlas.insight.invalidRecordsInspectWorldHistory)}</p>}
        <div className="ins-queue">
          {visible.map(t => <button key={t.thought.id} aria-current={t===thread} onClick={() => pick(t.thought.id)}>
            <span><strong>{title(t)}</strong><small><span data-state={stateOf(t)}>{stateOf(t)}</span> · {t.thought.source}</small></span>
          </button>)}
          {!visible.length && <p>{data.threads.size ? 'No matching thoughts.' : 'Capture an idea, question or conversation to get started.'}</p>}
        </div>
        <button className="btn ins-mobile" onClick={() => showList(false)}><ChevronLeft size={16}/>{i18n.t(strings.atlas.insight.back)}</button>
      </section>
      <article ref={pane} className="ins-paper" key={focus}>
        <div className="ins-mobile ins-row">
          <button className="btn ins-plain" onClick={() => showList(true)}><List size={16}/>{i18n.t(strings.atlas.insight.thoughts2)} {data.threads.size}</button>
          <button className="btn ins-plain push" onClick={() => atlas.open('capture')}><Plus size={16}/>{i18n.t(strings.atlas.insight.capture)}</button>
        </div>
        {thread ? <ThreadView data={data} thread={thread} scroll={scroll}/> : overview ?
          <Digest data={data}/> : <Profile data={data} focus={context}/>}
      </article>
    </div>
  </Modal>
}
