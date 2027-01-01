import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useEffect, useMemo, useState } from 'react'
import { createClient } from '@connectrpc/connect'
import { useQuery } from '@tanstack/react-query'
import { AssessmentService, type AssessReleaseResponse } from '@vrooli/proto-types/tech-tree-designer/v1/assessment/assessment_pb'
import { ArrowRight, Download, FlaskConical, GitCompare, ShieldCheck, TriangleAlert } from 'lucide-react'
import { transport } from '../../api/client'
import { Modal } from '../shared'
import { useAtlas } from '../context'
import { download } from '../download'
import { hierarchy } from '../plan/hierarchy'
import { messageOf } from '../useWorkspace'
import { CheckEditor } from './Editor'
import './checks.css'

const client=createClient(AssessmentService,transport)
const variants = [
  ['current','Current reply'], ['proposed','Add handoff_id'],
  ['wrong_target','Wrong device'], ['unrelated','Unrelated field']
]
interface TestRun {
  web_console_share:{status:number};device_control_attach:{status:number; if_relay_copied_all_fields:number}
  experimental_device_control_attach:{status:number};reply_changes:Record<string, string>
}
interface Study {runs:Record<string,TestRun>; graph:{nodes:number;edges:number;allErrors:number;computedAt:string}}
function isStudy(value:unknown):value is Study{
  const record=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==='object'&&!Array.isArray(x)
  if(!record(value)||!record(value.graph)||!record(value.runs)) return false
  const {nodes,edges,allErrors,computedAt}=value.graph
  if(![nodes,edges,allErrors].every(Number.isInteger)||typeof computedAt!=='string') return false
  const runs=value.runs
  return variants.every(([key])=>{
    const run=key&&runs[key]
    if(!record(run)||!record(run.reply_changes)) return false
    return [run.web_console_share,run.device_control_attach,run.experimental_device_control_attach].every(
      reader=>record(reader)&&Number.isInteger(reader.status))
  })
}
function Recorded({report}:{report:AssessReleaseResponse}){
  const [variant,set]=useState('proposed')
  const receipt:unknown=JSON.parse(report.replayJson)
  if(!isStudy(receipt)) return <p role="alert">{i18n.t(strings.atlas.assessment.invalidReceipt)}</p>
  const test = receipt.runs[variant]
  if (!test) return null
  const {web_console_share:web,device_control_attach:device,experimental_device_control_attach:reader}=test
  const expected=variant==='wrong_target'?403:200
  return <section className="stack reader-example">
    <div className="row"><FlaskConical size={18}/><h3>{i18n.t(strings.atlas.assessment.oneReplyTwoReaders)}</h3></div>
    <p>{i18n.t(strings.atlas.assessment.agentManagerAuthorizesATurnWebConsoleRelays)}</p>
    <div className="reader-switch">{variants.map(([code,label])=><button key={code} aria-pressed={variant===code} onClick={()=>set(code??'proposed')}>{label}</button>)}</div>
    <div className="reader-wire">
      <span className="eyebrow">{i18n.t(strings.atlas.assessment.agentManagerAuthorization)}</span>
      <code>{Object.keys(test.reply_changes).length ? JSON.stringify(test.reply_changes,null,2) : 'Five original fields'}</code>
      <div className="reader-flow" key={variant}>
        {[[web.status,'Web Console','Share device'],[device.status,'Device Control','Attach agent']].map(([status,label,op])=>
          <div key={label}><b>{label}</b><span>{op}</span><strong className={status===expected?'ok':'fail'}>{i18n.t(strings.atlas.assessment.hTTP)} {status}</strong></div>)}
      </div>
      <div className="reader-patch"><GitCompare size={17}/><span>{i18n.t(strings.atlas.assessment.revisedAttachReader)}</span><ArrowRight size={15}/><b>{i18n.t(strings.atlas.assessment.hTTP)} {reader.status}</b></div>
    </div>
    <p aria-live="polite">{variant==='current'?'Both readers accept the reference reply.':variant==='wrong_target'?'Both reject a different device, including after the change.':variant==='unrelated'?'The new reader still refuses unrelated fields. The change is specific.':`Sharing succeeds but drops the new field. Forwarding every field also fails at the share reader (HTTP ${device.if_relay_copied_all_fields}).`}</p>
    <small className="muted">{i18n.t(strings.atlas.assessment.capturedGraph)} {receipt.graph.nodes} {i18n.t(strings.atlas.assessment.apps)} {receipt.graph.edges} {i18n.t(strings.atlas.assessment.imports)} {receipt.graph.allErrors} {i18n.t(strings.atlas.assessment.extractionErrors)} {new Date(receipt.graph.computedAt).toLocaleDateString()}</small>
  </section>
}

function Verdict({report}:{report:AssessReleaseResponse}){
  const supported=report.outcome==='supported'
  return <div className="stack verdict" data-result={report.outcome}>
    <div className="row">{supported?<ShieldCheck size={21}/>:<TriangleAlert size={21}/>}<h3>{report.replayJson?'Producer alone':'Declared scope'} · {report.outcome}</h3></div>
    <b>{report.subject}</b>
    <p>{report.next}</p>
    <div className="eyebrow">{report.coverage} {i18n.t(strings.atlas.assessment.coverage)}</div>
    {report.readers.map(r=><details key={r.reader?.id}>
      <summary>{r.reader?.owner} · {r.reader?.operation} <b>{r.state}</b></summary>
      <code>{r.reader?.revision}</code>
      {r.considered.map((o,i)=><p key={i}>{o.source} · {o.result} · {o.detail}</p>)}
      {r.excluded.map((o,i)=><p key={i}>{i18n.t(strings.atlas.assessment.excluded)} {o.source} · {o.revision} · {o.environment} · {o.expiresAt}</p>)}
    </details>)}
    {report.limitations.map(text=><small key={text}>{text}</small>)}
    <details><summary>{i18n.t(strings.atlas.assessment.evidenceReference)}</summary><code>{report.receiptSha256}</code><p>{report.operation}</p><p>{report.environment}</p>{report.asOf&&<p>{report.asOf}</p>}</details>
    <button className="btn" onClick={()=>download('atlas-release-'+report.target,report)}><Download size={15}/>{i18n.t(strings.atlas.assessment.exportAssessment)}</button>
  </div>
}

export default function Assessment(){
  const atlas=useAtlas()
  const {world,focus,target,tiles,close,docs,links,systems}=atlas
  const [filter,find]=useState('')
  const tree=hierarchy({tiles,links,systems})
  const id=focus||target
  const [tile,set]=useState(id || tiles.find(t=>t.kind==='app')?.id || '')
  const [recorded,switchMode]=useState(world.id==='scale'||!id||id==='seat-handoff'||tree.byId.get(id)?.parent==='seat-handoff')
  const choices=useMemo(()=>{
    const options=[]
    const active=tree.byId.get(tile)
    if(active) options.push(active)
    const needle=filter.trim().toLowerCase()
    for(const t of tiles){
      if(t.id===tile||!tree.has(t.id))continue
      if(!needle||t.name.toLowerCase().includes(needle)||t.id.toLowerCase().includes(needle))options.push(t)
      if(options.length>=200)break
    }
    return options
  },[filter,tiles,tile,tree])
  const [cutoff,asOf]=useState('')
  const [edit,show]=useState(false)
  const scope=recorded?{}:{worldId:world.id, revision:world.revision, target:tile,asOf:cutoff?new Date(cutoff).toISOString():''}
  const query=useQuery({queryKey:['assessment',scope],queryFn:({signal})=>client.assessRelease(scope,{signal}),enabled:recorded||!!tile,retry:false,refetchInterval:recorded||cutoff?false:30000})
  useEffect(()=>{show(false)},[tile,recorded])
  const report=query.data
  return <Modal wide title={i18n.t(strings.atlas.assessment.canTheProducerShipAlone)} subtitle={recorded?'Recorded experiment · no live operation':`${world.name} · revision ${world.revision}`} onClose={close}>
    <div className="reader-switch assessment-tabs">
      <button onClick={()=>switchMode(true)} aria-pressed={recorded}>{i18n.t(strings.atlas.assessment.seatHandoffReplay)}</button>
      {world.id!=='scale'&&<button onClick={()=>switchMode(false)} aria-pressed={!recorded}>{i18n.t(strings.atlas.assessment.checkThisWorld)}</button>}
    </div>
    {query.error&&<p role="alert">{messageOf(query.error)} <button className="btn" onClick={()=>void query.refetch()}>{i18n.t(strings.atlas.assessment.retry)}</button></p>}
    {query.isLoading&&<p role="status">{i18n.t(strings.atlas.assessment.checkingEvidence)}</p>}
    <div className="assessment-grid">
      {recorded?report&&<Recorded report={report}/>:<div className="stack">
        {tiles.length>200&&<label className="field">{i18n.t(strings.atlas.assessment.searchTargets)}<input value={filter} onChange={e=>find(e.target.value)}/></label>}
        <label className="field">{i18n.t(strings.atlas.assessment.planTarget)}<select value={tile} onChange={e=>set(e.target.value)}>{choices.map(t=><option key={t.id} value={t.id}>{t.name}</option>)}</select></label>
        {tile&&<><label className="field">{i18n.t(strings.atlas.assessment.evidenceKnownByLeaveBlankForNow)}<input type="datetime-local" value={cutoff} onChange={e=>asOf(e.target.validity.valid?e.target.value:'')}/></label>
          {edit?<CheckEditor key={tile} id={tile} value={docs.find(d=>d.kind==='release-check'&&d.id===tile)?.data} done={()=>show(false)}/>:
            <button className="btn primary" onClick={()=>show(true)}>{i18n.t(strings.atlas.assessment.editReadersEvidence)}</button>}</>}
        {!tile&&<p>{i18n.t(strings.atlas.assessment.chooseAWorldWithAPlanTarget)}</p>}
      </div>}
      {report&&<Verdict report={report}/>}
    </div>
  </Modal>
}
