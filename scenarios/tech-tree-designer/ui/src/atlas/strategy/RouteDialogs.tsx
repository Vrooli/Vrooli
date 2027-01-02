import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { ChartNoAxesCombined, FileCheck2, MapPin, Network, ScanLine, SlidersHorizontal } from 'lucide-react'
import { useAtlas } from '../context'
import { uid } from '../model'
import { blankBelief, record, type Thought } from '../insight/records'
import { exportPacket } from '../systems/evidence'
import { Action, Dialog, Readings } from './common'
import { curves, exact, money, percent, type Offer, type Portfolio, type Settings } from './model'
import { capture, currentComparison, missing, objective, routeName, saveSnapshot, signature, type Saved } from './snapshot'
import { annual, reserve, solve, type Comparison, type Step } from './solver'

interface StepProps {
  step: Step
  index: number
  settings: Settings
  book: Portfolio
  onEdit: () => void
  onSubstitute: () => void
  onClose: () => void
}
export function StepDialog({ step, index, settings, book, onEdit, onSubstitute, onClose }: StepProps) {
  const { go, open } = useAtlas()
  const net = settings.goal === 'net'
  return <Dialog title={step.name} onClose={onClose}>
    <p>{i18n.t(strings.atlas.strategy.release)} {index + 1} {i18n.t(strings.atlas.strategy.weeks4)} {step.begin}–{step.finish} · {step.deps.length ?
      'Needs ' + step.deps.map(id => book.byId.get(id)?.name).join(', ') : 'Can start independently'}</p>
    <Readings rows={[
      ['Market', step.market || 'Unpriced'],
      ['Annual sales now', step.pool ? money(annual(step, 0, settings), true) : '—'],
      ['Still available at launch', percent(reserve(step, step.finish, settings) * 100)],
      ['Annual sales at launch', step.pool ? money(annual(step, step.finish, settings), true) : '—'],
      ['Weeks available', settings.horizon - step.finish],
      [net ? 'Additional contribution' : 'Additional sales', exact(step.delta / 100)],
      ['Build cost', money(step.cost, true)],
      [net ? 'After build costs' : 'Gross objective', exact(step.gain / 100)],
    ]} />
    <p>{i18n.t(strings.atlas.strategy.eachWeekAfterLaunchOnlyTheImprovementOver)}{net ? ` Contribution uses a ${step.margin}% margin.` : ' Costs constrain the budget only.'}
      {!step.pool ? ' Unpriced. Direct sales use $0.' : missing(step) ?
        settings.ignore ? ' Unreported market sales excluded.' : ' Market receipts assumed $0.' : ''}
    </p>
    <Action icon={SlidersHorizontal} onClick={onEdit}>{i18n.t(strings.atlas.strategy.editAssumptions)}</Action>
    <Action icon={ScanLine} onClick={onSubstitute}>{i18n.t(strings.atlas.strategy.compareSubstitutes)}</Action>
    <Action icon={Network} onClick={() => go({ view: 'systems', target: step.id })}>{i18n.t(strings.atlas.strategy.openDependencies)}</Action>
    <Action icon={FileCheck2} onClick={() => open('proof', step.id)}>{i18n.t(strings.atlas.strategy.rulesEvidence)}</Action>
    <Action icon={MapPin} onClick={() => go({ view: 'plan', target: step.id })}>{i18n.t(strings.atlas.strategy.showOnMap)}</Action>
  </Dialog>
}

interface MissingProps {
  items: Offer[]
  all: Offer[]
  lost: string[]
  settings: Settings
  onToggle: () => void
  onClose: () => void
}
export function MissingDialog({ items, all, lost, settings, onToggle, onClose }: MissingProps) {
  const { commit, busy, open, world } = useAtlas()
  const optimistic = { ...settings, ignore: false }
  const upper = solve(items, optimistic).best
  const excluded = { ...settings, ignore: true }
  const same = solve(items, excluded, upper?.ids).best
  const adapted = solve(items, excluded).best
  const affected = items.filter(missing)
  const unknown = new Set(affected.map(a => a.pool))
  function investigate() {
    if (!upper || !same || !adapted) return
    const saved = saveSnapshot(uid(), world, all, optimistic, upper, lost)
    const markets = [...new Set(affected.map(a => a.market))].join(', ')
    const question = 'How much spending is still available in ' + markets + '?'
    const review = 'Obtain dated receipts from the budget owner. Reconcile shared spending across all offers before updating the estimates.'
    const replay = 'Repeat the comparison using the same settings and describe any change in launch order or value.'
    const gap = exact((adapted.score - same.score) / 100)
    const thought: Thought = {
      id: uid(), at: saved.at, source: 'Text', by: 'Compare paths', comparisonId: saved.id,
      reference: `${world.name} · revision ${world.revision} · comparison ${saved.id}`,
      body: question + ` Over ${settings.horizon} weeks, assuming no prior receipts gives ` +
        exact(upper.score / 100) + ' in ' + objective(settings).toLowerCase() +
        '. If those markets yield no sales, the original order gives ' + exact(same.score / 100) +
        ' and replanning gives ' + exact(adapted.score / 100) + '. The conditional difference is ' + gap + '.',
      checks: [review, replay],
    }
    const belief = {
      ...blankBelief(thought.id), at: saved.at, targets: affected.map(a => a.id),
      structure: { unknown: question, investigation: review, trigger: replay, alternative: routeName(adapted) },
    }
    void commit('Investigate missing receipts', [
      record('comparison', saved), record('thought', thought), record('belief', belief),
    ]).then(() => open('knowledge', thought.id)).catch(() => undefined)
  }
  return <Dialog title={i18n.t(strings.atlas.strategy.whatDependsOnMissingEvidence)} onClose={onClose}>
    <p>{i18n.t(strings.atlas.strategy.unreportedReceiptsLeaveAvailableSpendingUnknownTheUpper)}</p>
    <div className="eyebrow">{i18n.t(strings.atlas.strategy.unreportedMarkets)}</div>
    {[...unknown].map(pool => {
      const offers = items.filter(a => a.pool === pool)
      return <p key={pool}>{offers[0]?.market} · {offers.map(a => a.name).join(', ')}</p>
    })}
    {upper && same && adapted ? <>
      <Readings rows={[
        ['Upper case', exact(upper.score / 100)],
        ['No sales · same sequence', exact(same.score / 100)],
        ['No sales · replan', exact(adapted.score / 100)],
      ]} />
      <p>{i18n.t(strings.atlas.strategy.replanningRecovers)} <b>{exact((adapted.score - same.score) / 100)}</b> {i18n.t(strings.atlas.strategy.in)} {objective(settings).toLowerCase()}.</p>
      <p>{routeName(adapted)}</p>
      <div className="econ-actions">
        <button className="btn primary" onClick={onToggle}>{settings.ignore ? 'Use upper case' : 'Exclude missing sales'}</button>
        <button className="btn" disabled={busy} onClick={investigate}>
          {i18n.t(strings.atlas.strategy.saveComparison)} + {i18n.t(strings.atlas.insight.investigate)}
        </button>
      </div>
    </> : <p>{i18n.t(strings.atlas.strategy.noFeasiblePathUnderTheCurrentRestrictions)}</p>}
  </Dialog>
}

export function HistoryDialog({ saved, book, onReplay, onClose }: {
  saved: Saved[]; book: Portfolio; onReplay: (s: Saved) => void; onClose: () => void
}) {
  const { open, world, docs } = useAtlas()
  const basis = signature(book.items)
  const rejected = docs.filter(d => d.kind === 'comparison').length - saved.length
  return <Dialog title={i18n.t(strings.atlas.strategy.savedPaths)} onClose={onClose}>
    <p>{i18n.t(strings.atlas.strategy.recalculateWithCurrentEstimatesOrExportTheOriginal)}</p>
    {rejected > 0 && <p role="alert">{rejected === 1 ? 'One comparison could not be verified.' :
      `${rejected} comparisons could not be verified.`}{' '}
      <button className="econ-link" onClick={() => open('history')}>{i18n.t(strings.atlas.insight.worldHistory)}</button>
    </p>}
    {!saved.length && !rejected && <p>{i18n.t(strings.atlas.strategy.noSavedComparisonsInThisWorld)}</p>}
    {saved.map(entry => {
      const same = !book.errors.length && currentComparison(entry, world, basis)
      const s = entry.settings
      return <section className="econ-record" key={entry.id}>
        <div className="eyebrow">{new Date(entry.at).toLocaleDateString()} · {same ? 'Current inputs' :
          entry.world !== world.id ? 'Another world' : entry.revision > world.revision ? 'Later revision' : 'Inputs changed'}</div>
        <h3>{exact(entry.score / 100)} · {objective(s)}</h3>
        <p>{s.horizon} {i18n.t(strings.atlas.strategy.weeks)} {money(s.budget)} {i18n.t(strings.atlas.strategy.cap)} {curves[s.curve]} · {s.delay} {i18n.t(strings.atlas.strategy.wkDelay)}{s.ignore && ' · unreported markets excluded'}{entry.lost.length > 0 && <> · {entry.lost.length} {i18n.t(strings.atlas.strategy.lostMarkets)}</>}<br />
          {entry.path.map(id => entry.items.find(item => item.id === id)?.name).join(' → ') || 'Hold budget'}</p>
        {entry.world !== world.id && <p>{i18n.t(strings.atlas.strategy.from)} {entry.worldName}{i18n.t(strings.atlas.strategy.revision)} {entry.revision}.</p>}
        <div className="econ-actions">
          <button className="btn" onClick={() => onReplay(entry)}>{i18n.t(strings.atlas.strategy.recalculate)}</button>
          <button className="btn" onClick={() => exportPacket('atlas-path', entry)}>{i18n.t(strings.atlas.strategy.exportSnapshot)}</button>
          {same && entry.path.length > 0 && <button className="btn" onClick={() => open('briefs', entry.id)}>{i18n.t(strings.atlas.strategy.prepareBrief)}</button>}
        </div>
      </section>
    })}
  </Dialog>
}

export function AuditDialog({ result, items, settings, lost, onClose }: {
  result: Comparison; items: Offer[]; settings: Settings; lost: string[]; onClose: () => void
}) {
  const { open, world } = useAtlas()
  const best = result.best
  return <Dialog title={i18n.t(strings.atlas.strategy.traceTheComparison)} onClose={onClose}>
    <p>{result.states} {i18n.t(strings.atlas.strategy.reachableSets)} {result.edges} {i18n.t(strings.atlas.strategy.releaseChoicesComparedEachCompletedSetFixesElapsed)}</p>
    <p>{i18n.t(strings.atlas.strategy.weeklySalesRemainingAnnualBudgetReachAttainableShare)}</p>
    <p>{settings.goal === 'net' ? 'Apply contribution margin before comparing offers. Subtract direct build costs once at the start of each release.' : 'Costs constrain the build budget only.'}</p>
    <div className="eyebrow">{i18n.t(strings.atlas.strategy.bestOrderPerSetTopFive)}</div>
    <Readings rows={result.choices.map(p => [routeName(p), exact(p.score / 100)])} />
    <p>{i18n.t(strings.atlas.strategy.theseResultsAssumeProvidersAreAvailableSalesBegin)}</p>
    {best && <>
      <Action icon={ChartNoAxesCombined} onClick={() => exportPacket('atlas-path', capture(world, items, settings, best, lost))}>{i18n.t(strings.atlas.strategy.exportInputsAndWeeklyTrace)}</Action>
      <details><summary>{i18n.t(strings.atlas.strategy.checkAnExportedPathWithLean)}</summary>
        <p>{i18n.t(strings.atlas.strategy.runFromTheTechTreeDesignerFolderWith)}</p>
        <code>{i18n.t(strings.atlas.strategy.python3FormalVerifyPySnapshotAtlasPathJson)}</code>
      </details>
    </>}
    <Action icon={FileCheck2} onClick={() => open('proof')}>{i18n.t(strings.atlas.strategy.checkedRulesBoundaries)}</Action>
  </Dialog>
}
