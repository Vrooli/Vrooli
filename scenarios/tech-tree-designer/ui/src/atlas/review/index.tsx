import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useInfiniteQuery, useIsMutating, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApplicationAction, type Proposal } from '@vrooli/proto-types/tech-tree-designer/v1/review/review_pb'
import { ArrowRight, Check, CheckCircle2, ChevronLeft, ChevronRight, Copy, FileCode2, FilePlus2, GitPullRequest, ListChecks, Network, Pencil, Plus, RefreshCw, ShieldCheck } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'

import { useAtlas } from '../context'
import { uid } from '../model'
import { Modal } from '../shared'
import { Contracts } from './Contracts'
import { Editor } from './Editor'
import { Inspect } from './Inspect'
import { pinned, reference, reviews } from './client'
import { Back, EntryLabel, Problem } from './controls'
import './review.css'

export function ReviewPanel() {
  const { panel, focus, world } = useAtlas()
  if (panel !== 'proposals') return null
  if (focus === 'contracts' || focus.startsWith('contracts/')) return <Contracts key={focus}/>
  if (focus === 'new') return <Editor key={world.id}/>
  if (focus) return <Detail key={focus + world.id}/>
  return <Directory/>
}

function Directory() {
  const { world, go, close } = useAtlas()
  const feed = useInfiniteQuery({
    queryKey: ['proposals',world.id], initialPageParam: '',
    queryFn: ({pageParam,signal}) => reviews.listProposals({ worldId:world.id,cursor:pageParam }, {signal}),
    getNextPageParam: page => page.nextCursor || undefined, retry:false, gcTime:0,
  })
  const rows = feed.data?.pages.flatMap(page => page.proposals) ?? []
  return <Modal title={i18n.t(strings.atlas.review.designProposals)} subtitle={world.name} onClose={close} className="rv-modal" wide>
    <div className="rv-columns rv-directory">
      <div className="rv-start stack">
        <div className="eyebrow">{i18n.t(strings.atlas.review.newWork)}</div>
        <button className="btn primary" onClick={() => go({panel:'proposals',focus:'new'})}><Plus size={17}/>{i18n.t(strings.atlas.review.newProposal)}</button>
        <button className="btn" onClick={() => go({panel:'proposals',focus:'contracts'})}><FileCode2 size={17}/>{i18n.t(strings.atlas.review.plannedContracts)}</button>
        <button className="btn" onClick={() => go({view:'connect'})}><Network size={17}/>{i18n.t(strings.atlas.review.reviewProviders)}</button>
        <p>{i18n.t(strings.atlas.review.pinChangesToThisWorldOrDraftFiles)}</p>
      </div>
      <div className="rv-queue">
        <div className="row"><h3>{i18n.t(strings.atlas.review.reviewQueue)}</h3>
          <button className="icon-btn push" aria-label={i18n.t(strings.atlas.review.reloadProposals)} onClick={() => {void feed.refetch()}}><RefreshCw size={16}/></button>
        </div>
        {feed.isPending && <p role="status">{i18n.t(strings.atlas.review.loadingProposals)}</p>}
        <Problem error={feed.error} retry={() => {void feed.refetch()}}/>
        {feed.data && !rows.length && <div className="rv-empty stack">
          <svg viewBox="0 0 270 86" aria-hidden="true">
            <path d="M46 22h34c52 0 36 42 82 42h54M46 64h36c39 0 46-42 80-42h54" fill="none" stroke="var(--good)" strokeWidth="1.7"/>
            <path d="M46 42h124c23 0 20 22 46 22" fill="none" stroke="var(--accent)" strokeWidth="1.7" strokeDasharray="5 4"/>
            {[22,42,64].map(y => <rect key={y} x="18" y={y-7} width="36" height="14" rx="4" fill="var(--soft)" stroke="var(--muted)"/>)}
            <rect x="211" y="10" width="40" height="24" rx="6" fill="var(--soft)" stroke="var(--good)"/>
            <rect x="211" y="52" width="40" height="24" rx="6" fill="var(--tint)" stroke="var(--accent)"/>
          </svg>
          <h3>{i18n.t(strings.atlas.review.noProposalsYet)}</h3>
          <p>{i18n.t(strings.atlas.review.startWithAProviderDecisionInConnectOr)}</p>
        </div>}
        {rows.map(row => <button className="rv-queue-item" key={row.id} onClick={() => go({panel:'proposals',focus:pinned(row)})}>
          <GitPullRequest size={18}/>
          <span><strong>{row.title}</strong><small>{i18n.t(strings.atlas.review.revision)} {row.revision} · {row.entryCount} {row.entryCount === 1 ? 'change' : 'changes'} · {new Date(row.createdAt).toLocaleDateString()}</small></span>
          <span className="rv-state" data-state={row.state}>{row.state}</span><ChevronRight size={16}/>
        </button>)}
        {feed.hasNextPage && <button className="btn" onClick={() => {void feed.fetchNextPage()}}>{i18n.t(strings.atlas.review.moreProposals)}</button>}
      </div>
    </div>
  </Modal>
}

function Detail() {
  const { world, focus, close } = useAtlas()
  const [edit, setEdit] = useState(false)
  const changing = useIsMutating({mutationKey:['proposal-action',focus]})>0
  const detail = useQuery({
    refetchInterval: changing ? 1250 : false,
    queryKey: ['proposal',focus],
    queryFn: ({signal}) => reviews.getProposal(reference(focus),{signal}),
    gcTime:0, retry:false,
  })
  const proposal = detail.data
  if (!proposal?.summary) return <Modal title={i18n.t(strings.atlas.review.designProposals)} onClose={close} className="rv-modal">
    <Back/>
    <Problem error={detail.error} retry={() => {void detail.refetch()}}/>
    {detail.isPending && <p role="status">{i18n.t(strings.atlas.review.readingProposal)}</p>}
  </Modal>
  if (proposal.summary.worldId !== world.id) return <SwitchWorld id={proposal.summary.worldId}/>
  if (edit) return <Editor proposal={proposal} cancel={() => setEdit(false)}/>
  return <Modal title={proposal.summary.title} subtitle={world.name + ' · Revision ' + String(proposal.summary.revision)}
    onClose={close} className="rv-modal" wide>
    <ReviewBody proposal={proposal} edit={() => setEdit(true)}/>
  </Modal>

}

function SwitchWorld({id}:{id:string}) {
  const {go,close,focus,worlds} = useAtlas()
  return <Modal title={i18n.t(strings.atlas.review.differentWorld)} onClose={close}>
    <p>{i18n.t(strings.atlas.review.thisProposalBelongsTo)} {worlds.find(w => w.id===id)?.name ?? id}{i18n.t(strings.atlas.review.switchWorldsToInspectItInContext)}</p>
    <button className="btn primary" onClick={() => go({world:id,panel:'proposals',focus})}>{i18n.t(strings.atlas.review.switchWorld)}</button>
  </Modal>
}

function ReviewBody({ proposal, edit }: { proposal: Proposal; edit:()=>void }) {
  const { focus, go, world, refresh, notify } = useAtlas()
  const cache = useQueryClient()
  const info = proposal.summary
  const selection = proposal.selection
  const [chosen, setChosen] = useState(proposal.entries.map(e => e.path))
  const [active, setActive] = useState(proposal.entries.find(e=>e.kind==='decision')?.path ?? proposal.entries[0]?.path)
  const [note, setNote] = useState('')
  const [confirm, setConfirm] = useState(false)
  const [ending, setEnding] = useState(false)
  const [grantRef, setGrantRef] = useState('')
  const confirmation = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (confirm || ending) confirmation.current?.scrollIntoView({block:'nearest'})
  },[confirm,ending])
  const key = pinned(info)
  const paths = selection?.paths ?? chosen
  const entries = proposal.entries.filter(e => paths.includes(e.path))
  const activeEntry = proposal.entries.find(e => e.path === active)
  const authored = entries.length>0 && entries.every(e => e.owner === 'Atlas')
  const hasAuthored = entries.some(e => e.owner === 'Atlas')
  const reviewOnly = entries.find(e=>e.findings.some(f=>f.code==='review_only'))
  const missing = [...new Set(entries.flatMap(entry=>entry.requires).filter(name=>!paths.includes(name)))]
  const errors = entries.some(e => e.findings.some(f => f.severity === 'error'))
  const mutation = useMutation({
    mutationKey:['proposal-action',focus],
    mutationFn: (action: 'review' | ApplicationAction) => {
      const req = {requestId:uid(), ...reference(key)}
      if (action === 'review') return reviews.reviewSelection({...req, paths, note, manifestDigest:info?.manifestDigest})
      return reviews.applySelection({...req, action, selectionDigest:selection?.digest, grantRef:action===ApplicationAction.DISPATCH ? grantRef.trim() || 'owner@'+(selection?.digest ?? '') : ''})
    },
    onSuccess: async (result) => {
      await cache.cancelQueries({queryKey:['proposal',focus]})
      cache.setQueryData(['proposal',focus],result)
      setConfirm(false)
      setEnding(false)
      if (result.summary?.state==='applied' && hasAuthored) await refresh()
    },
    onError: () => { void cache.invalidateQueries({queryKey:['proposal',focus]}) },
  })
  if (!info) return null
  const past = info.revision !== proposal.headRevision
  const stale = world.revision !== info.worldRevision
  const done = info.state === 'applied' || info.state === 'cancelled'
  const pending = info.state === 'recovering'
  const move = (revision:number) => go({panel:'proposals',focus:info.id+'@'+String(revision)})
  const action = (kind:ApplicationAction) => mutation.mutate(kind)
  const busy = mutation.isPending
  function copy() {
    void Promise.resolve().then(() => navigator.clipboard.writeText(window.location.href))
      .then(() => notify('Proposal link copied.')).catch(() => notify('Copy the link from the address bar.'))
  }
  return <div className="rv-review" aria-busy={busy}>
    <div className="row rv-nav">
      <Back/>
      <span className="rv-state" data-state={info.state}>{info.state}</span>
      <div className="row push">
        {proposal.headRevision > 1 && <>
          <button className="icon-btn" disabled={!proposal.parentRevision} aria-label={i18n.t(strings.atlas.review.previousRevision)} onClick={() => move(proposal.parentRevision)}><ChevronLeft size={16}/></button>
          <span>{info.revision} / {proposal.headRevision}</span>
          <button className="icon-btn" disabled={!past} aria-label={i18n.t(strings.atlas.review.nextRevision)} onClick={() => move(info.revision+1)}><ChevronRight size={16}/></button>
        </>}
        <button type="button" className="icon-btn" aria-label={i18n.t(strings.atlas.review.copyProposalLink)} onClick={copy}><Copy size={16}/></button>
      </div>
    </div>
    <div className="rv-columns">
      <div className="rv-selections stack">
        {proposal.rationale && <p>{proposal.rationale}</p>}
        {proposal.acceptance && <div><div className="eyebrow">{i18n.t(strings.atlas.review.acceptanceCheck)}</div>{proposal.acceptance}</div>}
        <div className="eyebrow">{i18n.t(strings.atlas.review.changes)} {paths.length} {i18n.t(strings.atlas.review.of)} {proposal.entries.length} {i18n.t(strings.atlas.review.selected)}</div>
        <div className="rv-list">
          {proposal.entries.map(entry => {
            const receipt = proposal.receipts.find(r => r.path === entry.path)
            const checked = paths.includes(entry.path)
            const isError = entry.findings.some(f => f.severity==='error')
            return <div key={entry.path} className="rv-choice" data-active={active === entry.path}>
              {!selection && !past && entry.owner !== 'Atlas' && <label>
                <input type="checkbox" checked={checked} aria-label={'Select '+entry.path}
                  onChange={e => setChosen(e.target.checked ? [...chosen,entry.path] : chosen.filter(p => p!==entry.path))}/>
              </label>}
              <button onClick={() => setActive(entry.path)} aria-pressed={active===entry.path}>
                <EntryLabel path={entry.path}/>
                <span className={isError?'rv-error':'muted'}>{receipt?.state ?? (isError ? 'Invalid' : checked ? entry.operation : 'Excluded')}</span>
              </button>
            </div>
          })}
        </div>
        {hasAuthored && <small>{i18n.t(strings.atlas.review.changesToAPlanAreReviewedTogether)}</small>}
        <details><summary>{i18n.t(strings.atlas.review.revisionReferences)}</summary>
          <div className="stack">
            <span>{proposal.repository} · {proposal.author} · {new Date(info.createdAt).toLocaleString()}</span>
            <span>{i18n.t(strings.atlas.review.worldRevision)} {info.worldRevision} · {proposal.planRef || 'No linked plan'}</span>
            <code>{key}</code>
            <span>{i18n.t(strings.atlas.review.manifestSHA256)}</span><code>{info.manifestDigest}</code>
            {selection && <><span>{i18n.t(strings.atlas.review.selection)} {selection.reviewer} · {new Date(selection.reviewedAt).toLocaleString()}</span><code>{selection.digest}</code></>}
          </div>
        </details>
      </div>
      {activeEntry && <Inspect key={activeEntry.path} proposal={proposal} entry={activeEntry}/>}
    </div>
    <div className="rv-decision stack">
      {proposal.limitations.map(f => <div className="rv-warn" key={f.code}>{f.message}</div>)}
      {hasAuthored && !done && <div className="row"><ShieldCheck size={18}/>{i18n.t(strings.atlas.review.acceptanceRecordsADesignChoiceIn)} {world.name}{i18n.t(strings.atlas.review.verifyProviderBehaviorSeparately)}</div>}
      {past && <div className="rv-warn">{i18n.t(strings.atlas.review.youAreViewingAnEarlierRevisionOpenThe)}</div>}
      {hasAuthored && stale && !done && !past && <div className="rv-warn">{i18n.t(strings.atlas.review.theWorldAdvancedFromRevision)} {info.worldRevision} {i18n.t(strings.atlas.review.to)} {world.revision}{i18n.t(strings.atlas.review.amendAgainstTheCurrentPlanBeforeAccepting)}</div>}
      {missing.length>0 && <div className="rv-warn">{i18n.t(strings.atlas.review.requires)} {missing.join(', ')}</div>}
      {selection && reviewOnly && !done && <div className="rv-warn">{reviewOnly.path} · {reviewOnly.findings.find(f=>f.code==='review_only')?.message}</div>}
      {errors && <div className="rv-error">{i18n.t(strings.atlas.review.fixOrExcludeTheInvalidEntriesBeforeReview)}</div>}
      {!selection && !past && <label className="field">{i18n.t(strings.atlas.review.reviewNote)}<input value={note} onChange={e => setNote(e.target.value)} placeholder={i18n.t(strings.atlas.review.tradeoffsRisksOrEvidenceStillNeeded)}/>
      </label>}
      {selection?.note && <div>{i18n.t(strings.atlas.review.reviewNote2)} {selection.note}</div>}
      {proposal.receipts.length > 0 && <details open={pending || !done}>
        <summary>{i18n.t(strings.atlas.review.ownerReceipts)} {proposal.receipts.filter(r => r.state==='applied').length} {i18n.t(strings.atlas.review.of)} {proposal.receipts.length} {i18n.t(strings.atlas.review.applied)}</summary>
        {proposal.receipts.map(r => <div className="rv-receipt" key={r.path}>
          <strong>{r.state} · {r.path}</strong>
          <span>{r.detail}</span>
          <code>{r.receiptRef || r.operationId}</code>
        </div>)}
      </details>}
      {info.state==='applied' && <div className="row rv-good"><CheckCircle2 size={18}/>{authored?'Saved in this plan.':'Selected changes applied. Recheck the source to verify behavior.'}</div>}
      {confirm && <div ref={confirmation} className="stack rv-confirm">
        <strong>{i18n.t(strings.atlas.review.publish)} {i18n.t(strings.atlas.review.selectedFilesToVrooli)}</strong>
        <p>{i18n.t(strings.atlas.review.thisChangesTheRepositoryProtocolChangesAlsoRun)}</p>
        <label className="field">{i18n.t(strings.atlas.review.operationGrantReference)}<input placeholder={i18n.t(strings.atlas.review.verifiedOwnerOrScopedOperationGrant)} value={grantRef} onChange={e => setGrantRef(e.target.value)}/>
        </label>
      </div>}
      {ending && <div ref={confirmation} className="rv-warn rv-confirm">{i18n.t(strings.atlas.review.closeThisReviewEarlierChangesAndReceiptsWill)}</div>}
      <Problem error={mutation.error}/>
    </div>
    <div className="row rv-actions">
      {!past && !pending && !confirm && !ending && <button className="btn" disabled={busy} onClick={edit}><Pencil size={16}/>{i18n.t(strings.atlas.review.amend)}</button>}
      {selection && !pending && !done && !past && !confirm && !ending && <button className="btn" disabled={busy} onClick={() => setEnding(true)}>{i18n.t(strings.atlas.review.decline)}</button>}
      <span className="push"/>
      {ending || confirm ? <>
        <button className="btn" disabled={busy} onClick={() => { mutation.reset();setConfirm(false);setEnding(false) }}>{i18n.t(strings.atlas.review.back)}</button>
        <button className="btn primary" disabled={busy || (confirm && hasAuthored && stale)}
          onClick={() => action(ending ? ApplicationAction.CANCEL : ApplicationAction.DISPATCH)}>{ending?'Close review':'Publish selected files'}</button>
      </> : past ? <button className="btn primary" onClick={() => move(proposal.headRevision)}>{i18n.t(strings.atlas.review.latestRevision)}</button>
        : pending ? <button className="btn primary" disabled={busy} onClick={() => action(ApplicationAction.RECONCILE)}>{i18n.t(strings.atlas.review.reconcileReceipts)}</button>
        : done ? <button className="btn primary" onClick={() => go(authored ? {view:'connect'} : {panel:'proposals'})}>{authored?'View connections':'All proposals'}<ArrowRight size={16}/></button>
        : !selection ? <button className="btn primary" disabled={busy || errors || paths.length===0 || missing.length>0 || (hasAuthored && stale)} onClick={() => mutation.mutate('review')}><ListChecks size={16}/>{i18n.t(strings.atlas.review.reviewSelection)}</button>
        : authored ? <button className="btn primary" disabled={busy || stale} onClick={() => action(ApplicationAction.ACCEPT_MAPPING)}><Check size={16}/>{i18n.t(strings.atlas.review.acceptProposal)}</button>
        : <button className="btn primary" disabled={busy || !!reviewOnly || (hasAuthored && stale)} onClick={() => setConfirm(true)}><FilePlus2 size={16}/>{i18n.t(strings.atlas.review.prepareApplication)}</button>}
    </div>
  </div>
}
