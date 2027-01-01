import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useState, type FormEvent } from 'react'
import { useAtlas } from '../context'
import { uid } from '../model'
import { Dialog, Readings } from './common'
import { exact, record, settingsFor, type Offer, type Portfolio, type Settings } from './model'
import { annual, solve } from './solver'

const examples = new Map([
  ['lease-broker', { name: 'labgrid', url: 'https://labgrid.readthedocs.io/en/latest/usage.html#place-scheduling',
    task: 'Two learners request one matching bench. Can a late release revoke the second learner’s new lease?' }],
  ['live-caption-desk', { name: 'Microsoft Teams', url: 'https://support.microsoft.com/en-us/teams/meetings/use-live-captions-in-microsoft-teams-meetings',
    task: 'Caption a technical lesson. Count corrections to domain terms and seconds of delay.' }],
  ['transcript-editor', { name: 'Microsoft Teams', url: 'https://support.microsoft.com/en-us/teams/meetings/start-stop-and-download-live-transcripts-in-microsoft-teams-meetings',
    task: 'Correct and export a transcript without disclosing another class’s recordings.' }],
  ['pair-notebook', { name: 'JupyterLab', url: 'https://jupyterlab-realtime-collaboration.readthedocs.io/en/latest/',
    task: 'Edit one notebook together, disconnect briefly and resume without losing accepted work.' }],
])
const outcomes = ['Unverified', 'Fails the task', 'Paid substitute', 'Bundled substitute', 'Free substitute']

interface Props { offer: Offer; book: Portfolio; onClose: () => void; settings?: Settings; lost?: string[] }

function ZeroSales({ offer, book, onClose, settings, lost = [] }: Props) {
  const { docs } = useAtlas()
  const options = { ...(settings ?? settingsFor(docs)), require: '', first: '' }
  const items = book.items.map(a => lost.includes(a.pool) ? { ...a, win: 0 } : a)
  const original = solve(items, options).best
  const adjusted = items.map(a => a.id === offer.id ? { ...a, win: 0 } : a)
  const fixed = solve(adjusted, options, original?.ids).best
  const newPlan = solve(adjusted, options).best
  const needs = newPlan?.steps.filter(a => a.deps.includes(offer.id))
  return <Dialog title={i18n.t(strings.atlas.strategy.ifThisAppEarnsNothing)} onClose={onClose}>
    <p>{offer.name} · {options.horizon} {i18n.t(strings.atlas.strategy.weeks)} {options.goal === 'net' ? 'after build costs' : 'sales'}{i18n.t(strings.atlas.strategy.noPinnedTargets)}</p>
    {!!lost.length && <p>{i18n.t(strings.atlas.strategy.noSalesFrom)} {lost.map(k => book.markets.get(k)?.name).join(', ')}.</p>}
    {book.items.some(x => x.pool && x.paid == null) && <p>{options.ignore ?
      'Sales from unreported markets excluded.' : 'Missing receipts assumed $0.'}</p>}
    {original && fixed && newPlan && <Readings rows={[
      ['Original best', exact(original.score / 100)],
      ['Same sequence, sales removed', exact(fixed.score / 100)],
      ['Replanned', exact(newPlan.score / 100)],
    ]} />}
    <p>{newPlan?.steps.map(a => a.name).join(' → ') || 'Hold budget'}</p>
    <h3>{needs?.length ? 'Still worth building in this model' : 'Outside the revised path'}</h3>
    {(lost.includes(offer.pool) || annual(offer, 0, options) === 0) && <p>{offer.name} · {i18n.t(strings.atlas.strategy.annualSalesNow)} $0</p>}
    {!!needs?.length && <p>{i18n.t(strings.atlas.strategy.itUnlocks)} {needs.map(a => a.name).join(' and ')}.</p>}
    <p>{i18n.t(strings.atlas.strategy.onlyThisOfferChangesForTheTestStored)}</p>
    <button className="btn" onClick={onClose}>{i18n.t(strings.atlas.strategy.backToSubstitutes)}</button>
  </Dialog>
}

export function Substitutes({ offer, book, onClose, settings, lost }: Props) {
  const { prefs, docs, commit, busy, notify } = useAtlas()
  const [test, setTest] = useState(false)
  const [error, setError] = useState('')
  const example = examples.get(offer.id)
  const task = example?.task ?? book.byId.get(offer.id)?.description
  const prior = docs.flatMap(({ kind, data }) =>
    kind === 'substitute' && record(data) && data.app === offer.id ?
      [{ id: String(data.id), at: String(data.at), name: String(data.name), result: String(data.result),
        evidence: String(data.evidence), task: String(data.task), by: String(data.by) }] : [])
    .sort((a, b) => b.at.localeCompare(a.at))

  function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    const read = (k: string) => { const value = form.get(k); return typeof value === 'string' ? value.trim() : '' }
    if (['name', 'task', 'evidence'].some(k => !read(k))) { setError('Complete the task, alternative and evidence.'); return }
    const id = uid()
    const data = {
      id, app: offer.id, at: new Date().toISOString(), by: prefs.reviewer || 'Local reviewer',
      name: read('name'), task: read('task'), result: read('result'), evidence: read('evidence'),
    }
    void commit('Record alternative · ' + offer.name, [{ kind: 'substitute', id, data }])
      .then(() => { setError(''); notify('Observation saved') })
      .catch(() => setError('Could not save. Check the workspace message.'))
  }
  return <>
    <Dialog title={i18n.t(strings.atlas.strategy.competitiveEvidence)} onClose={onClose}>
      <div className="eyebrow">{offer.name}</div>
      {example && <p><a href={example.url} target="_blank" rel="noopener noreferrer">{example.name} {i18n.t(strings.atlas.strategy.documentation)}</a> {i18n.t(strings.atlas.strategy.testThisLeadAgainstTheBuyerSActual)}</p>}
      {!!prior.length && <details>
        <summary>{prior.length} {prior.length === 1 ? 'observation' : 'observations'} · {prior[0]?.result}</summary>
        {prior.map(p => <p key={p.id}><b>{p.name} · {p.result}</b><br />{p.task}<br />{p.evidence}<br />{p.by} · {new Date(p.at).toLocaleString()}</p>)}
      </details>}
      <form className="stack" onSubmit={save} key={prior.length}>
        <label className="field">{i18n.t(strings.atlas.strategy.buyerTask)}<textarea name="task" rows={3} defaultValue={prior[0]?.task ?? task} maxLength={500} required /></label>
        <label className="field">{i18n.t(strings.atlas.strategy.alternative)}<input name="name" maxLength={80} required defaultValue={prior[0]?.name ?? example?.name} /></label>
        <label className="field">{i18n.t(strings.atlas.strategy.taskResult)}<select name="result">{outcomes.map(o => <option key={o}>{o}</option>)}</select></label>
        <label className="field">{i18n.t(strings.atlas.strategy.testConditionsEvidenceAndCostPerSuccess)}<textarea maxLength={1000} name="evidence" rows={3} required /></label>
        <p>{i18n.t(strings.atlas.strategy.aFreeSubstituteMayStillLeaveRoomFor)}</p>
        {error && <p role="alert">{error}</p>}
        <button className="btn primary" disabled={busy}>{i18n.t(strings.atlas.strategy.recordObservation)}</button>
        <button className="btn" type="button" disabled={!!book.errors.length} onClick={() => setTest(true)}>{i18n.t(strings.atlas.strategy.testZeroSales)}</button>
      </form>
    </Dialog>
    {test && !book.errors.length && <ZeroSales book={book} offer={offer} settings={settings} lost={lost} onClose={() => setTest(false)} />}
  </>
}
