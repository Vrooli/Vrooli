import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import "./value.css"
import { Box, ChartNoAxesCombined, ChevronDown, CircleHelp, FileCheck2, Globe, Network, ScanLine, SlidersHorizontal } from 'lucide-react'
import { useMemo, useState, type FormEvent } from 'react'
import { useAtlas } from '../context'
import { uid, type Change } from '../model'
import { available, initialRelease, trail } from '../systems/graph'
import { exactInventoryNames, normalize } from '../plan/hierarchy'
import { Action, Dialog } from './common'
import {
  annualPotential, definitions, isMarket, isRelease, money, reading, valueMetric,
  type Market, type Offer, type Portfolio, type Release, type Settings, type Summary,
} from './model'
import { usePortfolio } from './usePortfolio'
import { Substitutes } from './Substitutes'

function InventoryOverlap({ book, summary }: { book: Portfolio; summary: Summary }) {
  const { systems, target, setMetric } = useAtlas()
  const overlap = useMemo(() => {
    const names = exactInventoryNames(systems)
    const matched = new Set<string>()
    const pools = new Set<string>()
    for (const [id, pool] of book.binding) {
      const tile = book.byId.get(id)
      if (!tile || !pool || !names.has(normalize(tile.name)) || !available(book.byId, id)) continue
      if (target && !trail(book.byId, id).some(t => t.id === target)) continue
      matched.add(names.get(normalize(tile.name)) ?? tile.id)
      pools.add(pool)
    }
    const total = summary.markets.reduce((v, m) => v + (pools.has(m.id) ? m.tam : 0), 0)
    return { count: matched.size, total }
  }, [book, summary, systems, target])
  if (!overlap.count || !summary.tam) return null
  return <button type="button" className="econ-overlap" onClick={() => setMetric('links')}>
    <span className="row"><Box size={14} /> {i18n.t(strings.atlas.strategy.inventoryOverlap)}</span>
    <span><strong>{money(overlap.total)}</strong> {i18n.t(strings.atlas.strategy.of)} {money(summary.tam)} {i18n.t(strings.atlas.strategy.tAM)}</span>
    <span className="econ-track"><i style={{ width: `${overlap.total / summary.tam * 100}%` }} /></span>
    <span>{overlap.count} {overlap.count === 1 ? 'name or slug match' : 'name or slug matches'} {i18n.t(strings.atlas.strategy.unverified)}</span>
  </button>
}

const salesLabel = (a: Offer, full = false) => !a.pool ? 'Unpriced' :
  money(annualPotential(a), full) + (a.paid === null && annualPotential(a) > 0 ? '*' : '')

export function ValueSummary() {
  const { open, go, target, metric, setMetric, measure } = useAtlas()
  const book = usePortfolio()
  if (!valueMetric(metric)) return null
  const app = book.byId.get(target)?.kind === 'app'
  const offer = book.offers.get(target)
  const s = book.summary(target)
  const value = reading(s, metric)
  const shares = app ? book.items.filter(a => a.pool && a.pool === book.binding.get(target) && a.id !== target) : []
  const year = metric === 'tam' || metric === 'earn'
  const count = measure(target, 'count').value
  const label = metric === 'earn' && s.top.size && !app ? `${s.offers.filter(o => o.pool).length} of ${count} with offers · ${s.top.size}` + (s.top.size === 1 ? ' budget' : ' budgets') : value.detail
  return <div className="econ-summary">
    <button className="econ-link" onClick={() => open('plan-metrics')}>{definitions[metric][0]} <ChevronDown size={14} /></button>
    <div className="econ-number">{value.label}{year && value.value !== null && <span> {i18n.t(strings.atlas.strategy.yr)}</span>}</div>
    <div className="muted">{label}</div>
    {year && <>
      <div className="econ-metrics">
        {(['tam', 'earn', 'paid'] as const).filter(k => k !== metric).map(k =>
          <button key={k} onClick={() => setMetric(k)}><strong>{reading(s, k).label}</strong>
            {app && k === 'paid' ? 'Budget share' : definitions[k][0]}</button>)}
      </div>
      {s.uncertain && <p>{i18n.t(strings.atlas.strategy.missingReceiptsAssumed0ExcludingThoseSalesLeaves)} {money(s.floor)} {i18n.t(strings.atlas.strategy.perYear)}</p>}
      <InventoryOverlap book={book} summary={s} />
    </>}
    {metric === 'paid' && s.markets.length > 0 && <p>
      {s.known > 0 && !s.periods && <>{money(s.revenue, true)} {i18n.t(strings.atlas.strategy.reportedAgainst)} {money(s.covered, true)}. </>}
      {s.known < s.markets.length ? 'Missing receipts leave the full share unknown. ' :
        s.tam === 0 ? 'A zero budget has no defined share. ' : ''}
      {app && <>{i18n.t(strings.atlas.strategy.receiptsBelongTo)} {s.markets[0]?.name}{i18n.t(strings.atlas.strategy.thisAppSAllocationIsUnknown)}</>}
    </p>}
    {(year || metric === 'paid') && shares.length > 0 && <details>
      <summary>{s.markets[0]?.name} · {shares.length} {i18n.t(strings.atlas.strategy.other)} {shares.length === 1 ? 'offer' : 'offers'}</summary>
      <p>{i18n.t(strings.atlas.strategy.theseOffersCompeteForTheSameBudgetOnly)}</p>
      {shares.map(a => <Action key={a.id} detail={salesLabel(a)} onClick={() => go({ target: a.id })}>{a.name}</Action>)}
    </details>}
    {metric === 'pressure' && s.offers.map(a => <Action key={a.id} icon={ScanLine} detail="Check fit"
      onClick={() => open('value', 'sub:' + a.id)}>{a.name}</Action>)}
    <button className="econ-method" onClick={() => open('value')}><CircleHelp size={15} />
      {s.markets.length > 0 && (year || metric === 'paid') ? 'Calculation & budget edits' : 'How this metric works'}
    </button>
    <button className="btn primary" onClick={() => open('routes', offer?.id)}>
      <ChartNoAxesCombined size={17} />{offer ? 'Plan this launch' : 'Compare paths'}
    </button>
    {app && <>
      <Action icon={SlidersHorizontal} onClick={() => open('value', target)}>{offer ? 'Edit assumptions' : 'Estimate this app'}</Action>
      <Action icon={Network} onClick={() => go({ view: 'systems', target })}>{i18n.t(strings.atlas.strategy.dependencies)}</Action>
      <Action icon={FileCheck2} detail="Lean" onClick={() => open('proof', target)}>{i18n.t(strings.atlas.strategy.rulesEvidence)}</Action>
    </>}
  </div>
}

function Detail({ book, editBudget }: { book: Portfolio; editBudget: (m: Market) => void }) {
  const { close, open, target, metric, world } = useAtlas()
  const key = valueMetric(metric) ? metric : 'tam'
  const [title, units, description] = definitions[key]
  const s = book.summary(target)
  const tile = book.byId.get(target)
  const value = reading(s, key)
  return <Dialog title={title} onClose={close}>
    <p>{tile?.name ?? world.name} · {units}</p>
    <h2>{key === 'tam' || key === 'earn' ? money(value.value, true) : value.label}</h2>
    <p>{description}</p>
    {s.uncertain && <p>{i18n.t(strings.atlas.strategy.missingReceiptsAssumed0ExcludingSalesFromThose)} {money(s.floor, true)} {i18n.t(strings.atlas.strategy.perYear)}</p>}
    {s.periods && <p role="alert">{i18n.t(strings.atlas.strategy.alignBudgetPeriodsBeforeCombiningTheseEstimates)}</p>}
    {s.markets.length > 0 ? <>
      <div className="eyebrow">{i18n.t(strings.atlas.strategy.annualBudgetsSelectToEdit)}</div>
      <p>{i18n.t(strings.atlas.strategy.receiptsCountOnceAcrossTheMarketRegardlessOf)}</p>
      {s.markets.map(m => {
        const count = s.offers.filter(a => a.pool === m.id).length
        return <div key={m.id} className="econ-market">
          <Action icon={Globe} detail={money(m.tam, true)} onClick={() => editBudget(m)}>{m.name}</Action>
          <span className="muted">{m.paid === null ? 'Receipts unknown' : money(m.paid, true) + ' receipts'}
            {count > 1 && <> · {count} {i18n.t(strings.atlas.strategy.offersBest)} {money(s.top.get(m.id), true)}</>}
            {m.period && <> · {m.period}</>}</span>
        </div>
      })}
    </> : <p>{i18n.t(strings.atlas.strategy.noLinkedSpendingChooseAnApplicationToEnter)}</p>}
    {s.offers.length > 0 && <div className="eyebrow">{i18n.t(strings.atlas.strategy.offersAnnualPotentialToday)}</div>}
    {s.offers.map(a => <Action key={a.id} icon={SlidersHorizontal} detail={salesLabel(a, true)}
      onClick={() => open('value', a.id)}>{a.name}</Action>)}
    {tile?.kind === 'app' && !s.offers.length && <Action icon={SlidersHorizontal} onClick={() => open('value', target)}>{i18n.t(strings.atlas.strategy.estimateThisApp)}</Action>}
    <Action icon={FileCheck2} onClick={() => open('proof', target)}>{i18n.t(strings.atlas.strategy.whatLeanChecks)}</Action>
    <Action icon={ChartNoAxesCombined} onClick={() => open('routes')}>{i18n.t(strings.atlas.strategy.comparePaths)}</Action>
  </Dialog>
}

function BudgetFields({ market }: { market?: Market }) {
  return <>
    {!market && <label className="field">{i18n.t(strings.atlas.strategy.distinctMarketName)}<input name="market" maxLength={50} required /></label>}
    <div className="econ-fields">
      <label className="field">{i18n.t(strings.atlas.strategy.annualBudget)}<input type="number" name="tam" min={0} max={1e12} defaultValue={market?.tam} required /></label>
      <label className="field">{i18n.t(strings.atlas.strategy.receipts)}<input type="number" name="paid" min={0} max={1e12} defaultValue={market?.paid ?? ''} placeholder={i18n.t(strings.atlas.strategy.unknown)} /></label>
    </div>
    <p>{i18n.t(strings.atlas.strategy.leaveReceiptsBlankIfUnknownEnter0For)}</p>
    <label className="field">{i18n.t(strings.atlas.strategy.annualPeriod)}<input name="period" maxLength={60} defaultValue={market?.period} placeholder={i18n.t(strings.atlas.strategy.eGFY2026)} /></label>
    <label className="field">{i18n.t(strings.atlas.strategy.sourceOrAttributionNotes)}<textarea name="source" maxLength={500} defaultValue={market?.note} rows={2} /></label>
  </>
}

const text = (form: FormData, key: string) => { const value = form.get(key); return typeof value === 'string' ? value.trim() : '' }
const number = (form: FormData, key: string) => text(form, key) === '' ? NaN : Number(form.get(key))
const marketKey = (s: string) => s.normalize('NFKC').trim().replace(/\s+/g, ' ').toLowerCase()

function fromBudget(data: FormData, market?: Market): Market {
  return {
    id: market?.id ?? 'draft', name: market?.name ?? text(data, 'market'),
    tam: number(data, 'tam'), paid: data.get('paid') === '' ? null : number(data, 'paid'),
    period: text(data, 'period'), note: text(data, 'source'),
  }
}

function Budget({ market, book, onClose }: { market: Market; book: Portfolio; onClose: () => void }) {
  const { commit, busy } = useAtlas()
  const [error, setError] = useState('')
  const names = book.items.filter(a => a.pool === market.id).map(a => a.name)
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const data = fromBudget(new FormData(e.currentTarget), market)
    if (!isMarket(data)) { setError('Receipts cannot exceed the annual budget.'); return }
    void commit('Update shared budget · ' + market.name, [{ kind: 'market', id: market.id, data }])
      .then(onClose).catch(() => setError('Could not save the budget. Check the workspace message.'))
  }
  return <Dialog title={i18n.t(strings.atlas.strategy.sharedAnnualBudget)} onClose={onClose}>
    <form onSubmit={submit} className="stack">
      <h3>{market.name}</h3>
      <p>{i18n.t(strings.atlas.strategy.useTheSame12MonthsForBothAmounts)}</p>
      <BudgetFields market={market} />
      {names.length > 0 && <p>{i18n.t(strings.atlas.strategy.updates)} {names.join(', ')}.</p>}
      {error && <p role="alert">{error}</p>}
      <button className="btn primary" disabled={busy}>{i18n.t(strings.atlas.strategy.updateSharedBudget)}</button>
    </form>
  </Dialog>
}

function releaseFrom(form: FormData, initial: Release, market?: Market): Release {
  const { id, providers, deps } = initial
  return {
    id, providers, deps, pool: market?.id ?? '', note: text(form, 'note'),
    weeks: number(form, 'weeks'), cost: number(form, 'cost'), costUnknown: false,
    reach: market ? number(form, 'reach') : 0, win: market ? number(form, 'win') : 0,
    margin: market ? number(form, 'margin') : initial.margin,
    pressure: market ? number(form, 'pressure') : initial.pressure,
  }
}

type ValueField = 'weeks' | 'cost' | 'reach' | 'win' | 'margin' | 'pressure'
function Field({ offer, name, label, disabled }: { offer: Release; name: ValueField; label: string; disabled?: boolean }) {
  const max = name === 'weeks' ? 52 : name === 'cost' ? 1e8 : 100
  return <label className="field">{label}
    <input type="number" name={name} min={name === 'weeks' ? 1 : 0} max={max} required disabled={disabled}
      defaultValue={name === 'cost' && offer.costUnknown ? '' : offer[name]} />
  </label>
}

interface EditorProps { id: string; book: Portfolio; onClose: () => void; settings?: Settings; lost?: string[] }
export function OfferEditor({ id, book, onClose, settings, lost }: EditorProps) {
  const { docs, commit, busy, notify } = useAtlas()
  const saved = book.offers.get(id)
  const app = book.byId.get(id)
  const initial = saved ?? initialRelease(id, docs)
  const [choice, setChoice] = useState(initial.pool || (saved ? '' : ':new'))
  const [preview, setPreview] = useState<Release>(initial)
  const [draft, setDraft] = useState<Market>()
  const [error, setError] = useState('')
  const [mode, setMode] = useState<'offer' | 'budget' | 'substitute'>('offer')
  const market = choice === ':new' ? draft : book.markets.get(choice)
  const valid = market && isMarket(market) && [preview.reach, preview.win].every(n => Number.isInteger(n) && n >= 0 && n <= 100)
  const sales = valid ? annualPotential({ ...preview, tam: market.tam, paid: market.paid }) : 0
  const others = book.items.filter(a => a.id !== id && a.pool === choice)
  const closeBudget = () => setMode('offer')

  function update(e: FormEvent<HTMLFormElement>) {
    const form = new FormData(e.currentTarget)
    const next = text(form, 'pool')
    const m = next === ':new' ? fromBudget(form) : book.markets.get(next)
    setChoice(next)
    setDraft(m)
    setPreview(releaseFrom(form, initial, m))
    setError('')
  }

  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (!app) return
    const form = new FormData(e.currentTarget)
    const linkOnly = e.nativeEvent instanceof SubmitEvent && e.nativeEvent.submitter?.getAttribute('name') === 'linkOnly'
    const changes: Change[] = []
    let selected = book.markets.get(choice)
    if (choice === ':new') {
      const m = fromBudget(form)
      if (!isMarket(m)) { setError('Enter a market name and receipts within the annual budget.'); return }
      const duplicate = [...book.markets.values()].find(b => marketKey(b.name) === marketKey(m.name))
      if (duplicate) { setError('Select the existing budget “' + duplicate.name + '” to count it once.'); return }
      selected = { ...m, id: uid() }
      changes.push({ kind: 'market', id: selected.id, data: selected })
    }
    const data = releaseFrom(form, initial, selected)
    if (!linkOnly && !isRelease(data)) { setError('Use whole amounts within the stated limits.'); return }
    if (!linkOnly) changes.push({ kind: 'release', id, data })
    if ((book.binding.get(id) ?? '') !== data.pool || linkOnly) {
      changes.push({ kind: 'market-link', id, data: { id, pool: data.pool } })
    }
    void commit((linkOnly ? 'Link budget · ' : 'Update estimate · ') + app.name, changes)
      .then(() => { notify(linkOnly ? 'Market linked' : 'Estimate saved'); onClose() })
      .catch(() => setError('Could not save these inputs. Check the workspace message.'))
  }

  if (app?.kind !== 'app' || !available(book.byId, id))
    return <Dialog title={i18n.t(strings.atlas.strategy.assumptions)} onClose={onClose}><p>{i18n.t(strings.atlas.strategy.chooseAnActiveApplicationToEstimate)}</p></Dialog>
  const full = !saved && docs.filter(d => d.kind === 'release').length >= 12
  return <>
    <Dialog title={app.name} onClose={onClose}>
      <form onSubmit={submit} onChange={update} className="stack">
        <p>{i18n.t(strings.atlas.strategy.oneCrewUSDChooseTheSameBudgetFor)}</p>
        <label className="field">{i18n.t(strings.atlas.strategy.market)}<select name="pool" defaultValue={choice}>
            {[...book.markets.values()].map(m => <option key={m.id} value={m.id}>{m.name} · {money(m.tam)}</option>)}
            <option value=":new">{i18n.t(strings.atlas.strategy.newBudget)}</option><option value="">{i18n.t(strings.atlas.strategy.noDirectSalesUnpriced)}</option>
          </select>
        </label>
        {choice === ':new' && <div className="stack econ-new">
          <p>{i18n.t(strings.atlas.strategy.onlyAddSpendingSeparateFromEveryExistingBudget)}</p>
          <BudgetFields />
        </div>}
        <div hidden={!choice} className="econ-fields">
          <Field offer={initial} name="reach" disabled={!choice} label={i18n.t(strings.atlas.strategy.reachable)} />
          <Field offer={initial} name="win" disabled={!choice} label={i18n.t(strings.atlas.strategy.shareOfReach)} />
          <Field offer={initial} name="margin" disabled={!choice} label={i18n.t(strings.atlas.strategy.contributionMargin)} />
          <Field offer={initial} name="pressure" disabled={!choice} label={i18n.t(strings.atlas.strategy.substitutionExposure)} />
        </div>
        <div className="econ-fields">
          <Field offer={initial} name="weeks" label={i18n.t(strings.atlas.strategy.buildWeeks)} />
          <Field offer={initial} name="cost" label={i18n.t(strings.atlas.strategy.buildCost)} />
        </div>
        <div className="econ-calc" aria-live="polite">
          {!choice ? <>{i18n.t(strings.atlas.strategy.noSalesCreditedCostAndEffortStillCount)}</> :
            valid ? <>
              <div className="eyebrow">{i18n.t(strings.atlas.strategy.thisOfferSalesPerYear)}</div>
              <b>{money(sales, true)}</b>
              <div>{money(market.tam - (market.paid ?? 0), true)} × {preview.reach}% × {preview.win}%</div>
              <div>{market.paid === null ? 'Missing receipts assumed $0.' : money(market.paid, true) + ' budget receipts deducted.'}</div>
              {others.length > 0 && <div>{i18n.t(strings.atlas.strategy.bestOf)} {others.length + 1} {i18n.t(strings.atlas.strategy.offers)} {money(Math.max(sales, ...others.map(annualPotential)), true)}</div>}
            </> : <>{market?.paid != null && market.paid > market.tam ? 'Receipts exceed this budget.' : 'Complete the inputs to see sales potential.'}</>}
        </div>
        <details><summary>{i18n.t(strings.atlas.strategy.evidenceDefinitions)}</summary>
          <p>{i18n.t(strings.atlas.strategy.reachExcludesBuyersOutsideDistributionShareOfReach)}</p>
          <label className="field">{i18n.t(strings.atlas.strategy.basisForThisEstimate)}<textarea name="note" defaultValue={initial.note} maxLength={500} rows={3} /></label>
        </details>
        {full && <p role="alert">{i18n.t(strings.atlas.strategy.all12ShortlistPlacesAreInUseYou)}</p>}
        {error && <p role="alert">{error}</p>}
        <button className="btn primary" disabled={busy || full}>{saved ? 'Save assumptions' : 'Add to shortlist'}</button>
        {!saved && choice && <button className="btn" name="linkOnly" formNoValidate disabled={busy}>{i18n.t(strings.atlas.strategy.linkBudgetOnly)}</button>}
      </form>
      {market && choice !== ':new' && <Action icon={Globe} onClick={() => setMode('budget')}>{i18n.t(strings.atlas.strategy.editSharedBudget)}</Action>}
      {saved && <Action icon={ScanLine} detail="Test zero sales" onClick={() => setMode('substitute')}>{i18n.t(strings.atlas.strategy.compareSubstitutes)}</Action>}
    </Dialog>
    {mode === 'budget' && market && <Budget market={market} book={book} onClose={closeBudget} />}
    {mode === 'substitute' && saved && <Substitutes book={book} offer={saved} settings={settings} lost={lost} onClose={closeBudget} />}
  </>
}

export function ValuePanel() {
  const { focus, close } = useAtlas()
  const book = usePortfolio()
  const [budget, setBudget] = useState<Market>()
  if (budget) return <Budget market={budget} book={book} onClose={() => setBudget(undefined)} />
  if (focus.startsWith('sub:')) {
    const offer = book.offers.get(focus.slice(4))
    if (offer) return <Substitutes book={book} offer={offer} onClose={close} />
  }
  if (focus) return <OfferEditor key={focus} book={book} id={focus} onClose={close} />
  return <Detail book={book} editBudget={setBudget} />
}
