import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import {ArrowRight, Download} from 'lucide-react'
import {useRef, useState} from 'react'
import {useAtlas} from '../context'
import {Modal} from '../shared'
import {contractFor, exportPacket, isFault, receiptFor, subject, type Receipt} from './evidence'
import {trail} from './graph'
import {example, faults, run, type Contract, type Fault} from './simulation'
import {usePlan} from './usePlan'
import './simulation.css'

function Trace({receipt}: {receipt: Receipt}) {
  const {events, request, writes} = run(receipt.contract,receipt.fault)
  return <>
    <div className="sys-sim-row">
      <strong data-outcome={receipt.result}>{receipt.result}</strong>
      <span>{i18n.t(strings.atlas.systems.r)}{receipt.revision} · {new Date(receipt.at).toLocaleString()}</span>
    </div>
    <ol>{events.map((event,i) => <li key={i}>{event}</li>)}</ol>
    <details><summary>{i18n.t(strings.atlas.systems.exampleRequest)} {writes} {writes === 1 ? 'write' : 'writes'}</summary>
      <pre>{JSON.stringify(request,null,2)}</pre></details>
  </>
}

function Fields({draft, patch}: {draft: Contract; patch: (changes: Partial<Contract>) => void}) {
  const text = (key: 'actor'|'operation'|'item'|'rule'|'owner'|'payload'|'required'|'provided', label: string) =>
    <label className="field">{label}
      <input maxLength={key === 'payload' ? 3000 : 300} value={draft[key]} onChange={e => patch({[key]:e.target.value})}/>
    </label>
  return <>
    <div className="sys-fields">{text('actor','Role')}{text('operation','Action label')}</div>
    <label className="field">{i18n.t(strings.atlas.systems.whenEvidenceIsMissing)}<select value={draft.guard ? 'hold' : 'continue'} onChange={e => patch({guard:e.target.value === 'hold'})}>
        <option value="continue">{i18n.t(strings.atlas.systems.continueAnyway)}</option><option value="hold">{i18n.t(strings.atlas.systems.holdTheRequest)}</option>
      </select>
    </label>
    <details open={draft.mode === 'reservation' || undefined}>
      <summary>{i18n.t(strings.atlas.systems.operationAndRetryPolicy)}</summary>
      {text('item','Subject')}{text('rule','Rule to check')}
      <label className="field">{i18n.t(strings.atlas.systems.onRetry)}<select value={draft.deduplicate ? 'once' : 'again'} onChange={e => patch({deduplicate:e.target.value === 'once'})}>
          <option value="once">{i18n.t(strings.atlas.systems.deduplicate)}</option><option value="again">{i18n.t(strings.atlas.systems.actAgain)}</option>
        </select>
      </label>
      {draft.mode === 'reservation' && <>
        <div className="sys-fields">{text('owner','Provider')}
          <label className="field">{i18n.t(strings.atlas.systems.startingCapacity)}<input type="number" min={0} max={999999} value={Number.isNaN(draft.capacity) ? '' : draft.capacity}
              onChange={e => patch({capacity:e.target.valueAsNumber})}/>
          </label>
        </div>
        {text('required','Required fields')}{text('provided','Provider fields')}{text('payload','Example request · JSON')}
      </>}
    </details>
  </>
}

export function Simulation({id, fixture}: {id: string; fixture: boolean}) {
  const atlas = useAtlas()
  const {docs, commit, busy, close, system, world, open} = atlas
  const {index, name} = usePlan()
  const path = trail(index,id)
  const saved = contractFor(id,docs,index)
  const prior = receiptFor(id,docs)
  const [draft,setDraft] = useState(() => fixture && saved.mode !== 'reservation' ?
    {...example(id,'reservation',system || saved.owner),revision:saved.revision} : saved)
  const [fault,setFault] = useState<Fault>(prior?.fault ?? 'normal')
  const [contractFirst,showContract] = useState(fixture)
  const [local,setLocal] = useState<Receipt>()
  const [error,setError] = useState('')
  const [checked,validate] = useState(false)
  const log = useRef<HTMLElement>(null)
  const receipt = local ?? prior
  if (!index.has(id)) return <Modal title={i18n.t(strings.atlas.systems.simulateApp)} onClose={close}><p>{i18n.t(strings.atlas.systems.chooseAPlacementInPlanFirst)}</p></Modal>
  const dirty = !saved.revision || Object.entries(saved).some(([key,value]) => Reflect.get(draft,key) !== value)
  const seat = draft.mode === 'handoff'
  const stale = !!receipt && (receipt.subject !== subject(atlas,index,draft) || fault !== receipt.fault)
  const trace = run(draft,fault)
  const invalid = trace.result === 'Blocked'
  const recorded = receipt && !stale ? run(receipt.contract,receipt.fault) : undefined
  const patch = (changes: Partial<Contract>) => {setDraft({...draft,...changes}); setError(''); validate(false)}
  const save = async (execute:boolean) => {
    if (invalid) {validate(true); return}
    const revision = saved.revision + (dirty ? 1 : 0)
    const contract = {...draft, revision}
    const changes = dirty ? [{kind:'contract',id,data:contract}] : []
    const previous = receipt ? {...receipt, previous:undefined} : undefined
    const trial: Receipt = {
      id, revision, at:new Date().toISOString(), fault, result:trace.result, previous,
      subject:subject(atlas,index,contract), contract,
    }
    try {
      if (world.id === 'scale') setLocal(trial)
      else {
        const description = execute ? 'Simulated ' + name(id) + ' · ' + trace.result : 'Revised contract · ' + name(id)
        await commit(description, execute ? [...changes, {kind:'simulation',id,data:trial}] : changes)
      }
      setDraft(contract)
      setError('')
      if (execute) requestAnimationFrame(() => log.current?.scrollIntoView({block:'nearest'}))
    } catch (error) {setError(error instanceof Error ? error.message : 'Could not save this run.')}
  }
  const preview = <section className="sys-example" key="preview">
    <div className="sys-sim-row"><small className="eyebrow">{i18n.t(strings.atlas.systems.interactiveSketch)}</small>{i18n.t(strings.atlas.systems.simulatedNoLiveChanges)}</div>
    <div className="sys-screen">
      <div className="sys-sim-row"><b>{path[1]?.name ?? name(id)}</b>{draft.actor}</div>
      <div className="sys-stage">
        <span>{seat ? 'Remote session' : path[2]?.name ?? name(id)}</span>
        <h2>{draft.item}</h2>
        {seat && <div className="sys-actors">
          <div><b>{i18n.t(strings.atlas.systems.a)}</b>{i18n.t(strings.atlas.systems.learnerA)}</div><ArrowRight size={22}/><div><b>{i18n.t(strings.atlas.systems.b)}</b>{i18n.t(strings.atlas.systems.learnerB)}</div>
        </div>}
        <strong role="status" data-outcome={recorded?.result}>
          {recorded ? (recorded.result === 'Counterexample' ? 'Unsafe · ' : '') + (recorded.events[recorded.events.length-1] ?? '') :
            seat ? 'Learner A has control' : 'Awaiting request'}
        </strong>
      </div>
      <label className="field">{seat ? 'Revocation' : 'Test condition'}
        <select value={fault} onChange={e => {if (isFault(e.target.value)) setFault(e.target.value); validate(false)}}>
          {Object.entries(faults).map(([code,title]) =>
            <option key={code} value={code}>{seat && code === 'normal' ? 'Receipt confirmed' :
              seat && code === 'missing' ? 'Receipt lost' : title}</option>)}
        </select>
      </label>
      {invalid && <p data-outcome="Blocked">{trace.events[trace.events.length-1]}</p>}
      <button className="btn primary sys-run" disabled={busy || invalid} onClick={() => void save(true)}>
        {draft.operation.trim() || 'Run preview'}
      </button>
    </div>
    <p>{seat ? 'Try losing the receipt, then change the rule and replay the transfer.' :
      'Test the proposed behavior before relying on this provider.'} {world.id === 'scale' ? 'This run stays in memory.' : 'Running saves this contract and result in the current world.'}</p>
    <div className="row">
      {index.get(id)?.kind === 'app' && <button className="btn" onClick={() => open('contracts',id)}>{i18n.t(strings.atlas.systems.checkReleaseScope)}</button>}
      {path.some(t => t.id === 'seat-handoff') && <button className="btn" onClick={() => open('assessment',id)}>{i18n.t(strings.atlas.systems.testAFieldChange)}</button>}
    </div>
  </section>
  const spec = <section key="contract" className="sys-spec">
    <div className="sys-sim-row"><small className="eyebrow">{i18n.t(strings.atlas.systems.draftContract)}</small>
      {dirty ? saved.revision ? 'Edited · unsaved' : 'Suggested · editable' : `Saved · r${saved.revision}`}</div>
    <h3>{draft.rule}</h3>
    <label className="field">{i18n.t(strings.atlas.systems.operationModel)}<select value={draft.mode} onChange={e => {
        const mode = e.target.value
        if (mode === 'review' || mode === 'handoff' || mode === 'reservation') {
          patch(mode === saved.mode && saved.revision ? saved :
            {...example(id,mode,system || draft.owner), revision:saved.revision})
        }
      }}>
        <option value="handoff">{i18n.t(strings.atlas.systems.controlHandoff)}</option><option value="review">{i18n.t(strings.atlas.systems.requestApproval)}</option>
        <option value="reservation">{i18n.t(strings.atlas.systems.reservation)}</option>
      </select>
    </label>
    <Fields draft={draft} patch={patch}/>
    <p>{seat ? 'Input · seat, learners and revocation receipt' : draft.mode === 'reservation' ?
      'Input · request ID, units and required fields' : 'Input · item and verification status'}<br/>{i18n.t(strings.atlas.systems.providerBindingUnverified)}</p>
    <div className="row">
      <button className="btn" onClick={() => validate(true)}>{i18n.t(strings.atlas.systems.validate)}</button>
      {world.id !== 'scale' && <button className="btn" disabled={!dirty || invalid || busy} onClick={() => void save(false)}>{i18n.t(strings.atlas.systems.saveContract)}</button>}
    </div>
    {checked && <p role="status">{invalid ? trace.events[trace.events.length-1] :
      'Inputs match this model. Run the preview to observe the outcome.'}</p>}
    {error && <p role="alert" data-outcome="Blocked">{error}</p>}
    <section className="sys-log" aria-label={i18n.t(strings.atlas.systems.validationTrace)} ref={log}>
      <div className="sys-sim-row">
        <small className="eyebrow">{i18n.t(strings.atlas.systems.localValidation)}</small>
        {receipt && <button onClick={() => exportPacket('atlas-operation-' + id,{
          format:'atlas-operation/1',executionAuthorized:false,receipt,
          trace:run(receipt.contract,receipt.fault),stale,
        })}>{i18n.t(strings.atlas.systems.exportRun)} <Download size={15}/></button>}
      </div>
      {stale && <p className="sys-warning">{i18n.t(strings.atlas.systems.previousRunDraftConditionOrContextChangedRun)}</p>}
      {receipt ? <Trace receipt={receipt}/> : <p>{i18n.t(strings.atlas.systems.runThePreviewToSeeEachStepAnd)}</p>}
      {receipt?.previous && <details><summary>{i18n.t(strings.atlas.systems.comparePreviousRunR)}{receipt.previous.revision}</summary>
        <Trace receipt={receipt.previous}/></details>}
    </section>
  </section>
  return <Modal title={name(id)} subtitle={'Proposed app · ' + path.slice(0,-1).map(t => t.name).join(' / ')} wide onClose={close}>
    <div className="sys-simulation">
      <div className="sys-segment" role="group" aria-label={i18n.t(strings.atlas.systems.startWith)}>
        <button aria-pressed={!contractFirst} onClick={() => showContract(false)}>{i18n.t(strings.atlas.systems.previewFirst)}</button>
        <button aria-pressed={contractFirst} onClick={() => showContract(true)}>{i18n.t(strings.atlas.systems.contractFirst)}</button>
      </div>
      <div className="sys-sim-grid" data-mode={contractFirst ? 'contract' : 'preview'}>
        {contractFirst ? [spec,preview] : [preview,spec]}
      </div>
    </div>
  </Modal>
}
