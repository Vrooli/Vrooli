import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useState, type FormEvent } from 'react'
import { Copy, Download } from 'lucide-react'
import { useAtlas } from '../context'
import { uid } from '../model'
import { blankReply, parseReply, type Action, type Board, type Reply, type Task } from './briefs'
import { exportText } from './exports'

export type WorkMode = 'claim'|'edit'|'return'|'review'|'release'|'export'|'plan'|'history'
interface Base { task:Task; cancel:()=>void }
interface FormProps extends Base {
  mode: Exclude<WorkMode,'export'|'plan'|'history'>
  save: (action:Action)=>Promise<void>
}
const labels = {
  edit:['Edit brief','Save brief'], claim:['Claim work','Confirm claim'], release:['Release claim','Release claim'],
  return:['Return evidence','Save for review'], review:['Review evidence','Record decision'],
}

function ReturnFields({task,reply,set,paste,changePaste}:{
  task:Task; reply:Reply; set:(next:Reply)=>void; paste:string; changePaste:(text:string)=>void
}) {
  const [problem,setProblem] = useState('')
  const [show,setShow] = useState(task.owner?.type === 'Agent')
  function fill() {
    try {
      set(parseReply(task,paste))
      changePaste('')
      setProblem('')
      setShow(false)
    } catch(error) {setProblem(error instanceof Error ? error.message : 'Invalid reply.')}
  }
  return <>
    <small className="muted">{i18n.t(strings.atlas.insight.checkTheWorksheetTicketBeforeEnteringResults)}</small>
    <code>{task.ticket}</code>
    <details open={show} onToggle={e => setShow(e.currentTarget.open)}>
      <summary>{i18n.t(strings.atlas.insight.pasteAReplyFromAnAgent)}</summary>
      <label className="field">{i18n.t(strings.atlas.insight.agentReply)}<textarea aria-label={i18n.t(strings.atlas.insight.agentReply)} rows={5} spellCheck={false} maxLength={40000} value={paste} onChange={e => changePaste(e.target.value)}
          placeholder={i18n.t(strings.atlas.insight.pasteTheCompletedReplyObject)}/>
      </label>
      {problem && <p role="status" className="ins-warning">{problem}</p>}
      <button type="button" className="btn" onClick={fill}>{i18n.t(strings.atlas.insight.fillFromReply)}</button>
    </details>
    <label className="field">{i18n.t(strings.atlas.insight.whatChanged2)}<textarea name="summary" required value={reply.summary} rows={2} maxLength={500} onChange={e => set({...reply,summary:e.target.value})}/>
    </label>
    <label className="field">{i18n.t(strings.atlas.insight.howCanTheReviewerReplayIt)}<textarea name="replay" required value={reply.replay} rows={3} maxLength={900} onChange={e => set({...reply,replay:e.target.value})}/>
    </label>
    {reply.checks.map((check,i) => {
      const patch = (key:'result'|'evidence',value:string) =>
        set({...reply,checks:reply.checks.map((c,n) => n===i ? {...c,[key]:value} : c)})
      return <section key={i} className="ins-group stack">
        <b>{check.number}. {task.checks[i]}</b>
        <select name={'result'+String(i)} required value={check.result} onChange={e => patch('result',e.target.value)}
          aria-label={`Result ${check.number}`}>
          <option value="">{i18n.t(strings.atlas.insight.result)}</option><option value="Pass">{i18n.t(strings.atlas.insight.pass)}</option><option value="Fail">{i18n.t(strings.atlas.insight.fail)}</option>
        </select>
        <label className="field">{i18n.t(strings.atlas.insight.evidence)} {check.number}
          <textarea name={'evidence'+String(i)} required maxLength={500} value={check.evidence} rows={2}
            placeholder={i18n.t(strings.atlas.insight.observationOrArtifactReference)} onChange={e => patch('evidence',e.target.value)}/>
        </label>
      </section>
    })}
  </>
}

export function ReviewResults({task,reply}:{task:Task;reply:Reply}) {
  return <div className="stack">
    <div className="ins-note">
      <b>{reply.summary}</b>
      <p className="ins-literal">{i18n.t(strings.atlas.insight.replay)} {reply.replay}</p>
    </div>
    {reply.checks.map((v,i) => <div className="ins-check" key={v.number}>
      <span>{v.number}</span>
      <div>{task.checks[i]}
        <p><b data-state={v.result}>{v.result}</b> · {v.evidence}</p>
      </div>
    </div>)}
  </div>
}

export function WorkForm({mode,task,save,cancel}:FormProps) {
  const atlas = useAtlas()
  const [problem,setProblem] = useState('')
  const [reply,setReply] = useState(() => blankReply(task))
  const [paste,changePaste] = useState('')
  const failed = task.submission?.checks.some(check => check.result !== 'Pass')
  function next(form:FormData): Action {
    const read = (key:string) => {const value = form.get(key);return typeof value === 'string' ? value.trim() : ''}
    const note = read('note')
    switch(mode) {
      case 'edit': return {type:'edit',work:{scope:read('scope'),limits:read('limits'),
        checks:read('checks').split('\n').map(line => line.trim()).filter(Boolean)}}
      case 'claim': return {type:'claim',owner:{type:read('type') === 'Agent' ? 'Agent':'Person',name:read('name'),reviewer:read('reviewer')},ticket:uid()}
      case 'return': {
        if (paste.trim()) throw new Error('Fill from the pasted reply or clear it before saving.')
        return {type:'return',reply}
      }
      case 'release': return {type:'release',note}
      case 'review': return read('verdict') === 'accept' ? {type:'accept',note} : {type:'correct',note,ticket:uid()}
    }
  }
  async function submit(e:FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setProblem('')
    try {await save(next(new FormData(e.currentTarget)))}
    catch (error) {setProblem(error instanceof Error ? error.message : 'Cannot save this record.')}
  }
  return <form className="stack ins-form" onSubmit={e => {void submit(e)}}>
    <h2>{labels[mode][0]}</h2>
    <span className="muted">{task.name}</span>
    {mode === 'edit' && <>
      <label className="field">{i18n.t(strings.atlas.insight.scope)}<textarea name="scope" required maxLength={900} rows={4} defaultValue={task.scope}/></label>
      <label className="field">{i18n.t(strings.atlas.insight.limits)}<textarea name="limits" required maxLength={500} rows={2} defaultValue={task.limits}/></label>
      <label className="field">{i18n.t(strings.atlas.insight.acceptanceChecksOnePerLine)}<textarea name="checks" required maxLength={3207} rows={7} defaultValue={task.checks.join('\n')}/>
      </label>
      <p>{i18n.t(strings.atlas.insight.includeOnlyDetailsYouCanShareWithA)}</p>
    </>}
    {mode === 'claim' && <>
      <div className="ins-row">
        <label className="ins-radio"><input type="radio" name="type" value="Person" defaultChecked/>{i18n.t(strings.atlas.insight.person)}</label>
        <label className="ins-radio"><input type="radio" name="type" value="Agent"/>{i18n.t(strings.atlas.insight.myAgent)}</label>
      </div>
      <label className="field">{i18n.t(strings.atlas.insight.contributorOrAgentName)}<input name="name" autoComplete="off" required maxLength={80}/></label>
      <label className="field">{i18n.t(strings.atlas.insight.independentReviewer)}<input name="reviewer" required maxLength={80} defaultValue={atlas.prefs.reviewer}/>
      </label>
      <p>{i18n.t(strings.atlas.insight.theBriefLocksUntilYouReleaseTheClaim)}</p>
    </>}
    {mode === 'release' && <>
      <p>{i18n.t(strings.atlas.insight.thisReopensTheBriefAndExpiresTheCurrent)}</p>
      <label className="field">{i18n.t(strings.atlas.insight.reasonForRelease)}<textarea name="note" required maxLength={900} rows={3}/></label>
    </>}
    {mode === 'return' && <ReturnFields task={task} reply={reply} set={setReply} paste={paste} changePaste={changePaste}/>}
    {mode === 'review' && task.submission && <>
      <ReviewResults task={task} reply={task.submission}/>
      {failed && <p className="ins-warning">{i18n.t(strings.atlas.insight.aCheckFailedRequestACorrectionBeforeAcceptance)}</p>}
      <label className="field">{i18n.t(strings.atlas.insight.decisionBy)} {task.owner?.reviewer}
        <select name="verdict"><option value="correct">{i18n.t(strings.atlas.insight.requestChanges)}</option><option value="accept" disabled={failed}>{i18n.t(strings.atlas.insight.accept)}</option></select>
      </label>
      <label className="field">{i18n.t(strings.atlas.insight.reviewReason)}<textarea name="note" required maxLength={900} rows={3} placeholder={i18n.t(strings.atlas.insight.whatDidYouVerify)}/></label>
    </>}
    {problem && <p role="alert" className="ins-warning">{problem}</p>}
    <div className="ins-row ins-footer">
      <button type="submit" className="btn primary" disabled={atlas.busy}>{labels[mode][1]}</button>
      <button className="btn ins-plain" type="button" onClick={cancel}>{i18n.t(strings.atlas.insight.cancel)}</button>
    </div>
  </form>
}

export function ExportBrief({all,board,task,whole,cancel}:Base & {all:Board[];board:Board;whole:boolean}) {
  const [json,setJSON] = useState(task.owner?.type === 'Agent')
  const [result,setResult] = useState('')
  const text = exportText(all,board,task,whole,json)
  function download() {
    const url = URL.createObjectURL(new Blob([text],{type:json?'application/json':'text/markdown;charset=utf-8'}))
    const link = document.createElement('a')
    link.href = url
    link.download = 'atlas-'+(whole ? 'plan-'+board.plan.id : task.id)+(json?'.json':'.md')
    link.click()
    setTimeout(() => URL.revokeObjectURL(url),1000)
  }
  async function copy() {
    try {await navigator.clipboard.writeText(text);setResult('Copied')}
    catch {setResult('Select the preview and copy it manually.')}
  }
  return <div className="stack ins-form">
    <h2>{whole ? 'Export completed plan' : task.accepted ? 'Export record' : 'Export brief'}</h2>
    <p>{i18n.t(strings.atlas.insight.reviewNamesScopeAndFreeTextBeforeSharing)}</p>
    <div className="ins-tabs">
      <button aria-pressed={!json} onClick={() => {setResult('');setJSON(false)}}>{i18n.t(strings.atlas.insight.forAPerson)}</button>
      <button aria-pressed={json} onClick={() => {setResult('');setJSON(true)}}>{i18n.t(strings.atlas.insight.forAnAgent)}</button>
    </div>
    <textarea readOnly className="ins-preview" spellCheck={false} value={text} aria-label={i18n.t(strings.atlas.insight.briefPreview)}/>
    {result && <span role="status">{result}</span>}
    <div className="ins-row ins-footer">
      <button className="btn primary" onClick={download}><Download size={16}/>{json?'Download JSON':'Download Markdown'}</button>
      <button className="btn" onClick={() => {void copy()}}><Copy size={16}/>{i18n.t(strings.atlas.insight.copy)}</button>
      <button className="btn ins-plain" onClick={cancel}>{i18n.t(strings.atlas.insight.back)}</button>
    </div>
  </div>
}

export function WorkHistory({task,cancel,initial}:Base & {initial:string[]}) {
  let checks = initial
  const history = task.history.map(e => {
    if (e.action.type==='edit') checks = e.action.work.checks
    return {e,checks}
  })
  return <div className="stack">
    <h2>{i18n.t(strings.atlas.insight.history)}</h2>
    <ol className="ins-timeline">
      {history.reverse().map(({e,checks}) => <li key={e.id}>
        <small>{new Date(e.at).toLocaleString()}</small>
        {e.action.type === 'claim' && <p>{i18n.t(strings.atlas.insight.claimedBy)} {e.action.owner.name} {i18n.t(strings.atlas.insight.reviewer)} {e.action.owner.reviewer}</p>}
        {e.action.type === 'edit' && <p>{i18n.t(strings.atlas.insight.revisedBrief)} {e.action.work.scope}</p>}
        {e.action.type === 'return' && <ReviewResults task={{...task,checks}} reply={e.action.reply}/>}
        {e.action.type === 'release' && <p>{i18n.t(strings.atlas.insight.released)} {e.action.note}</p>}
        {e.action.type === 'correct' && <p>{i18n.t(strings.atlas.insight.requestedChanges)} {e.action.note}</p>}
        {e.action.type === 'accept' && <p>{i18n.t(strings.atlas.insight.accepted)} {e.action.note}</p>}
      </li>)}
    </ol>
    <button className="btn" onClick={cancel}>{i18n.t(strings.atlas.insight.backToBrief)}</button>
  </div>
}
