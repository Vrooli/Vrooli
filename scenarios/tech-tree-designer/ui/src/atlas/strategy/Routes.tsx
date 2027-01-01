import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import {
  Activity, ArrowLeft, ArrowUpRight, Bookmark, ChartNoAxesCombined, CircleHelp, FileCheck2,
  History, ListChecks, Plus, Scale, SlidersHorizontal,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { useAtlas } from '../context'
import { uid, type Change } from '../model'
import { Chart } from './Chart'
import { Action } from './common'
import { Forecast } from './Forecast'
import {
  defaults, exact, horizons, money, requirements, settingsFor,
  type Offer, type Portfolio, type Settings,
} from './model'
import { AuditDialog, HistoryDialog, MissingDialog, StepDialog } from './RouteDialogs'
import { missing, objective, routeName, savedPaths, saveSnapshot, signature, type Saved } from './snapshot'
import { annual, compare, type Path } from './solver'
import { Stress } from './Stress'
import { Substitutes } from './Substitutes'
import { usePortfolio } from './usePortfolio'
import { OfferEditor } from './Value'

type Tab = 'Path' | 'Shortlist' | 'Stress test'
type Panel = 'assumptions' | 'audit' | 'history' | 'missing' | { page: 'step' | 'edit' | 'substitute'; id: string }
type Update = (patch: Partial<Settings>) => void
type Save = (p: Path, settings: Settings, lost: string[], assign: boolean) => void

function Controls({ settings, items, stress, update, assumptions }: {
  settings: Settings; items: Offer[]; stress: boolean; update: Update; assumptions: () => void
}) {
  const [pending, setPending] = useState<string>()
  function pin(key: 'require' | 'first', label: string) {
    const choices = items.filter(a => key === 'require' || !a.deps.length)
    const current = settings[key]
    const unavailable = current && !choices.some(a => a.id === current)
    return <label>{label}
      <select value={current} aria-label={label} onChange={e => update({ [key]: e.target.value })}>
        <option value="">{key === 'first' ? 'Best available' : 'No requirement'}</option>
        {choices.map(a => <option value={a.id} key={a.id}>{a.name}</option>)}
        {unavailable && <option value={current}>{items.find(a => a.id === current)?.name ?? 'Missing app'} {i18n.t(strings.atlas.strategy.blocked)}</option>}
      </select>
    </label>
  }
  return <div className="econ-controls" data-stress={stress}>
    <label>{i18n.t(strings.atlas.strategy.maximize)}<select aria-label={i18n.t(strings.atlas.strategy.maximize)} value={settings.goal}
      onChange={e => update({ goal: e.target.value === 'net' ? 'net' : 'gross' })}>
      <option value="net">{i18n.t(strings.atlas.strategy.afterBuildCosts)}</option><option value="gross">{i18n.t(strings.atlas.strategy.salesBeforeCosts)}</option>
    </select></label>
    <label>{i18n.t(strings.atlas.strategy.horizon)}<select aria-label={i18n.t(strings.atlas.strategy.horizon)} value={settings.horizon} onChange={e => update({ horizon: +e.target.value })}>
      {horizons.map(h => <option value={h} key={h}>{h} {i18n.t(strings.atlas.strategy.weeks2)}</option>)}
    </select></label>
    <label>{i18n.t(strings.atlas.strategy.budget)}<input type="number" min={0} max={1e9} step={1} name="budget" required aria-label={i18n.t(strings.atlas.strategy.budgetInDollars)}
      value={pending ?? settings.budget} onChange={e => {
        setPending(e.target.value)
        if (e.target.validity.valid) update({ budget: e.target.valueAsNumber })
      }}
      onBlur={() => setPending(undefined)} onKeyDown={e => { if (e.key === 'Enter') e.currentTarget.blur() }} />
    </label>
    {!stress && <>{pin('require', 'Must deliver')}{pin('first', 'Start with')}</>}
    <button className="btn" onClick={assumptions}><SlidersHorizontal size={16} />{i18n.t(strings.atlas.strategy.assumptions)}</button>
  </div>
}

function Shortlist({ items, settings, edit, add }: { items: Offer[]; settings: Settings; edit: (id: string) => void; add: () => void }) {
  return <section className="econ-list">
    <div className="row">
      <h2>{i18n.t(strings.atlas.strategy.shortlist)}</h2>
      <button className="btn push" onClick={add}><Plus size={16} />{i18n.t(strings.atlas.strategy.addApp)}</button>
    </div>
    <p>{i18n.t(strings.atlas.strategy.changeAnyEstimateToSolveAgainAnOffer)}</p>
    <div className="econ-list-head"><span>{i18n.t(strings.atlas.strategy.application)}</span><span>{i18n.t(strings.atlas.strategy.effort)}</span><span>{i18n.t(strings.atlas.strategy.build)}</span><span>{i18n.t(strings.atlas.strategy.annualSalesNow)}</span></div>
    {items.map(a => <button key={a.id} onClick={() => edit(a.id)}>
      <span>{a.name}<em>{a.market || 'No linked budget'}{missing(a) && (settings.ignore ? ' · excluded' : ' · receipts unknown')}</em></span>
      <span>{a.weeks} {i18n.t(strings.atlas.strategy.wk)}</span><span>{a.costUnknown ? '—' : money(a.cost)}</span><b>{a.pool ? money(annual(a, 0, settings)) : '—'}</b>
    </button>)}
  </section>
}

function Blocked({ book, settings, free, clear, history }: {
  book: Portfolio; settings: Settings; free?: Path | null; clear: () => void; history: () => void
}) {
  const { go } = useAtlas()
  const first = book.offers.get(settings.first)
  const { missing: absent, cycle, cost, weeks } = requirements([settings.first, settings.require], book.offers)
  const late = weeks + settings.delay - settings.horizon
  const names = (ids: string[]) => ids.map(id => book.byId.get(id)?.name ?? 'Missing app').join(', ')
  return <section className="econ-empty">
    <h2>{i18n.t(strings.atlas.strategy.noFeasiblePath)}</h2>
    {!!first?.deps.length && <p>{first.name} {i18n.t(strings.atlas.strategy.cannotStartFirstItNeeds)} {names(first.deps)}.</p>}
    {!!absent.size && <p>{i18n.t(strings.atlas.strategy.outsideTheActiveShortlist)} {names([...absent])}{i18n.t(strings.atlas.strategy.restoreReplaceOrClearTheRequirement)}</p>}
    {cycle && <p>{i18n.t(strings.atlas.strategy.aPrerequisiteDependsOnItselfBreakTheCycle)}</p>}
    {cost > settings.budget && <p>{i18n.t(strings.atlas.strategy.requiredWorkCostsAtLeast)} {money(cost, true)}, {money(cost - settings.budget, true)} {i18n.t(strings.atlas.strategy.overBudget)}</p>}
    {late > 0 && <p>{i18n.t(strings.atlas.strategy.requiredWorkExtendsToAtLeastWeek)} {weeks + settings.delay}, {late} {i18n.t(strings.atlas.strategy.weeksBeyondTheHorizon)}</p>}
    {free && <p>{i18n.t(strings.atlas.strategy.withoutPins)} {routeName(free)} · {exact(free.score / 100)}</p>}
    <div className="econ-actions">
      <button className="btn primary" onClick={clear}>{i18n.t(strings.atlas.strategy.clearRequirements)}</button>
      <button className="btn" onClick={() => go({ view: 'systems', target: settings.require || settings.first, system: '' })}>{i18n.t(strings.atlas.strategy.reviewDependencies)}</button>
      <button className="btn" onClick={history}>{i18n.t(strings.atlas.strategy.savedPaths)}</button>
    </div>
  </section>
}

function ForecastCard({ result, settings, update, assumptions }: {
  result: ReturnType<typeof compare>; settings: Settings; update: Update; assumptions: () => void
}) {
  const { forecasts } = result
  const low = Math.min(0, ...forecasts.map(f => f.path?.score ?? 0))
  const high = Math.max(0, ...forecasts.map(f => f.path?.score ?? 0))
  const span = high - low || 1
  return <section className="econ-forecasts">
    <div className="row"><span className="eyebrow">{i18n.t(strings.atlas.strategy.substitutionPace)}</span>
      <button className="icon-btn push" aria-label={i18n.t(strings.atlas.strategy.forecastEvidence)} onClick={assumptions}><Activity size={18} /></button>
    </div>
    {forecasts.map(({ curve, path, name }) => {
      const score = path?.score ?? 0
      const color = score < 0 ? 'var(--bad)' : undefined
      return <button key={curve} className="econ-forecast" aria-pressed={curve === settings.curve} onClick={() => update({ curve })}>
        <span className="row">{name}<b className="push">{path ? money(score / 100) : '—'}</b></span>
        <span className="econ-track"><i style={{
          marginLeft: `${(Math.min(0, score) - low) * 100 / span}%`,
          width: `${Math.abs(score) * 100 / span}%`, background: color,
        }} /></span>
        <em>{path?.steps[0] ? 'Start with ' + path.steps[0].name + ' · ' + String(path.steps.length) +
          (path.steps.length === 1 ? ' release' : ' releases') : path ? 'Hold' : 'Infeasible'}</em>
      </button>
    })}
    <button className="econ-link" onClick={assumptions}><ChartNoAxesCombined size={16} />{i18n.t(strings.atlas.strategy.exploreAITrendsDelay)}</button>
  </section>
}

interface MainProps {
  book: Portfolio
  items: Offer[]
  settings: Settings
  lost: string[]
  saved: Saved[]
  save: Save
  update: Update
  show: (panel: Panel) => void
}

function Main({ book, items, settings, lost, saved, save, update, show }: MainProps) {
  const { busy } = useAtlas()
  const [audit, setAudit] = useState(false)
  const result = useMemo(() => compare(items, settings), [items, settings])
  const { best, other } = result
  const clear = () => update({ first: '', require: '' })
  const history = () => show('history')
  if (!best) return <Blocked book={book} settings={settings} free={other} clear={clear} history={history} />
  const pinned = !!(settings.require || settings.first)
  const legend = pinned ? 'Free choice' : other?.ids.length ? 'Next best start' : 'Hold budget'
  const difference = best.score - (other?.score ?? 0)
  const total = money(best.score / 100, true)
  const unreported = items.some(missing)
  const unpriced = items.filter(a => !a.pool).length
  return <div className="econ-grid">
    <div>
      <section className="econ-hero">
        <div className="econ-big">
          <div>
            <div className="eyebrow">{objective(settings)} · {settings.horizon} {i18n.t(strings.atlas.strategy.weeks2)}{settings.delay > 0 && <> · {settings.delay} {i18n.t(strings.atlas.strategy.wkDelay)}</>}</div>
            <h2 data-wide={total.length > 10}>{total}</h2>
          </div>
          <div>{money(best.cost)} {i18n.t(strings.atlas.strategy.build2)}<br />{best.steps.length} {best.steps.length === 1 ? 'launch' : 'launches'} · {best.steps.length ? `by W${best.finish}` : 'hold'}</div>
        </div>
        {unreported && <button className="econ-missing" onClick={() => show('missing')}>
          <CircleHelp size={15} />{i18n.t(strings.atlas.strategy.missingReceipts)} {settings.ignore ? 'sales excluded' : 'optimistic'}
        </button>}
        <Chart key={settings.horizon} series={result.series} steps={best.steps} other={result.otherSeries} legend={legend} />
      </section>
      {best.steps.length ? <section className="econ-stages">
        <div className="econ-stage-head"><span className="eyebrow">{i18n.t(strings.atlas.strategy.releaseOrder)}</span><span>{i18n.t(strings.atlas.strategy.buildWeeks)}</span><span>{i18n.t(strings.atlas.strategy.addedValue)}</span></div>
        {best.steps.map((a, i) => <button key={a.id} className="econ-step" onClick={() => show({ page: 'step', id: a.id })}>
          <i>{i + 1}</i><span>{a.name}<em>{i18n.t(strings.atlas.strategy.launchW)}{a.finish} · {money(a.cost)} {i18n.t(strings.atlas.strategy.build2)}</em></span>
          <span className="econ-track"><i style={{ marginLeft: `${a.begin * 100 / settings.horizon}%`, width: `${a.weeks * 100 / settings.horizon}%` }} /></span>
          <strong>{money(a.gain / 100)}</strong><ArrowUpRight size={14} />
        </button>)}
      </section> : <p className="econ-hold"><b>{i18n.t(strings.atlas.strategy.holdBudgetFor)} {settings.horizon} {i18n.t(strings.atlas.strategy.weeks3)}</b> {!other ?
        'No first launch fits the current budget, time and dependencies.' : other.score === 0 ?
          'The best available launch ties holding the budget.' : 'Every feasible launch would lower the result.'}</p>}
      <p className="econ-note">{i18n.t(strings.atlas.strategy.oneCrew)} {result.states} {i18n.t(strings.atlas.strategy.reachableSetsExplored)}{unreported && (settings.ignore ? ' Unreported markets earn $0.' : ' Unreported receipts assumed $0. Sales are an upper case.')}
        {unpriced > 0 && <> {unpriced} {i18n.t(strings.atlas.strategy.unpricedDirectSalesUse0)}</>}
        {items.some(a => a.deps.some(id => !book.offers.has(id))) && ' Some apps have an unavailable prerequisite.'}
      </p>
    </div>
    <section className="econ-side">
      {!!best.steps.length && <button className="btn primary" disabled={busy} onClick={() => save(best, settings, lost, true)}>
        <ListChecks size={17} />{i18n.t(strings.atlas.strategy.assignThisPath)}</button>}
      <ForecastCard result={result} settings={settings} update={update} assumptions={() => show('assumptions')} />
      {other && <section>
        <div className="eyebrow">{legend}</div>
        <h3>{other.steps[0]?.name ?? 'No launches'}</h3>
        <p>{exact(other.score / 100)} · {difference === 0 ? 'Same result' : exact(Math.abs(difference) / 100) + (difference > 0 ? ' less' : ' more')}</p>
        {other.ids.length > 0 && <div>{routeName(other)}</div>}
        {pinned ? <button className="econ-link" onClick={clear}>{i18n.t(strings.atlas.strategy.clearRequirements2)}</button> :
          !!other.ids.length && <button className="econ-link" onClick={() => update({ first: other.ids[0] })}>{i18n.t(strings.atlas.strategy.compareFromThisStart)}</button>}
      </section>}
      <section className="econ-links">
        <Action icon={Bookmark} onClick={() => save(best, settings, lost, false)}>{i18n.t(strings.atlas.strategy.saveComparison)}</Action>
        <Action icon={History} detail={saved.length || undefined} onClick={history}>{i18n.t(strings.atlas.strategy.savedPaths)}</Action>
        <Action icon={FileCheck2} onClick={() => setAudit(true)}>{i18n.t(strings.atlas.strategy.auditCalculation)}</Action>
      </section>
    </section>
    {audit && <AuditDialog items={book.items} settings={settings} lost={lost} result={result} onClose={() => setAudit(false)} />}
  </div>
}

export function Routes() {
  const { world, target, focus, docs, commit, go, open, notify } = useAtlas()
  const book = usePortfolio()
  const [settings, setSettings] = useState<Settings>(() => ({
    ...settingsFor(docs), first: '', require: focus,
  }))
  const [tab, setTab] = useState<Tab>(() => new URLSearchParams(location.search).has('stress') ? 'Stress test' : 'Path')
  const [panel, show] = useState<Panel>()
  const [lost, setLost] = useState<string[]>([])
  const close = () => show(undefined)
  const update: Update = patch => setSettings(prev => ({ ...prev, ...patch }))
  const saved = useMemo(() => savedPaths(docs), [docs])
  const hasHistory = saved.length > 0 || docs.some(d => d.kind === 'comparison')
  const items = useMemo(() => lost.length ? book.items.map(a => lost.includes(a.pool) ? { ...a, win: 0 } : a) : book.items, [book, lost])
  const compareNow = (newSettings: Settings, excluded: string[]) => {
    setSettings(newSettings)
    setLost(excluded)
    setTab('Path')
    close()
  }
  const replay = (entry: Saved) => {
    compareNow(entry.settings, entry.lost.filter(id => book.items.some(a => a.pool === id)))
    if (signature(entry.items) !== signature(book.items)) notify('Using current estimates. Missing targets remain blocked.')
  }
  const save: Save = (path, options, excluded, assign) => {
    const id = uid()
    const entry = saveSnapshot(id, world, book.items, options, path, excluded)
    const changes: Change[] = [{ kind: 'comparison', id, data: entry }]
    const reusable = { ...options, first: '', require: '' }
    if (!excluded.length && tab !== 'Stress test' && Object.entries(reusable).some(([key, value]) =>
      Reflect.get(settingsFor(docs), key) !== value)) {
      changes.push({ kind: 'preference', id: 'forecast', data: { ...reusable, id: 'forecast' } })
    }
    void commit('Save comparison · ' + entry.name, changes).then(() => {
      if (assign) open('briefs', id)
      else show('history')
    }).catch(() => undefined)
  }
  const add = () => open(docs.filter(d => d.kind === 'release').length >= 12 ? 'inactive' : 'shortlist')
  const step = !book.errors.length && typeof panel === 'object' && panel.page === 'step' ? compare(items, settings).best?.steps : undefined
  const selected = typeof panel === 'object' ? book.offers.get(panel.id) : undefined
  const active = step?.find(a => a.id === selected?.id)
  const tabs: Tab[] = ['Path', 'Shortlist', 'Stress test']
  const stress = tab === 'Stress test'
  const market = (id: string) => book.markets.get(id)?.name ?? 'Missing budget'
  const sample = items.some(a => a.period === 'Example year')
  return <div className="econ-routes">
    <div className="toolbar">
      <button onClick={() => go({ view: 'plan' })}><ArrowLeft size={16} />{i18n.t(strings.atlas.strategy.plan)}</button>
      <span>/</span><strong>{i18n.t(strings.atlas.strategy.investment)}</strong>
      <button className="push" onClick={() => go({ view: 'systems', target: settings.require || target, system: '' })}>{i18n.t(strings.atlas.strategy.dependencies)}</button>
      <button onClick={() => open('proof', settings.require || target)}><Scale size={17} />{i18n.t(strings.atlas.strategy.rules)}</button>
    </div>
    <div className="econ-scroll">
      <div className="econ-body">
        <div className="econ-heading">
          <div><div className="eyebrow">{world.name} · {sample ? 'Illustrative USD' : 'Projected USD'}</div><h1>{i18n.t(strings.atlas.strategy.comparePaths)}</h1></div>
          <div className="econ-tabs">
            {tabs.map(t => <button key={t} aria-pressed={t === tab} onClick={() => setTab(t)}>
              {t}{t === 'Shortlist' && <> · {items.length}</>}
            </button>)}
          </div>
        </div>
        {!!items.length && !book.errors.length && <Controls settings={settings} items={items} stress={stress} update={update} assumptions={() => show('assumptions')} />}
        {!!lost.length && !stress && <div className="econ-actions">
          <p>{i18n.t(strings.atlas.strategy.noSalesFrom)} {lost.map(market).join(', ')}.</p><button className="btn" onClick={() => setLost([])}>{i18n.t(strings.atlas.strategy.restoreSales)}</button>
        </div>}
        {book.errors.length > 0 && <section className="econ-empty" role="alert">
          {book.errors.map(err => <p key={err}>{err}</p>)}
          {items.filter(a => a.costUnknown).map(a => <button className="btn" key={a.id} onClick={() => show({ page: 'edit', id: a.id })}>
            {i18n.t(strings.atlas.strategy.buildCost)} · {a.name}
          </button>)}
          {book.errors.length > items.filter(a => a.costUnknown).length && <button className="btn" onClick={() => open('value')}>{i18n.t(strings.atlas.strategy.reviewBudgets)}</button>}
          {hasHistory && <button className="btn" onClick={() => show('history')}>{i18n.t(strings.atlas.strategy.savedPaths)}</button>}
        </section>}
        {!items.length ? <section className="econ-empty">
          <h2>{i18n.t(strings.atlas.strategy.whichAppsAreInTheRunning)}</h2>
          <p>{i18n.t(strings.atlas.strategy.chooseAnApplicationAndEnterItsCostsAnd)}</p>
          <div className="econ-actions">
            <button className="btn primary" onClick={add}>{i18n.t(strings.atlas.strategy.chooseAnApp)}</button>
            <button className="btn" onClick={() => open('worlds')}>{i18n.t(strings.atlas.strategy.switchWorlds)}</button>
            {hasHistory && !book.errors.length && <button className="btn" onClick={() => show('history')}>{i18n.t(strings.atlas.strategy.savedPaths)}</button>}
          </div>
        </section> : tab === 'Shortlist' ? <Shortlist items={items} settings={settings} edit={id => show({ page: 'edit', id })} add={add} /> :
          !book.errors.length && (stress ? <Stress items={book.items} settings={settings} compareNow={compareNow} save={save} /> :
            <Main book={book} items={items} settings={settings} saved={saved} lost={lost} update={update} save={save} show={show} />)}
      </div>
    </div>
    {!book.errors.length && panel === 'assumptions' && <Forecast settings={settings} items={items} stress={stress} onClose={close}
      onApply={next => { setSettings(next); if (next === defaults) setLost([]); close() }} />}
    {panel === 'history' && <HistoryDialog book={book} saved={saved} onReplay={replay} onClose={close} />}
    {!book.errors.length && panel === 'missing' && <MissingDialog items={items} all={book.items} settings={settings} lost={lost}
      onToggle={() => { update({ ignore: !settings.ignore }); close() }} onClose={close} />}
    {active && step && <StepDialog settings={settings} step={active} index={step.indexOf(active)} book={book} onClose={close}
      onEdit={() => show({ page: 'edit', id: active.id })} onSubstitute={() => show({ page: 'substitute', id: active.id })} />}
    {typeof panel === 'object' && panel.page === 'edit' && <OfferEditor book={book} id={panel.id} settings={settings} lost={lost} onClose={close} />}
    {typeof panel === 'object' && panel.page === 'substitute' && selected && <Substitutes offer={selected} book={book} settings={settings} lost={lost} onClose={close} />}
  </div>
}
