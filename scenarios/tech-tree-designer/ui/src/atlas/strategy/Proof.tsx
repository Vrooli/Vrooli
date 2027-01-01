import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useState } from 'react'
import { useAtlas } from '../context'
import { ScopeContent } from '../systems/Scope'
import { contractFor, exportPacket, receiptFor, subject } from '../systems/evidence'
import { available } from '../systems/graph'
import { run } from '../systems/simulation'
import receipt from '../../../../formal/receipt.json'
import { Dialog } from './common'
import { exact, type Portfolio } from './model'
import { usePortfolio } from './usePortfolio'

const groups = [
  ['Shared budgets', 'Count one buyer budget once. An absent receipt blocks the complete paid share.', 'scopeOverlap, scopeIdempotent, paidWithinScope, missingSelected'],
  ['Build order', 'Complete all prerequisites before the dependent starts. A positive-duration cycle cannot fit a valid schedule. Scheduled work must finish within the horizon.', 'prerequisiteGate, unresolvedBlocks, directGate, pathOrder, cycleBlocked, withinHorizon'],
  ['Weekly contribution', 'A new release adds only the improvement over the strongest active offer in the same pool. Build costs count once, even in a loss.', 'forecastConserves, forecastBound, forecastIdempotent, netAfterCost'],
  ['Missing evidence', 'The same revision must pass normally and hold when evidence is missing. Expired evidence fails.', 'validationSound, validationNeedsGuard, staleCannotPass'],
]
function Rules({ test }: { test: () => void }) {
  return <>
    <section className="econ-proof-hero">
      <div className="eyebrow">{i18n.t(strings.atlas.strategy.lean)} {receipt.version.split(' ')[2]?.replace(',', '')} {i18n.t(strings.atlas.strategy.recordedRun)}</div>
      <h2>{receipt.rules.length} {i18n.t(strings.atlas.strategy.rulesChecked)}</h2>
      <div>{receipt.negativeChecks.length} {i18n.t(strings.atlas.strategy.falseClaimsRejected)} {receipt.mockCases} {i18n.t(strings.atlas.strategy.mockCasesReplayed)}</div>
    </section>
    <p>{i18n.t(strings.atlas.strategy.theRulesCoverConditionalArithmeticAndStateTransitions)}</p>
    {groups.map(([name, description, rules], i) => <details key={name}>
      <summary><b>0{i + 1}</b>{name}</summary><p>{description}</p><code>{rules}</code>
    </details>)}
    <p>{i18n.t(strings.atlas.strategy.theReceiptCoversTheOriginalLearningSystemsExample)}</p>
    <button className="btn primary" onClick={test}>{i18n.t(strings.atlas.strategy.tryACounterexample)}</button>
  </>
}

function Mock({ id, book }: { id: string; book: Portfolio }) {
  const atlas = useAtlas()
  const app = book.byId.get(id)
  const saved = contractFor(id, atlas.docs, book.byId)
  const latest = receiptFor(id, atlas.docs)
  const [guard, setGuard] = useState(saved.guard)
  const [changed, setChanged] = useState(false)
  const sketch = { ...saved, guard }
  const normal = run(sketch, 'normal')
  const missing = run(sketch, 'missing')
  if (!app) return <p>{i18n.t(strings.atlas.strategy.chooseAnActiveApplicationToRunTheMock)}</p>
  const prior = latest && latest.subject !== subject(atlas, book.byId, saved) ? 'Outdated' : latest?.result ?? 'None'
  const verdict = changed ? 'Stale · run both cases again on the new draft.' :
    normal.result !== 'Passed' ? 'Incomplete · check the sketch and its normal request.' :
      missing.result === 'Held' ? 'Both cases agree with the guard in this simulation.' :
        'Rejected · the normal run passed, but missing evidence allowed an unsafe transition.'
  return <>
    <div className="eyebrow">{i18n.t(strings.atlas.strategy.localSimulation)} {app.name}</div>
    <h3>{saved.rule}</h3>
    <p>{i18n.t(strings.atlas.strategy.latestSingleRun)} {prior}</p>
    <label className="econ-check"><input type="checkbox" checked={guard} onChange={e => setGuard(e.target.checked)} />{i18n.t(strings.atlas.strategy.requireEvidenceBeforeActing)}</label>
    <label className="econ-check"><input type="checkbox" checked={changed} onChange={e => setChanged(e.target.checked)} />{i18n.t(strings.atlas.strategy.changeTheDraftAfterTheRun)}</label>
    <div className="econ-pair" aria-live="polite">
      {[normal, missing].map((trial, i) => <div key={i}>
        <span>{i ? 'Evidence missing' : 'Normal request'}</span>
        <b data-result={trial.result}>{trial.result}</b>
      </div>)}
      <p>{verdict}</p>
    </div>
    <button className="btn primary" onClick={() => atlas.open('simulate', id)}>{i18n.t(strings.atlas.strategy.openAppSketch)}</button>
    <p>{i18n.t(strings.atlas.strategy.startsWithThe)} {saved.revision ? 'saved' : 'suggested'} {i18n.t(strings.atlas.strategy.guardRunsBothExamplesInMemoryWithoutChanging)}</p>
  </>
}

function Receipt() {
  const { observed, bound } = receipt
  const samples = [
    { name: 'Seat handoff', result: observed.seat },
    { name: 'Best at default inputs', result: observed.auto },
    { name: 'No calibration sales · keep path', result: observed.lowFixed },
    { name: 'No calibration sales · replan', result: observed.lowReplan },
  ]
  return <>
    <div className="eyebrow">{i18n.t(strings.atlas.strategy.learningSystemsInitialExample)}</div>
    <h3>{i18n.t(strings.atlas.strategy.fourPathsCheckedInIntegerCents)}</h3>
    <p>{i18n.t(strings.atlas.strategy.each52WeekResultUsesWeeklyRatesSupplied)}</p>
    {samples.map(({ name, result }) => <details key={name}>
      <summary>{name} · {exact(result.scoreCents / 100)}</summary>
      <p>{result.path.join(' → ')}</p>
      <code>{result.scoreCents} {i18n.t(strings.atlas.strategy.cents)} {result.occupiedMarketWeeks} {i18n.t(strings.atlas.strategy.marketWeeks)}</code>
    </details>)}
    <details><summary>{i18n.t(strings.atlas.strategy.rejectedClaims)}</summary><ul>{receipt.negativeChecks.map(k => <li key={k}>{k}</li>)}</ul></details>
    <p>{receipt.audited} {i18n.t(strings.atlas.strategy.declarationsAuditedForTheseRulesPathsAndExamples)}</p>
    <details open>
      <summary>{i18n.t(strings.atlas.strategy.wasTheDefaultPathOptimal)}</summary>
      <p>{i18n.t(strings.atlas.strategy.yesForTheSuppliedGraphLeanChecked)} {bound.states} {i18n.t(strings.atlas.strategy.statesAnd)} {bound.transitions} {i18n.t(strings.atlas.strategy.movesTheWinningPathMeetsTheUpperBound)} {exact(bound.optimumCents / 100)}{i18n.t(strings.atlas.strategy.loweringItByOneCentFailed)}</p>
      <p>{i18n.t(strings.atlas.strategy.theCertificateDependsOnTheChosenCandidatesSupplied)}</p>
      <button className="btn" onClick={() => exportPacket('atlas-optimality', { ...bound, version: receipt.version, sha256: receipt.sha256 })}>{i18n.t(strings.atlas.strategy.exportOptimalityReceipt)}</button>
    </details>
    <button className="btn primary" onClick={() => exportPacket('atlas-lean-receipt', receipt)}>{i18n.t(strings.atlas.strategy.exportLeanReceipt)}</button>
  </>
}

export function ProofPanel() {
  const { close, panel, focus, target, tiles } = useAtlas()
  const book = usePortfolio()
  const prefix = focus.startsWith('mock:') ? 'mock:' : focus.startsWith('scope:') ? 'scope:' : ''
  const selected = focus.slice(prefix.length) || target
  const active = book.byId.get(selected)?.kind === 'app' && available(book.byId, selected)
  const app = active ? selected : book.items[0]?.id ?? tiles.find(t => t.kind === 'app' && available(book.byId, t.id))?.id ?? ''
  const [tab, setTab] = useState(panel === 'contracts' || prefix === 'scope:' ? 'Scope' : prefix === 'mock:' ? 'Test a mock' : 'Rules')
  const pages = ['Rules', 'Test a mock', 'Receipt']
  if (active || tab === 'Scope') pages.push('Scope')
  return <Dialog title={i18n.t(strings.atlas.strategy.rulesEvidence)} onClose={close}>
    <div className="econ-tabs">
      {pages.map(t => <button key={t} aria-pressed={tab === t} onClick={() => setTab(t)}>{t}</button>)}
    </div>
    <div className="econ-proof">
      {tab === 'Rules' && <Rules test={() => setTab('Test a mock')} />}
      {tab === 'Test a mock' && <Mock id={app} book={book} />}
      {tab === 'Receipt' && <Receipt />}
      {tab === 'Scope' && (active ? <ScopeContent id={selected} /> : <p>{i18n.t(strings.atlas.strategy.chooseAnActiveApplicationToInspectItsScope)}</p>)}
    </div>
  </Dialog>
}
