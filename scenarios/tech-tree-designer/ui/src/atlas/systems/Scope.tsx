import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import {useAtlas} from '../context'
import {checkScope,exportPacket} from './evidence'
import {usePlan} from './usePlan'
import './simulation.css'

const remedy: Record<string,string> = {
  Missing:'Restore the missing prerequisite or revise its consumer.',
  Counterexample:'An unsafe action is possible. Inspect the failing case, correct the sketch and rerun the check.',
  Conflict:'Connect and Systems disagree about reuse. Reconcile the providers before estimating integration.',
  Retest:'The last run predates a change to this release or one of its prerequisites.',
  Recheck:'The provider revision has changed. Review the current evidence in Connect.',
  Blocked:'Correct the example request and field types before running this contract.',
  'Provider unavailable':'A proposed provider is missing from the inventory. Refresh or revise the dependency.',
  'No successful request':'The normal input could not complete. Check capacity and the example request.',
  'Mock only':'The sketches held on missing evidence. Ask the owners to test the integration end to end.',
}

export function ScopeContent({id}: {id: string}) {
  const atlas = useAtlas()
  const {open,go} = atlas
  const {index,name,supplier} = usePlan()
  const packet = checkScope(atlas,index,id)
  const {rows} = packet
  // A newly reproduced unsafe write takes priority over refreshing an older
  // receipt. Keep the rows themselves in prerequisite order.
  const first = rows.find(v => v.check === 'Missing') ?? rows.find(v => v.check === 'Counterexample') ??
    rows.find(v => v.issues.length > 0) ?? rows[rows.length-1]
  return <div className="sys-scope">
    <section className="econ-proof-hero">
      <div className="eyebrow">{packet.world} · {rows.length} {rows.length === 1 ? 'app' : 'apps'} {i18n.t(strings.atlas.systems.localCheck)}</div>
      <h2>{name(id)}</h2>
      {first && <div><b>{first.name}</b> · {packet.error ?? remedy[first.check]}</div>}
    </section>
    <p>{i18n.t(strings.atlas.systems.ownerChecksUnavailableEachSketchRunsIndependentlyWith)}</p>
    {rows.map((row,i) => <details key={row.id} open={row === first}>
      <summary>
        <b>{String(i+1).padStart(2,'0')}</b>{row.name}
        <span className={'push ' + (row.issues.length ? 'sys-warning' : '')}>{row.check}</span>
      </summary>
      {row.check === 'Missing' ? <>
        <p>{i18n.t(strings.atlas.systems.requiredAppMissingFromTheActiveShortlist)}</p>
        <button className="btn" onClick={() => open('plan-archive')}>{i18n.t(strings.atlas.systems.reviewArchive)}</button>
      </> : <>
        <p>{row.contract.rule}</p>
        <dl>
          <dt>{row.contract.revision ? `Saved guard · r${row.contract.revision}` : 'Example guard'}</dt>
          <dd>{row.traces.normal.result} / {row.traces.missing.result}</dd>
          <dt>{i18n.t(strings.atlas.systems.outage)}</dt><dd>{row.traces.outage.result}</dd>
          <dt>{i18n.t(strings.atlas.systems.lostReceiptDuplicate)}</dt><dd>{row.traces.lost.result} / {row.traces.duplicate.result}</dd>
          <dt>{i18n.t(strings.atlas.systems.systems)}</dt><dd>{row.providers.map(supplier).join(', ') || 'No candidates'}</dd>
          <dt>{i18n.t(strings.atlas.systems.connect)}</dt><dd>{row.decision ? [row.decision.relation,...row.decision.providers.map(supplier)].join(' · ') : 'No decision'}</dd>
          <dt>{i18n.t(strings.atlas.systems.lastRun)}</dt><dd>{row.prior}</dd>
        </dl>
        {row.issues.map(issue => <p key={issue} className="sys-warning">{remedy[issue]}</p>)}
        <div className="row">
          <button className="btn" onClick={() => open('proof','mock:' + row.id)}>{i18n.t(strings.atlas.systems.testGuard)}</button>
          <button className="btn" onClick={() => open('simulate',row.id)}>{i18n.t(strings.atlas.systems.editSketch)}</button>
          {index.get(row.id)?.parent === 'seat-handoff' && <button className="btn" onClick={() => open('assessment',row.id)}>{i18n.t(strings.atlas.systems.testAFieldChange)}</button>}
          <button className="btn" onClick={() => go({view:'connect',target:row.id,system:row.providers[0] ?? ''})}>{i18n.t(strings.atlas.systems.connect2)}</button>
          <button className="btn" onClick={() => go({target:row.id,panel:'proposals',focus:''})}>{i18n.t(strings.atlas.systems.changes)}</button>
        </div>
      </>}
    </details>)}
    <p>{i18n.t(strings.atlas.systems.unverifiedThisPrivateExportIncludesTheProposalTest)}</p>
    <button className="btn primary" onClick={() => exportPacket('atlas-check-' + id,packet)}>{i18n.t(strings.atlas.systems.exportCheck)}</button>
  </div>
}
