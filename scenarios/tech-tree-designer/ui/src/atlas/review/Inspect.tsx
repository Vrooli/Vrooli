import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useQuery } from '@tanstack/react-query'
import { type Entry, type Proposal } from '@vrooli/proto-types/tech-tree-designer/v1/review/review_pb'
import { ArrowRight, Box, Download, GitBranch, Network } from 'lucide-react'
import { useMemo, useState } from 'react'

import { isAssignment, outdated, relations } from '../connect/decisions'
import { useAtlas } from '../context'
import { content, pinned } from './client'
import { Problem } from './controls'
import { compare } from './diff'

function json(text: string): unknown {
  try { return JSON.parse(text) } catch { return undefined }
}

function Mapping({ text }: { text: string }) {
  const { systems, go } = useAtlas()
  const decision = json(text)
  if (!isAssignment(decision)) return null
  const lookup = new Map(systems.map(item => [item.id, item]))
  const names = (items: string[]) => items.map(id => lookup.get(id)?.name ?? id).join(' + ')
  return <div className="rv-map stack">
    <div className="eyebrow">{relations[decision.relation][0]} · {decision.author}</div>
    <div className="rv-route">
      <div><GitBranch size={20}/>{decision.targetName}</div>
      <ArrowRight size={16}/>
      <div><Box size={20}/>{names(decision.providers) || 'New build'}</div>
    </div>
    {decision.successors.length > 0 && <div>{i18n.t(strings.atlas.review.successor)} {names(decision.successors)}</div>}
    <div>{decision.rationale}</div>
    {outdated(decision,lookup) && <div className="rv-warn">{i18n.t(strings.atlas.review.providerEvidenceHasChangedCheckTheCurrentSystems)}</div>}
    <button type="button" className="rv-back" onClick={() => go({view:'connect',target:decision.target})}>
      <Network size={16}/>{i18n.t(strings.atlas.review.viewConnections)}<ArrowRight size={15}/>
    </button>
  </div>
}

function TextChanges({ before, after, path }: { before: string; after: string; path: string }) {
  const [mode, setMode] = useState('Changes')
  const [count, setCount] = useState(180)
  const graph = path.startsWith('atlas/')
  const rows = useMemo(() => {
    if (before.length + after.length > 512 * 1024 || (before + after).split('\n', 20001).length > 20000) return null
    const format = (text:string) => graph && text ? JSON.stringify(json(text),null,2) : text
    return compare(format(before), format(after))
  }, [after, before, graph])
  const current = rows || mode !== 'Changes' ? mode : 'Proposed'
  const raw = current === 'Base' ? before : after
  const [start, setStart] = useState(0)
  function download() {
    const link = document.createElement('a')
    link.href = URL.createObjectURL(new Blob([raw],{ type:'text/plain' }))
    link.download = (path.split('/').pop() ?? 'proposal') + (graph ? '.json' : '')
    link.click()
    setTimeout(() => URL.revokeObjectURL(link.href), 1000)
  }
  return <div className="rv-changes">
    <div className="row">
      {(rows ? ['Changes','Base','Proposed'] : ['Base','Proposed']).map(label =>
        <button key={label} aria-pressed={label === current} onClick={() => {setMode(label);setStart(0)}}>{label}</button>)}
      {current !== 'Changes' && raw && <button className="icon-btn push" type="button" onClick={download} aria-label={i18n.t(strings.atlas.review.downloadExactText)}><Download size={16}/></button>}
    </div>
    {current === 'Changes' && rows
      ? <><pre>{rows.slice(0,count).map((line,i) =>
        <span key={i} data-change={line.mark}>{line.mark} {line.text}{'\n'}</span>)}</pre>
        {rows.length > count && <button type="button" className="rv-back" onClick={() => setCount(count+180)}>{i18n.t(strings.atlas.review.showMoreLines)} {rows.length - count} {i18n.t(strings.atlas.review.left)}</button>}</>
      : <>{!rows && <small>{i18n.t(strings.atlas.review.largeTextInspectEachVersionSeparately)}</small>}
        <pre>{raw ? raw.slice(start,start+64000) : 'No content'}</pre>
        {raw.length > 64000 && <div className="row">
          <button className="btn" disabled={!start} onClick={() => setStart(start-64000)}>{i18n.t(strings.atlas.review.previous)}</button>
          <button className="btn" disabled={start+64000>=raw.length} onClick={() => setStart(start+64000)}>{i18n.t(strings.atlas.review.next)}</button>
        </div>}</>}
  </div>
}

export function Inspect({ proposal, entry }: { proposal: Proposal; entry: Entry }) {
  const detail = useQuery({
    queryKey: ['proposal-entry', pinned(proposal.summary), entry.path],
    queryFn: ({ signal }) => Promise.all([content(entry.path,proposal,true,signal), content(entry.path,proposal,false,signal)]),
    retry: false, gcTime: 0,
  })
  return <div className="rv-inspection stack">
    <div className="row rv-wrap">
      <strong>{entry.owner}</strong><span className="muted">{entry.kind} · {entry.operation}</span>
      <small className="push">{entry.baseSize.toLocaleString()} → {entry.size.toLocaleString()} {i18n.t(strings.atlas.review.bytes)}</small>
    </div>
    {entry.requires.length>0 && <small>{i18n.t(strings.atlas.review.requires)} {entry.requires.join(', ')}</small>}
    {entry.findings.map((f,i) => <div className={f.severity === 'error' ? 'rv-error' : 'rv-warn'} key={i}>{f.message}</div>)}
    {detail.isPending && <div role="status">{i18n.t(strings.atlas.review.readingPinnedText)}</div>}
    <Problem error={detail.error} retry={() => {void detail.refetch()}}/>
    {detail.data && <>
      {entry.kind === 'decision' && <Mapping text={detail.data[1].text}/>}
      <TextChanges before={detail.data[0].text} after={detail.data[1].text} path={entry.path}/>
      <details><summary>{i18n.t(strings.atlas.review.contentIdentities)}</summary>
        <p>{i18n.t(strings.atlas.review.base)} {entry.baseMode || 'Expected absent'}</p>
        <code>{entry.baseDigest}</code>
        <p>{i18n.t(strings.atlas.review.proposedSHA256)}</p><code>{entry.digest || 'Removal'}</code>
      </details>
    </>}
  </div>
}
