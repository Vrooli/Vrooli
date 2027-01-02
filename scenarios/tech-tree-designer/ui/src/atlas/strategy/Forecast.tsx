import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useMemo, useState } from 'react'
import { Dialog } from './common'
import epoch from './epoch.json'
import { curves, defaults, exact, money, type Offer, type Settings } from './model'
import { missing } from './snapshot'
import { solve } from './solver'

const records = epoch.points.map(p => Number(p[1]))
const baseline = Math.min(...records)
const frontier = Math.max(...records)
const trend = 'M' + records.map((v, i) => [12 + 376 * i / (records.length - 1), 96 - 82 * (v - baseline) / (frontier - baseline)].join(',')).join(' L')

interface ForecastProps {
  settings: Settings
  items: Offer[]
  stress: boolean
  onApply: (next: Settings) => void
  onClose: () => void
}
export function Forecast({ settings, items, stress, onApply, onClose }: ForecastProps) {
  const [draft, setDraft] = useState(settings)
  const current = useMemo(() => stress ? null : solve(items, settings).best, [items, settings, stress])
  const next = useMemo(() => stress ? null : solve(items, draft).best, [items, draft, stress])
  function range(key: 'delay' | 'intensity', name: string, max: number) {
    return <label className="field">
      <span className="row">{name}<output className="push">{draft[key]}{key === 'delay' ? ' wk' : ' / 200'}</output></span>
      <input type="range" min={0} max={max} name={key} value={draft[key]} onChange={e => setDraft({ ...draft, [key]: +e.target.value })} />
    </label>
  }
  return <Dialog title={i18n.t(strings.atlas.strategy.howFastDoesTheWindowClose)} onClose={onClose}>
    <div className="econ-trend">
      <div className="row"><b>{i18n.t(strings.atlas.strategy.epochAI)} {epoch.label}</b><b className="push">{frontier}</b></div>
      <svg viewBox="0 0 400 106" role="img" aria-label={`Historical API frontier rose from ${baseline} to ${frontier} points`}>
        <path d={trend + ' V106H12Z'} fill="#94bfff19" /><path d={trend} fill="none" stroke="currentColor" strokeWidth="2.6" />
      </svg>
      <div className="row"><span>{epoch.points[0]?.[0]}</span><span className="push">{epoch.points[records.length - 1]?.[0]}</span></div>
    </div>
    <p>{i18n.t(strings.atlas.strategy.compassStudy)} {epoch.summary} <a href={epoch.url} target="_blank" rel="noopener noreferrer">{i18n.t(strings.atlas.strategy.epochAIData)}</a></p>
    <p>{i18n.t(strings.atlas.strategy.capabilityScoresDonTMeasureBuyerLossThese)}</p>
    <div className="stack">
      {stress ? <p>{i18n.t(strings.atlas.strategy.stressTestsVaryPaceStartDateAndMissing)}</p> :
        <label className="field">{i18n.t(strings.atlas.strategy.substitutionPace)}<select name="curve" value={draft.curve} onChange={e => setDraft({ ...draft, curve: +e.target.value })}>
            {curves.map((name, i) => <option key={name} value={i}>{name}</option>)}
          </select>
        </label>}
      {range('intensity', 'Substitution pressure', 200)}
      {!stress && <>
        {range('delay', 'Weeks before work starts', 26)}
        {items.some(missing) && <label className="econ-check"><input type="checkbox" checked={draft.ignore}
          onChange={e => setDraft({ ...draft, ignore: e.target.checked })} />{i18n.t(strings.atlas.strategy.excludeSalesWithoutAPaidBaseline)}</label>}
        <div className="econ-calc" aria-live="polite">
          {next ? <>
            <strong>{money(next.score / 100, true)}</strong> · {next.steps[0] ? 'Start with ' + next.steps[0].name : 'Hold budget'}
            <div>{current ? exact((next.score - current.score) / 100) + ' change vs current assumptions' : 'Now feasible'}</div>
          </> : 'No feasible path'}
        </div>
      </>}
      <details><summary>{i18n.t(strings.atlas.strategy.howTheScenariosWork)}</summary>
        <p>{i18n.t(strings.atlas.strategy.withTInYearsPressureGrowsAs0)}</p>
        <p>{i18n.t(strings.atlas.strategy.substitutesCanDivertSalesEvenAfterLaunchThe)}</p>
      </details>
      <button className="btn primary" onClick={() => onApply(draft)}>{i18n.t(strings.atlas.strategy.applyToComparison)}</button>
      {!stress && <button className="btn" onClick={() => onApply(defaults)}>{i18n.t(strings.atlas.strategy.resetPathSettings)}</button>}
    </div>
  </Dialog>
}
