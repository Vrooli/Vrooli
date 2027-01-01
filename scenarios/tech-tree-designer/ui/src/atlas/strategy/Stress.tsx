import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useEffect, useMemo, useRef, useState } from 'react'
import { SlidersHorizontal } from 'lucide-react'
import { useAtlas } from '../context'
import { Dialog } from './common'
import { curves, exact, money, type Offer, type Settings } from './model'
import { missing, objective, routeName } from './snapshot'
import { commitments, evaluate, rank, stressCases, type Path, type TestedCase } from './solver'

const colors = ['#73dac3', '#bf9efa', '#f8ba70', '#66bcff', '#ee799b', '#a5d571', '#e7d85e', '#e3845c', '#d59ae7', '#6da791', '#959bbd', '#d5dce4']
type Strategy = ReturnType<typeof rank>[number]
const symbol = (a: Strategy) => a.id ? a.index + 1 : '–'
const color = (a: Strategy) => a.id ? colors[a.index] ?? '#c6b6e6' : '#bec5d2'
const poolName = (items: Offer[], id: string) => items.find(a => a.pool === id)?.market ?? 'Missing market'

/** Yield between cases so a new input can cancel an obsolete comparison. */
function useBatch<T>(factory: () => Generator<void, T>, count: number) {
  const [state, setState] = useState<{ key: typeof factory; done: number; result?: T; error?: string }>()
  useEffect(() => {
    const run = factory()
    let i = 0
    let timer: number
    function advance() {
      try {
        const start = performance.now()
        do {
          const next = run.next()
          if (next.done) {
            setState({ key: factory, done: i, result: next.value })
            return
          }
          i++
        } while (performance.now() - start < 14)
        setState({ key: factory, done: i })
        timer = window.setTimeout(advance, 1)
      } catch (error) {
        setState({ key: factory, done: i, error: error instanceof Error ? error.message : 'Comparison failed' })
      }
    }
    timer = window.setTimeout(advance, 0)
    return () => window.clearTimeout(timer)
  }, [factory])
  const current = state?.key === factory ? state : undefined
  return { result: current?.result, progress: current?.error ?
    <p role="alert">{current.error}</p> :
    <progress aria-label={i18n.t(strings.atlas.strategy.casesTested)} max={count} value={current?.done ?? 0} /> }
}

function CommitmentDialog({ items, cases, onClose }: { items: Offer[]; cases: TestedCase[]; onClose: () => void }) {
  const factory = useMemo(() => () => commitments(items, cases), [items, cases])
  const { result, progress } = useBatch(factory, cases.length)
  const [active, setActive] = useState(0)
  const row = result?.rows[active]
  const max = Math.max(1, ...(result?.rows.map(r => r.loss) ?? []))
  return <Dialog title={i18n.t(strings.atlas.strategy.compareLongerCommitments)} onClose={onClose}>
    <p>{i18n.t(strings.atlas.strategy.lockTheFirstReleasesBeforeLearningWhichOf)} {cases.length} {i18n.t(strings.atlas.strategy.casesAppliesAShorterCommitmentMeansStoppingEarly)}</p>
    {!result ? progress : <>
      {result.rows.map((r, i) => <button className="econ-lock" key={r.length} aria-pressed={i === active} onClick={() => setActive(i)}>
        <b>{r.length}</b><span className="econ-track"><i style={{ width: `${r.loss / max * 100}%` }} /></span>{exact(r.loss / 100)}
      </button>)}
      {row && <div className="econ-calc">
        <div className="eyebrow">{row.choices} {i18n.t(strings.atlas.strategy.feasibleChoices)} {row.ties} {i18n.t(strings.atlas.strategy.best)}</div>
        <h3>{row.order.join(' → ') || 'Hold budget'}</h3>
        <p>{i18n.t(strings.atlas.strategy.largestShortfall)} {exact(row.loss / 100)}</p>
      </div>}
      {result.limited && <p>{i18n.t(strings.atlas.strategy.onlyCompleteLevelsUpTo15000Candidate)}</p>}
    </>}
  </Dialog>
}

function Risks({ items, selected, onApply, onClose }: {
  items: Offer[]; selected: string[]; onApply: (pool: string[]) => void; onClose: () => void
}) {
  const [pools, setPools] = useState(selected)
  const choices = [...new Set(items.map(a => a.pool).filter(Boolean))]
  const absent = [...new Set(items.filter(missing).map(a => a.market))]
  return <Dialog title={i18n.t(strings.atlas.strategy.whatMightBecomeFree)} onClose={onClose}>
    <p>{i18n.t(strings.atlas.strategy.pickUpToThreeBudgetsTestLosingSales)}</p>
    {choices.map(pool => <label className="econ-check" key={pool}>
      <input type="checkbox" name="risk" value={pool} checked={pools.includes(pool)} onChange={e =>
        setPools(e.target.checked ? [...pools, pool] : pools.filter(x => x !== pool))} />
      {poolName(items, pool)}
    </label>)}
    {!choices.length && <p>{i18n.t(strings.atlas.strategy.noPricedOffersAreOnThisShortlist)}</p>}
    {!!absent.length && <p>{i18n.t(strings.atlas.strategy.weAlsoTestLosingAllUnreportedMarketsTogether)}{absent.join(', ')}{i18n.t(strings.atlas.strategy.identicalSetsOfLostMarketsCountOnce)}</p>}
    {pools.length > 3 && <p role="alert">{i18n.t(strings.atlas.strategy.chooseThreeOrFewer)}</p>}
    <button disabled={pools.length > 3} className="btn primary" onClick={() => onApply(pools)}>{i18n.t(strings.atlas.strategy.runCombinations)}</button>
  </Dialog>
}

interface Props {
  items: Offer[]
  settings: Settings
  compareNow: (settings: Settings, excluded: string[]) => void
  save: (path: Path, settings: Settings, lost: string[], assign: boolean) => void
}
export function Stress(props: Props) {
  const { items, settings } = props
  const [showCommitment, setCommitment] = useState(() => new URLSearchParams(location.search).has('commit'))
  const [risks, setRisks] = useState(() => {
    const pools = [...new Set(items.map(a => a.pool).filter(Boolean))]
    const example = ['market-equipment', 'market-collaboration', 'market-accessibility'].filter(k => pools.includes(k))
    return example.length ? example : pools.slice(0, 3)
  })
  const jobs = useMemo(() => stressCases(items, settings, risks), [items, settings, risks])
  const factory = useMemo(() => function*() {
    const cases: TestedCase[] = []
    for (const job of jobs) {
      cases.push(evaluate(items, job))
      yield
    }
    return { rows: rank(items, cases), cases }
  }, [items, jobs])
  const { result, progress } = useBatch(factory, jobs.length)
  if (!result) return <div className="econ-empty">
    <h2>{i18n.t(strings.atlas.strategy.testingFirstMoves)}</h2><p>{i18n.t(strings.atlas.strategy.replanningWithAndWithoutEachSourceOfSales)}</p>{progress}
  </div>
  return <Matrix {...props} {...result} risks={risks} setRisks={setRisks}
    commitment={showCommitment} onClose={() => setCommitment(false)} />
}

interface MatrixProps extends Props {
  rows: Strategy[]
  cases: TestedCase[]
  risks: string[]
  setRisks: (next: string[]) => void
  commitment: boolean
  onClose: () => void
}
function Matrix({ rows, cases, risks, setRisks, items, settings, compareNow, save, commitment, onClose }: MatrixProps) {
  const { busy } = useAtlas()
  const [focus, select] = useState(0)
  const [at, inspect] = useState(rows[0]?.at ?? 0)
  const [dialog, show] = useState<'lock' | 'risks' | undefined>(commitment ? 'lock' : undefined)
  const detail = useRef<HTMLDivElement>(null)
  const chosen = rows[focus]
  const job = cases[at]
  const head = rows[0]
  if (!head || !job || !chosen || head.worst == null) return <p role="alert">{i18n.t(strings.atlas.strategy.noCompleteStressComparison)}</p>
  const tied = rows.filter(r => r !== head && r.worst === head.worst)
  const caption = !head.worst && !head.id ?
    (rows.some(r => r.id && r.blocked < cases.length) ? 'No build improves the result in any tested case.' :
      'No launch fits the budget and horizon in any case.') :
    head.worst ? 'At most ' + exact(head.worst / 100) + ' behind the best path in any case. Assumes we learn the full case after the first launch.' :
      'Matches the best result in every case.'
  const option = job.choices.get(chosen.id)
  const pins = { ...job.settings, first: chosen.id }
  const winner = job.winner
  const cost = option ? winner.score - option.score : null
  const rowLength = cases.length / 8
  const absent = items.some(missing)
  const label = `Case ${at + 1} · ${curves[job.settings.curve]} · ` + (job.settings.delay ? '8 weeks late' : 'start now')
  const conditions = (job.lost.length ? 'No sales from ' + job.lost.map(k => poolName(items, k)).join(', ') + '. ' : '') +
    (absent ? job.settings.ignore ? 'No sales from unreported markets.' : 'Missing receipts assumed $0.' : '')
  const message = cost === null ? 'This start cannot fit the budget or time left.' :
    cost === 0 ? 'Matches the best result.' : exact(cost / 100) + ' below the best path.'
  const close = () => { onClose(); show(undefined) }
  return <section className="econ-stress">
    <div className="econ-intro">
      <div className="eyebrow">{cases.length} {i18n.t(strings.atlas.strategy.cases)} {settings.horizon} {i18n.t(strings.atlas.strategy.weeks)} {money(settings.budget)} · {objective(settings)}</div>
      <h2>{head.id ? 'Start with ' + head.name + ' to limit the worst loss' : `Hold the budget for ${settings.horizon} weeks`}</h2>
      <p>{caption} {tied.length > 0 && <>{i18n.t(strings.atlas.strategy.sameMaximumGapFor)} {tied.map(r => r.name).join(', ')}.</>}</p>
      <button className="econ-link" onClick={() => show('lock')}>{i18n.t(strings.atlas.strategy.compareLongerCommitments2)}</button>
    </div>
    <div className="econ-grid">
      <div className="econ-cases">
        <div className="row"><div className="eyebrow">{i18n.t(strings.atlas.strategy.bestStartPerCase)}</div>
          <button className="btn push" onClick={() => show('risks')}><SlidersHorizontal size={16} />{i18n.t(strings.atlas.strategy.risks)}</button>
        </div>
        <div className="econ-matrix" aria-hidden="true">
          {Array.from({ length: 8 }, (_, i) => <div key={i}>
            <span>{i % 2 ? '8 wk late' : curves[Math.floor(i / 2)]}</span>
            {cases.slice(i * rowLength, (i + 1) * rowLength).map((c, j) => {
              const position = i * rowLength + j
              const row = rows.find(r => r.id === (c.winner.ids[0] ?? '')) ?? head
              return <i key={j} data-active={at === position} onPointerDown={() => inspect(position)}
                title={`Case ${position + 1} · ` + row.name} style={{ background: color(row) }}>{symbol(row)}</i>
            })}
          </div>)}
        </div>
        <input aria-label={i18n.t(strings.atlas.strategy.inspectCase)} type="range" min={0} max={cases.length - 1} value={at}
          aria-valuetext={label + '. ' + conditions + ' Best start · ' + (winner.steps[0]?.name ?? 'Hold budget') + '. ' + chosen.name + '. ' + message}
          onChange={e => inspect(+e.target.value)} />
        <div className="econ-case" ref={detail}>
          <div className="eyebrow">{label}</div>
          {conditions && <p>{conditions}</p>}
          <h3>{i18n.t(strings.atlas.strategy.best2)} {exact(winner.score / 100)}</h3>
          <p>{routeName(winner)}</p>
          <div>
            <b>{chosen.name} · {option ? exact(option.score / 100) : 'Blocked'}</b>
            <p>{message}</p>
            {option && option !== winner && option.ids.length > 0 && <p>{routeName(option)}</p>}
            {option && option.ids.length > 0 && <div className="econ-actions">
              <button className="econ-link" onClick={() => compareNow(pins, job.lost)}>{i18n.t(strings.atlas.strategy.compareFromThisStart)}</button>
              <button className="econ-link" disabled={busy} onClick={() => save(option, pins, job.lost, true)}>{i18n.t(strings.atlas.strategy.prepareThisSequence)}</button>
            </div>}
          </div>
        </div>
      </div>
      <div className="econ-rank">
        <div className="eyebrow">{i18n.t(strings.atlas.strategy.commitToTheFirstMove)}</div>
        <p>{i18n.t(strings.atlas.strategy.selectARowToSeeItsLargestGap)}</p>
        {rows.map((r, i) => <button key={r.id} aria-pressed={i === focus} onClick={() => {
          select(i)
          inspect(r.at)
          detail.current?.scrollIntoView({ block: 'nearest' })
        }}>
          <i style={{ background: color(r) }}>{symbol(r)}</i>
          <span>{r.name}<em>{i18n.t(strings.atlas.strategy.bestIn)} {r.ties} {i18n.t(strings.atlas.strategy.of)} {cases.length}</em></span>
          <span>{r.worst == null ? `${r.blocked} blocked` : money(r.worst / 100)}<em>{r.blocked ? 'Cannot commit' : 'Largest gap'}</em></span>
        </button>)}
        <p>{i18n.t(strings.atlas.strategy.eachPaceRunsNowAndEightWeeksLate)} {risks.length > 0 && <>{i18n.t(strings.atlas.strategy.columnsTestLostSalesIn)} {risks.map(id => poolName(items, id)).join(', ')}. </>}
          {absent && 'Unreported receipts vary together. '}{i18n.t(strings.atlas.strategy.pathPinsAreClearedOneWinnerPerCell)}</p>
      </div>
    </div>
    {dialog === 'risks' && <Risks items={items} selected={risks} onApply={next => { setRisks(next); close() }} onClose={close} />}
    {dialog === 'lock' && <CommitmentDialog items={items} cases={cases} onClose={close} />}
  </section>
}
