import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useMemo, useRef, useState } from 'react'
import { ArrowRight, FileCheck2, FlaskConical, History, List, Scale, SlidersHorizontal } from 'lucide-react'
import { useAtlas } from '../context'
import { Modal } from '../shared'
import { checkScope } from '../systems/evidence'
import { isRelease } from '../strategy/model'
import { advance, conflict, draft, projectBoards, state, waiting, type Action, type Board } from './briefs'
import { record, type Understanding } from './records'
import { ExportBrief, ReviewResults, WorkForm, WorkHistory, type WorkMode } from './WorkForms'

interface WorkProps {
  all: Board[]; board: Board; data: Understanding; isDraft: boolean; initial: string
}
function WorkPlan({all,board,data,isDraft,initial}:WorkProps) {
  const atlas = useAtlas()
  const {plan,tasks,stale} = board
  const [selected,select] = useState(initial)
  const [readyOnly,filter] = useState(false)
  const [list,showList] = useState(false)
  const [mode,setMode] = useState<WorkMode>()
  const [error,setError] = useState('')
  const pane = useRef<HTMLElement>(null)
  const next = tasks.find(t => !t.accepted && !waiting(board,t).length)
  const task = tasks.find(t => t.id===selected) ?? next ?? tasks[0]
  const count = tasks.filter(t => t.accepted).length
  const ready = tasks.filter(t => state(all,board,t)==='Ready to claim')
  const research = plan.origin === 'Investigation'
  if (!task) return <p role="alert">{i18n.t(strings.atlas.insight.thisPlanHasNoSteps)}</p>
  const status = state(all,board,task)
  const other = conflict(all,board,task)
  const blocked = waiting(board,task)[0]
  const complete = count === tasks.length
  const submission = task.submission ?? task.accepted?.submission
  const issues = !research && !stale ? checkScope(atlas,data.index.tree.byId,task.id).rows.find(r => r.id===task.id)?.issues : undefined
  function form(section?: WorkMode) {
    if (pane.current) pane.current.scrollTop=0
    setMode(section)
    setError('')
  }
  function pick(id:string) {
    form()
    select(id)
    if (!isDraft) atlas.open('briefs',plan.id+'@'+id)
    showList(false)
  }
  const save = async (action?: Action) => {
    const changes = action ? advance(all,board,task,action) : []
    if (isDraft) changes.unshift(record('brief',plan))
    if (!changes.length) return
    const messages = {edit:'Updated brief',claim:'Claimed work',release:'Released claim',
      return:'Returned evidence',accept:'Accepted evidence',correct:'Requested changes'}
    await atlas.commit(action ? messages[action.type] : 'Saved work plan',changes)
    if (isDraft || initial !== task.id) atlas.open('briefs',plan.id+'@'+task.id)
    filter(false)
    select(task.id)
    form()
  }
  const chooseAgain = () => {
    if (research) atlas.open('knowledge',plan.subject)
    else if (plan.origin === 'Systems') atlas.go({view:'systems',target:plan.subject})
    else atlas.open('routes')
  }
  const decision = stale ? <button className="btn primary" onClick={chooseAgain}>{i18n.t(strings.atlas.insight.revisitDecision)}</button> :
    task.accepted ? next ?
      <button className="btn primary" onClick={() => pick(next.id)}>{i18n.t(strings.atlas.insight.next)} {next.name}<ArrowRight size={16}/></button> :
      <button className="btn primary" onClick={() => form('plan')}>{i18n.t(strings.atlas.insight.exportPlan)}</button> :
    task.submission ? <button className="btn primary" onClick={() => form('review')}>{i18n.t(strings.atlas.insight.reviewEvidence)}</button> :
    task.owner ? <button className="btn primary" onClick={() => form('return')}>{i18n.t(strings.atlas.insight.returnEvidence)}</button> :
    blocked ? <button className="btn primary" onClick={() => pick(blocked.id)}>{i18n.t(strings.atlas.insight.open)} {blocked.name}<ArrowRight size={16}/></button> :
    other ? <button className="btn primary" onClick={() => atlas.open('briefs',other.plan.id+'@'+task.id)}>{i18n.t(strings.atlas.insight.openExistingClaim)}</button> :
    <button className="btn primary" onClick={() => form('claim')}>{i18n.t(strings.atlas.insight.claimWork)}</button>
  const download = <button className="btn" onClick={() => form('export')}><FileCheck2 size={16}/>
    {task.accepted ? 'Export record' : 'Export brief'}</button>
  const worksheet = task.owner && !stale && !task.accepted && !task.submission
  const deps = tasks.filter(t => task.deps.includes(t.id))
  const unlocks = tasks.filter(t => t.deps.includes(task.id))
  const cancel = () => form()
  const saved = () => atlas.open('briefs','saved')
  const liveMode = !stale || mode==='export' || mode==='history' ? mode : undefined
  return <div className="ins-shell" data-list={list}>
    <section className="ins-list" aria-label={i18n.t(strings.atlas.insight.workPlan)}>
      <span className="eyebrow">{i18n.t(strings.atlas.insight.contribute)}</span>
      <h2>{i18n.t(strings.atlas.insight.workPlan)}</h2>
      <div className="ins-row ins-progress"><small>{count} {i18n.t(strings.atlas.insight.of)} {tasks.length} {i18n.t(strings.atlas.insight.accepted2)}</small>
        <progress value={count} max={tasks.length} aria-label={i18n.t(strings.atlas.insight.workAccepted)}/>
      </div>
      <div className="ins-tabs">
        <button aria-pressed={!readyOnly} onClick={() => filter(false)}>{i18n.t(strings.atlas.insight.path)} <small>{tasks.length}</small></button>
        <button aria-pressed={readyOnly} onClick={() => filter(true)}>{i18n.t(strings.atlas.insight.ready)} <small>{ready.length}</small></button>
      </div>
      <div className="ins-queue ins-steps">
        {(readyOnly ? ready : tasks).map(t => <button key={t.id} onClick={() => pick(t.id)} aria-current={t===task}>
          <i>{t.accepted ? '✓' : String(tasks.indexOf(t)+1).padStart(2,'0')}</i>
          <span><strong>{t.name}</strong>
            <small><span data-state={state(all,board,t)}>{state(all,board,t)}</span>
              {t.owner ? ' · '+t.owner.name : t.weeks ? ' · '+String(t.weeks)+' wk' : ''}
            </small>
          </span>
        </button>)}
        {readyOnly && !ready.length && <p>{i18n.t(strings.atlas.insight.noOpenClaimsCheckReviewsAndDependencies)}</p>}
      </div>
      <button className="btn ins-plain" onClick={saved}><History size={16}/>{i18n.t(strings.atlas.insight.savedPlans)} {all.length}</button>
      <button className="btn ins-mobile" onClick={() => showList(false)}>{i18n.t(strings.atlas.insight.back)}</button>
    </section>
    <article className="ins-paper" ref={pane}>
      {liveMode === 'history' ? <WorkHistory task={task} initial={plan.steps.find(s => s.id===task.id)?.checks ?? task.checks} cancel={cancel}/> :
        liveMode === 'export' || liveMode === 'plan' ? <ExportBrief all={all} board={board} task={task} whole={liveMode==='plan'} cancel={cancel}/> :
        liveMode ? <WorkForm key={task.id+liveMode} mode={liveMode} task={task} cancel={cancel} save={save}/> :
        <div className="stack ins-section ins-brief">
          <div className="ins-mobile ins-row">
            <button className="btn ins-plain" onClick={() => showList(true)}><List size={16}/>{i18n.t(strings.atlas.insight.workPlan2)} {tasks.length}</button>
            <button className="btn ins-plain push" onClick={saved}>{i18n.t(strings.atlas.insight.savedPlans2)}</button>
          </div>
          {stale && <p role="alert" className="ins-warning"><b>{i18n.t(strings.atlas.insight.staleWorkPlan)}</b> · {stale} {i18n.t(strings.atlas.insight.previousDecisionsAreReadOnly)}</p>}
          {plan.warning && <p className="ins-warning">{plan.warning}</p>}
          <details>
            <summary>{plan.origin} · {research ? 'One question' : String(task.weeks)+' weeks for this app'}</summary>
            <p>{plan.label} {i18n.t(strings.atlas.insight.revision)} {plan.revision}</p>
            <p>{task.path}</p>
            {plan.assumptions?.map(detail => <p key={detail}>{detail}</p>)}
            {task.providers.length>0 && <p>{i18n.t(strings.atlas.insight.possibleProviders)} {task.providers.join(', ')}</p>}
            <button className="btn" onClick={chooseAgain}>{research ? 'Open thought' : 'Revisit decision'}</button>
          </details>
          <div className="ins-row">
            <h1>{task.name}</h1>
            <span className="ins-state" data-state={status}>{status}</span>
          </div>
          {!!issues?.length && <p className="ins-warning">{i18n.t(strings.atlas.insight.contractChecks)} {issues.join(' · ')}</p>}
          <p className="ins-scope">{task.scope}</p>
          <div className="ins-commit ins-row">
            <div>{stale ? 'Historical record' : complete ? 'Plan complete · local review only' :
              task.owner ? <><b>{task.owner.name}</b> · {task.owner.type}<br/>{i18n.t(strings.atlas.insight.reviewer2)} {task.owner.reviewer}</> :
                blocked ? 'Waiting for acceptance' : other ? 'Already claimed on another path' : 'Planning only · no authority to build'}</div>
            {decision}
          </div>
          {task.feedback && <p className="ins-warning"><b>{task.owner?.reviewer} {i18n.t(strings.atlas.insight.requestedChanges2)}</b><br/>{task.feedback}</p>}
          {worksheet && <div className="ins-row">{download}<small className="muted">{i18n.t(strings.atlas.insight.downloadFor)} {task.owner?.name}{i18n.t(strings.atlas.insight.returnResultsHere)}</small></div>}
          <section className="ins-group">
            <div className="ins-row">
              <h3>{i18n.t(strings.atlas.insight.acceptanceChecks)}</h3>
              {!stale && !task.owner && <button className="btn ins-plain push" onClick={() => form('edit')}><SlidersHorizontal size={16}/>{i18n.t(strings.atlas.insight.editBrief)}</button>}
            </div>
            {submission ? <ReviewResults task={task} reply={submission}/> : task.checks.map((check,i) =>
              <div className="ins-check" key={i}><span>{i+1}</span><div>{check}</div></div>)}
            {task.accepted && <p>{i18n.t(strings.atlas.insight.acceptedBy)} {task.accepted.by} · {task.accepted.note}</p>}
          </section>
          <p className="ins-fine">{task.limits}</p>
          {deps.length>0 && <div className="ins-row"><span className="muted">{i18n.t(strings.atlas.insight.requires)}</span>
            {deps.map(t => <button key={t.id} className="btn ins-plain" onClick={() => pick(t.id)}>{t.accepted && '✓ '}{t.name}</button>)}
          </div>}
          {unlocks.length>0 && <div className="ins-row"><span className="muted">{i18n.t(strings.atlas.insight.unlocks)}</span>
            {unlocks.map(t => <button key={t.id} className="btn ins-plain" onClick={() => pick(t.id)}>{t.name}</button>)}
          </div>}
          <div className="ins-row">
            {isDraft && <button className="btn" disabled={atlas.busy} onClick={() => {
              void save().catch(() => setError('The work plan could not be saved.'))
            }}>{i18n.t(strings.atlas.insight.savePlan)}</button>}
            {!worksheet && !isDraft && download}
            {!stale && !research && <>
              <button className="btn" onClick={() => atlas.open('contracts',task.id)}><Scale size={16}/>{i18n.t(strings.atlas.insight.checkContracts)}</button>
              <button className="btn" onClick={() => atlas.open('simulate',task.id)}><FlaskConical size={16}/>{i18n.t(strings.atlas.insight.testAMock)}</button>
            </>}
            {!stale && task.owner && !task.accepted && <button className="btn ins-plain" onClick={() => form('release')}>{i18n.t(strings.atlas.insight.releaseClaim)}</button>}
            {task.history.length>0 && <button className="btn ins-plain" onClick={() => form('history')}><History size={16}/>{i18n.t(strings.atlas.insight.history)}</button>}
          </div>
          {error && <p role="alert" className="ins-warning">{error}</p>}
          <p className="ins-fine">{i18n.t(strings.atlas.insight.namesAndResultsAreSelfReportedClaimsAnd)}</p>
        </div>}
    </article>
  </div>
}

export function Contributors({data}:{data:Understanding}) {
  const atlas = useAtlas()
  const {world,focus} = atlas
  const {boards,unreadable} = useMemo(() => projectBoards(data,world),[data,world])
  const [key='',initial=''] = focus.split('@')
  const saved = key ? boards.find(b => b.plan.id===key) ??
    boards.find(b => !b.stale && b.plan.subject===key && !b.tasks.every(t => t.accepted && b.plan.origin==='Investigation')) :
    boards[0]
  const prepared = useMemo<{board?:Board; error?:string}>(() => {
    if (saved || !key || key==='saved') return {board:saved}
    try {
      const plan = draft(data,world,key)
      return {board:{plan,stale:'',tasks:plan.steps.map(step => ({...step,history:[]}))}}
    } catch (error) {return {error:error instanceof Error ? error.message : 'Could not prepare a plan.'}}
  },[saved,key,data,world])
  const {board,error} = prepared
  const belief = board?.plan.origin === 'Investigation' ? data.threads.get(board.plan.subject)?.belief : undefined
  const checking = atlas.inventoryOpening && board && data.index.needsInventory(
    belief?.targets ?? board.plan.steps.map(step => step.id), belief?.systems,
  )
  const options = [...data.index.docs.values()].filter(d => d.kind==='release' && isRelease(d.data) && data.index.tree.has(d.id))
  return <Modal className="ins-modal ins-wide" wide title={i18n.t(strings.atlas.insight.contributors)} subtitle={world.name} onClose={() => atlas.close()}>
    {checking ?
      <div className="stack ins-section" role="status" aria-busy="true">
        <h2>{i18n.t(strings.atlas.insight.checkingProviders)}</h2>
        <p>{i18n.t(strings.atlas.insight.readingRepository)}</p>
      </div> : board ? <WorkPlan key={saved ? board.plan.id : 'draft:'+key} all={boards} board={board} data={data} isDraft={!saved} initial={initial}/> :
      <div className="stack ins-section ins-saved">
        <span className="eyebrow">{i18n.t(strings.atlas.insight.contribute)}</span>
        <h1>{boards.length ? 'Saved work plans' : 'Start with a path'}</h1>
        {error && <p className="ins-warning" role="alert">{error}</p>}
        {unreadable > 0 && <p className="ins-warning">{unreadable} {i18n.t(strings.atlas.insight.invalidWorkRecordsInspectWorldHistory)}</p>}
        {boards.map(b => <button className="ins-jump" key={b.plan.id} onClick={() => atlas.open('briefs',b.plan.id)}>
          <span><b>{b.tasks.map(t => t.name).join(' → ')}</b>
            <small>{b.stale && 'Stale · '}{b.plan.origin} · {b.tasks.filter(t => t.accepted).length} {i18n.t(strings.atlas.insight.of)} {b.tasks.length} {i18n.t(strings.atlas.insight.accepted2)}{' · '}{new Date(b.plan.at).toLocaleString()}</small>
          </span><ArrowRight size={16}/>
        </button>)}
        <p>{i18n.t(strings.atlas.insight.chooseABuildPathOrAnOpenQuestion)}</p>
        <div className="ins-row">
          <button className="btn primary" onClick={() => atlas.open('routes')}>{i18n.t(strings.atlas.insight.comparePaths)}<ArrowRight size={16}/></button>
          <button className="btn" onClick={() => atlas.open('knowledge')}>{i18n.t(strings.atlas.insight.investigateAThought)}</button>
        </div>
        {options.length>0 && <label className="field">{i18n.t(strings.atlas.insight.planAnAppAndItsPrerequisites)}<select value="" onChange={e => atlas.open('briefs',e.target.value)}>
            <option value="" disabled>{i18n.t(strings.atlas.insight.chooseAnApp)}</option>
            {options.map(d => <option value={d.id} key={d.id}>{data.index.tree.byId.get(d.id)?.name}</option>)}
          </select>
        </label>}
      </div>}
  </Modal>
}
