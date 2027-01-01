import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useMemo, useState, type FormEvent } from 'react'
import { Check, Plus, Sparkles, X } from 'lucide-react'
import { useAtlas } from '../context'
import type { Document } from '../model'
import {
  entry, fields, hasText, isoDay, oneOf, questions, record, results, stances,
  type Belief, type Evidence, type Outcome, type Resolution, type Thread, type Understanding,
} from './records'
import { findTopics, suggest, type Mention } from './suggestions'

type Mode = 'Structure' | 'Evidence' | 'Decision' | 'Outcome'
export interface Editing {mode:Mode; replacing?:Evidence}
interface Props extends Editing {data: Understanding; thread:Thread; done:()=>void}

function Topics({data,belief,set,offers}:{
  data:Understanding; belief:Belief; set:(next:Belief)=>void; offers:Mention[]
}) {
  const [query,search] = useState('')
  const choices = useMemo(() => query.trim() ? findTopics(data.index,query) : offers,[query,offers,data.index])
  const remove = (key:'systems'|'targets',id:string) => set({...belief,[key]:belief[key].filter(v => v !== id)})
  const add = (m:Mention) => {
    const key = m.system ? 'systems' : 'targets'
    set({...belief,[key]:[...belief[key],m.id]})
    search('')
  }
  return <section className="stack">
    <label className="field">{i18n.t(strings.atlas.insight.affectedAreasAndSystems)}<input type="search" placeholder={i18n.t(strings.atlas.insight.findASectorCapabilityAppOrSystem)} value={query} onChange={e => search(e.target.value)}/>
    </label>
    <div className="ins-row">
      {belief.targets.map(id => <button type="button" className="btn" key={id} onClick={() => remove('targets',id)}>
        {data.index.tree.byId.get(id)?.name ?? id}<X size={14}/>
      </button>)}
      {belief.systems.map(id => <button type="button" className="btn" key={'sys-'+id} onClick={() => remove('systems',id)}>
        {data.index.bySystem.get(id)?.name ?? id} {i18n.t(strings.atlas.insight.system)}<X size={14}/>
      </button>)}
      {choices.filter(m => !(m.system ? belief.systems : belief.targets).includes(m.id)).map(m =>
        <button type="button" key={m.reason+m.id} className="btn ins-plain" onClick={() => add(m)}>
          <Plus size={14}/>{m.name}<small>{m.reason}</small>
        </button>)}
      {!!query && !choices.length && <span className="muted">{i18n.t(strings.atlas.insight.noMatchInThisWorld)}</span>}
    </div>
  </section>
}

function Structure({data,original,belief,set}:{
  data:Understanding; original:string; belief:Belief; set:(next:Belief)=>void
}) {
  const [draft,setDraft] = useState<ReturnType<typeof suggest>>()
  function fill() {
    const proposal = suggest(data.index,original)
    setDraft(proposal)
    const structure = {...belief.structure}
    for (const key of fields) if (!structure[key]?.trim()) structure[key] = proposal.structure[key]
    set({...belief,structure})
  }
  const offered = draft ? [...draft.candidates,...draft.neighbors] : []
  return <>
    <div className="ins-row">
      <button type="button" className="btn" onClick={fill}><Sparkles size={16}/>{i18n.t(strings.atlas.insight.suggestStructure)}</button>
      <span className="muted">{i18n.t(strings.atlas.insight.fillsEmptyFieldsOnly)}</span>
    </div>
    {draft && <p role="status">{i18n.t(strings.atlas.insight.draftedFromMatchingPhrasesAndPromptsCheckEach)}</p>}
    <Topics data={data} belief={belief} set={set} offers={offered}/>
    {fields.map(key => <label className="field" key={key}>{questions[key]}
      <textarea rows={2} maxLength={900} value={belief.structure[key] ?? ''}
        onChange={e => set({...belief,structure:{...belief.structure,[key]:e.target.value}})}/>
    </label>)}
    <label className="field">{i18n.t(strings.atlas.insight.strategicImportance)}<select value={belief.priority} onChange={e => set({...belief,priority:Number(e.target.value)})}>
        <option value={0}>{i18n.t(strings.atlas.insight.unscored)}</option>
        <option value={1}>{i18n.t(strings.atlas.insight.label1Low)}</option><option value={2}>2</option><option value={3}>3</option>
        <option value={4}>4</option><option value={5}>{i18n.t(strings.atlas.insight.label5Critical)}</option>
      </select>
    </label>
  </>
}

function Observation({mode,replacing}:{mode:'Evidence'|'Outcome';replacing?:Evidence}) {
  return <>
    {mode === 'Evidence' ? <label className="field">{i18n.t(strings.atlas.insight.effectOnTheHypothesis)}<select name="stance" defaultValue={replacing?.stance ?? 'Inconclusive'}>
        {stances.map(s => <option key={s}>{s}</option>)}
      </select>
    </label> : <label className="field">{i18n.t(strings.atlas.insight.howDidItTurnOut)}<select name="result">{results.map(s => <option key={s}>{s}</option>)}</select>
    </label>}
    <label className="field">{i18n.t(strings.atlas.insight.whatDidYouObserve)}<textarea name="finding" rows={4} defaultValue={replacing?.finding} maxLength={5000} required/>
    </label>
    <label className="field">{i18n.t(strings.atlas.insight.source)}<input name="source" placeholder={i18n.t(strings.atlas.insight.referenceTestOrDatedObservation)} defaultValue={replacing?.source} maxLength={900} required/>
    </label>
    {mode === 'Evidence' && <label className="field">{i18n.t(strings.atlas.insight.validThroughOptional)}<input name="expires" type="date" defaultValue={replacing?.expires}/>
    </label>}
  </>
}

function Decide({thread}:{thread:Thread}) {
  const {structure} = thread.belief
  return <>
    <p>{thread.current.length ? 'The decision will track the current evidence and linked work.' :
      'No current evidence. Explain which assumptions justify acting now.'}</p>
    <label className="field">{i18n.t(strings.atlas.insight.whatHaveYouDecided)}<textarea name="choice" rows={2} required maxLength={900} defaultValue={thread.latest?.choice}/>
    </label>
    {structure.alternative && <div className="ins-note"><b>{i18n.t(strings.atlas.insight.alternatives)}</b><p>{structure.alternative}</p></div>}
    <label className="field">{i18n.t(strings.atlas.insight.whyThisChoice)}<textarea name="reason" rows={4} required maxLength={2000} placeholder={i18n.t(strings.atlas.insight.weighTheEvidenceAndTheAlternatives)}/>
    </label>
    <label className="field">{i18n.t(strings.atlas.insight.reconsiderWhen2)}<textarea name="trigger" rows={2} required maxLength={900} defaultValue={thread.latest?.trigger || structure.trigger}/>
    </label>
    <label className="field">{i18n.t(strings.atlas.insight.reviewOnOptional)}<input type="date" name="review" min={isoDay()}/>
    </label>
  </>
}

export function Refine({data,thread,mode,replacing,done}: Props) {
  const atlas = useAtlas()
  const [belief,set] = useState(thread.belief)
  const checking = mode==='Decision' && atlas.inventoryOpening && data.index.needsInventory(thread.belief.targets,thread.belief.systems)
  const [problem,setProblem] = useState('')
  const labels = {Structure:'Save structure',Evidence:replacing ? 'Replace evidence' : 'Save evidence',Decision:'Record decision',Outcome:'Record outcome'}
  function change(form: FormData): Document | undefined {
    const read = (key:string) => { const raw = form.get(key); return typeof raw === 'string' ? raw.trim() : '' }
    const base = entry(thread.thought.id)
    if (mode === 'Structure') return record('belief',{...belief,...base})
    if (mode === 'Decision') {
      const choice = read('choice'), reason = read('reason'), trigger = read('trigger')
      if (![choice,reason,trigger].every(hasText)) return
      const decision: Resolution = {...base, choice, reason, trigger, review:read('review'), basis:data.index.basis(thread)}
      return record('resolution',decision)
    }
    const finding = read('finding'), source = read('source')
    if (![finding,source].every(hasText)) return
    if (mode === 'Evidence') {
      const stance = read('stance')
      if (!oneOf(stances,stance)) return
      const evidence: Evidence = {...base,finding,source,stance,expires:read('expires'),supersedes:replacing?.id}
      return record('evidence',evidence)
    }
    const result = read('result')
    if (!oneOf(results,result) || !thread.latest) return
    const outcome: Outcome = {...base, finding, source, result, resolution:thread.latest.id}
    return record('outcome',outcome)
  }
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (checking || atlas.busy) return
    if (mode==='Structure' && belief===thread.belief) {done();return}
    const doc = change(new FormData(event.currentTarget))
    if (!doc) {setProblem('Fill each required field.');return}
    try {
      await atlas.commit(labels[mode], [doc])
      done()
    } catch { setProblem('The record could not be saved. Your changes are still here.') }
  }
  return <form className="stack ins-form" onSubmit={e => {void submit(e)}}>
    <h2>{mode}</h2>
    <details>
      <summary>{i18n.t(strings.atlas.insight.originalThought)}</summary>
      <p className="ins-literal">{thread.thought.body}</p>
    </details>
    {mode === 'Structure' ? <Structure data={data} original={thread.thought.body} belief={belief} set={set}/> :
      mode === 'Decision' ? <Decide thread={thread}/> : <Observation mode={mode} replacing={replacing}/>}
    {replacing && <p>{i18n.t(strings.atlas.insight.thePreviousObservationStaysInTheTimeline)}</p>}
    {problem && <p className="ins-warning" role="alert">{problem}</p>}
    <div className="ins-row ins-footer">
      <button type="submit" className="btn primary" disabled={checking || atlas.busy}><Check size={16}/>{checking ? i18n.t(strings.atlas.insight.checkingProviders) : labels[mode]}</button>
      <button type="button" className="btn ins-plain" onClick={done}>{i18n.t(strings.atlas.insight.cancel)}</button>
    </div>
  </form>
}
