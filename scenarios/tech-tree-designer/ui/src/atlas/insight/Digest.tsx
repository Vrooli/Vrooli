import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useEffect, useMemo, useState } from 'react'
import { ArrowUpRight, Check, Pin } from 'lucide-react'
import { useAtlas } from '../context'
import type { Atlas, Document } from '../model'
import { isMarket, money, type Market } from '../strategy/model'
import { projectBoards, state } from './briefs'
import { affected } from './measures'
import { challenged, isRecord, title, unfiled, type Thread, type Understanding } from './records'

interface Notice {
  label:string; reason:string; panel:string; focus:string; pinned:boolean
}
interface Group {title:string; rows:Notice[]}

function readCursor(worldId:string) {
  try {
    const value = Number(localStorage.getItem('atlas.read.'+worldId))
    return Number.isSafeInteger(value) && value > 0 ? value : 1
  } catch {return 1}
}
function pinned(atlas:Atlas, data:Understanding, id:string) {
  return atlas.pinned.includes(id) || data.index.tree.path(id).some(t => atlas.pinned.includes(t.id))
}
function makeGroups(atlas: Atlas, data: Understanding, since: number, previous:Map<string,Market>) {
  const review: Notice[] = [], questions: Notice[] = [], changed: Notice[] = [], work: Notice[] = [], markets: Notice[] = []
  const {index,threads} = data
  const notice = (thread:Thread,reason:string): Notice => ({
    panel:'knowledge', focus:thread.thought.id, label:title(thread), reason,
    pinned:[...affected(index,thread)].some(id => pinned(atlas,data,id)),
  })
  for (const thread of [...threads.values()].sort((a,b) => b.revision-a.revision)) {
    if (thread.reasons.length) review.push(notice(thread,thread.reasons.join(' · ')))
    if (challenged(thread) && !thread.reasons.length && !thread.latest) {
      questions.push(notice(thread,thread.current.find(e => e.stance === 'Challenges')?.finding ?? 'Challenged'))
    }
    if (thread.revision <= since) continue
    const latest = [thread.evidence[0],thread.outcomes[0],thread.latest].find(item => item &&
      ['evidence','outcome','resolution'].some(k => index.docs.get(k + '/' + item.id)?.revision === thread.revision))
    changed.push(notice(thread,latest ? 'finding' in latest ? latest.finding : latest.choice :
      unfiled(thread.belief) ? 'Unfiled' : 'Capture or structure updated'))
  }
  for (const doc of index.docs.values()) {
    if ((doc.revision ?? 0) <= since) continue
    const {kind,id,data:value} = doc
    if (kind === 'market' && isMarket(value)) {
      const old = previous.get(id)
      const total = old && old.tam !== value.tam ? money(old.tam,true)+' → ' : ''
      const paid = old && old.paid !== value.paid ? money(old.paid,true)+' → ' : ''
      const targets = [...index.docs.values()].filter(d => ['market-link','release'].includes(d.kind) && isRecord(d.data) && d.data.pool === id)
      markets.push({label:value.name,reason:'Market size · '+total+money(value.tam,true)+
        ' · Receipts · '+paid+money(value.paid,true),panel:'value',focus:targets[0]?.id ?? '',
        pinned:targets.some(t => pinned(atlas,data,t.id))})
    } else if (kind === 'release' || kind === 'simulation' || kind === 'contract') {
      const simulation = kind === 'simulation' && isRecord(value) && typeof value.result === 'string' ? value.result : ''
      markets.push({label:index.tree.byId.get(id)?.name ?? id, reason: simulation ? 'Simulation · '+simulation :
        kind === 'release' ? 'Release assumptions changed' : 'Contract changed', panel:kind === 'release' ? 'value' : 'contracts',
        focus:id, pinned:pinned(atlas,data,id)})
    }
  }
  const {boards} = projectBoards(data,atlas.world)
  for (const board of boards) {
    const {plan} = board
    const visited = (index.docs.get('brief/'+plan.id)?.revision ?? 0) <= since
    const recent = board.tasks.some(t => t.history.some(e => (index.docs.get('brief-event/'+e.id)?.revision ?? 0) > since))
    if (visited && !recent && !board.stale) continue
    const selected = board.tasks.find(t => !!t.submission) ?? board.tasks.find(t => state(boards,board,t)==='Ready to claim')
    work.push({label:selected?.name ?? plan.label,reason:board.stale || (selected ? state(boards,board,selected) : 'Contributor record updated'),
      panel:'briefs',focus:selected ? plan.id+'@'+selected.id : plan.id, pinned:board.tasks.some(t => pinned(atlas,data,t.id))})
  }
  const groups: Group[] = [
    {title:'Decisions to reconsider',rows:review}, {title:'Challenged assumptions',rows:questions},
    {title:'Contributor work',rows:work}, {title:'What we learned',rows:changed},
    {title:'Opportunities and releases',rows:markets},
  ]
  return groups
}

async function priorMarkets(worldId:string, revision:number, signal: AbortSignal) {
  const {workspace} = await import('../client')
  const values = new Map<string,Market>()
  let cursor = ''
  do {
    const page = await workspace.loadWorld({worldId,revision,kind:'market',cursor,limit:250},{signal})
    for (const doc of page.documents) {
      const data: unknown = JSON.parse(doc.json)
      if (isMarket(data)) values.set(data.id,data)
    }
    cursor = page.nextCursor
  } while (cursor)
  return values
}
function usePrevious(worldId:string, docs:Document[], since:number) {
  const [previous,setPrevious] = useState(new Map<string,Market>())
  const [error,setError] = useState(false)
  useEffect(() => {
    if (!docs.some(d => d.kind === 'market' && (d.revision ?? 0)>since)) return
    const controller = new AbortController()
    setError(false)
    void priorMarkets(worldId,since,controller.signal).then(values => {
      if (!controller.signal.aborted) setPrevious(values)
    }).catch(() => {if (!controller.signal.aborted) setError(true)})
    return () => controller.abort()
  },[worldId,docs,since])
  return {previous,error}
}

export function Digest({data}:{data:Understanding}) {
  const atlas = useAtlas()
  const {world} = atlas
  const [since,setSince] = useState(() => Math.min(readCursor(world.id),world.revision))
  const [onlyPinned,selectPins] = useState(false)
  const {previous,error} = usePrevious(world.id,atlas.docs,since)
  const groups = useMemo(() => makeGroups(atlas,data,since,previous),[atlas,data,since,previous])
  const visible = groups.map(g => ({title:g.title,rows:g.rows.filter(row => !onlyPinned || row.pinned)}))
  function mark() {
    setSince(world.revision)
    try {localStorage.setItem('atlas.read.'+world.id,String(world.revision))}
    catch {atlas.notify('Read position could not be saved on this device.')}
  }
  return <div className="stack ins-section">
    <span className="eyebrow">{world.name} {i18n.t(strings.atlas.insight.sinceRevision)} {since}</span>
    <h1>{i18n.t(strings.atlas.insight.whatChanged)}</h1>
    <div className="ins-row">
      <button className="btn" onClick={mark} disabled={since >= world.revision}><Check size={16}/>{i18n.t(strings.atlas.insight.markAsRead)}</button>
      {!!atlas.pinned.length && <button className="btn" aria-pressed={onlyPinned} onClick={() => selectPins(!onlyPinned)}>
        <Pin size={14}/>{i18n.t(strings.atlas.insight.pinnedOnly)}</button>}
      <button className="btn ins-plain" onClick={() => atlas.open('history')}>{i18n.t(strings.atlas.insight.worldHistory)}</button>
    </div>
    {error && <p className="ins-warning" role="status">{i18n.t(strings.atlas.insight.earlierMarketFiguresCouldNotBeLoadedCurrent)}</p>}
    {!visible.some(g => g.rows.length) && <div className="ins-note">
      <h3>{onlyPinned ? 'No changes in pinned areas' : 'You’re caught up'}</h3>
      <p>{i18n.t(strings.atlas.insight.newObservationsReviewDatesAndChangesToWork)}</p>
      <button className="btn primary" onClick={() => atlas.open('capture')}>{i18n.t(strings.atlas.insight.captureAThought)}</button>
    </div>}
    {visible.map(group => group.rows.length > 0 && <section key={group.title} className="ins-group">
      <h3>{group.title}</h3>
      {group.rows.map((row,i) => <button className="ins-jump" key={i} onClick={() => atlas.open(row.panel,row.focus)}>
        <span><strong>{row.label}</strong><small>{row.reason}</small></span><ArrowUpRight size={16}/>
      </button>)}
    </section>)}
    <p className="ins-fine">{i18n.t(strings.atlas.insight.readPositionStaysOnThisDevicePendingDecisions)}</p>
  </div>
}
