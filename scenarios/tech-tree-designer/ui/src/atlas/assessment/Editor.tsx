import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import {useState} from 'react'
import {Plus, X} from 'lucide-react'
import {useAtlas} from '../context'
import {uid} from '../model'

interface CheckReader {id:string; owner:string; operation:string; revision:string; joint:boolean}
interface Observation {
  scope?:{target:string; producer:string; operation:string; readers:CheckReader[]}
  readerId:string; revision:string; subject:string; environment:string; source:string; knownAt:string; expiresAt:string; result:string; detail:string
}
interface Criteria {id:string; producer:string; subject:string; operation:string; environment:string; coverage:string; readers:CheckReader[]; observations:Observation[]}

function fresh(joint:boolean): CheckReader {return {id:uid(),owner:'',operation:joint?'Joint operation':'',revision:'',joint}}
function record(value:unknown):value is Record<string,unknown>{
  return !!value && typeof value==='object' && !Array.isArray(value)
}
function readerFields(r:unknown){
  return record(r) && ['id','owner','operation','revision'].every(k=>typeof r[k]==='string')
    && (r.joint===undefined || typeof r.joint==='boolean')
}
function valid(value:unknown): value is Criteria {
  if(!record(value)||!['id','producer','operation','subject','environment','coverage'].every(k=>typeof value[k]==='string'))return false
  if(!Array.isArray(value.readers)||!value.readers.every(readerFields)||!Array.isArray(value.observations))return false
  return value.observations.every((o:unknown)=>record(o)&&
    ['readerId','revision','subject','environment','source','knownAt','expiresAt','result'].every(k=>typeof o[k]==='string') &&
    (o.detail===undefined||typeof o.detail==='string') &&
    (o.scope===undefined || (record(o.scope)&&Array.isArray(o.scope.readers)&&o.scope.readers.every(readerFields))))
}
export function CheckEditor({id,value,done}:{id:string;value:unknown;done:()=>void}){
  const {commit,busy}=useAtlas()
  const [draft,set]=useState<Criteria>(()=>valid(value)?value:{id,producer:'',subject:'',operation:'',environment:'',coverage:'partial',readers:[fresh(false),fresh(true)],observations:[]})
  const [error,setError]=useState('')
  const {readers,observations}=draft
  const complete=readers.length>0 && [draft.producer,draft.operation,draft.environment,draft.subject,...readers.flatMap(r=>[r.owner,r.operation,r.revision])].every(v=>v.trim())
  const scope={target:id,producer:draft.producer,operation:draft.operation,readers}
  function current(o:Observation){
    const pin=o.scope
    return pin?.target===id && pin.producer===draft.producer && pin.operation===draft.operation
      && o.subject===draft.subject && o.environment===draft.environment && pin.readers.length===readers.length
      && readers.every(r=>pin.readers.some(p=>p.id===r.id && p.owner===r.owner && p.operation===r.operation && p.revision===r.revision && p.joint===r.joint))
  }
  function update(reader:CheckReader,patch:Partial<CheckReader>){set({...draft,readers:readers.map(r=>r===reader?{...r,...patch}:r)})}
  function observe(o:Observation,patch:Partial<Observation>){set({...draft,observations:observations.map(r=>r===o?{...o,...patch}:r)})}
  if(value!==undefined&&!valid(value))return <p role="alert">{i18n.t(strings.atlas.assessment.malformedCheck)}</p>
  async function submit(){
    if(!complete){setError('Every producer and reader needs a name, operation and revision.');return}
    if(observations.some(o=>![o.expiresAt,o.knownAt].every(t=>Number.isFinite(Date.parse(t))&&/(?:Z|[+-]\d{2}:\d{2})$/.test(t))||Date.parse(o.expiresAt)<=Date.parse(o.knownAt))){
      setError('Expiry must be after the observation, with a time zone.');return
    }
    try {await commit('Revise release evidence',[{kind:'release-check',id,data:draft}]);done()}
    catch(e){setError(e instanceof Error?e.message:'Could not save this check')}
  }
  return <form onSubmit={e=>{e.preventDefault();void submit()}} className="stack check-edit">
    <label className="field">{i18n.t(strings.atlas.assessment.producer)}<input required value={draft.producer} onChange={e=>set({...draft,producer:e.target.value})}/></label>
    <label className="field">{i18n.t(strings.atlas.assessment.operation)}<input required value={draft.operation} onChange={e=>set({...draft,operation:e.target.value})}/></label>
    <label className="field">{i18n.t(strings.atlas.assessment.exactChangeOrBuildRevision)}<input required value={draft.subject} onChange={e=>set({...draft,subject:e.target.value})}/></label>
    <label className="field">{i18n.t(strings.atlas.assessment.environment)}<input required value={draft.environment} onChange={e=>set({...draft,environment:e.target.value})}/></label>
    {readers.map(reader=><div key={reader.id} className="stack check-reader">
      <div className="row"><b>{reader.joint?'Joint check':'Required reader'}</b>
        <button type="button" className="icon-btn push" aria-label={i18n.t(strings.atlas.assessment.removeReader)} onClick={()=>set({...draft,readers:readers.filter(r=>r!==reader),observations:observations.filter(o=>o.readerId!==reader.id)})}><X size={16}/></button></div>
      <input required aria-label={i18n.t(strings.atlas.assessment.owner)} placeholder={i18n.t(strings.atlas.assessment.owner)} value={reader.owner} onChange={e=>update(reader,{owner:e.target.value})}/>
      <input required aria-label={i18n.t(strings.atlas.assessment.requiredOperation)} placeholder={i18n.t(strings.atlas.assessment.operation)} value={reader.operation} onChange={e=>update(reader,{operation:e.target.value})}/>
      <input required aria-label={i18n.t(strings.atlas.assessment.readerRevision)} placeholder={i18n.t(strings.atlas.assessment.readerRevision)} value={reader.revision} onChange={e=>update(reader,{revision:e.target.value})}/>
      {observations.filter(o=>o.readerId===reader.id).map((o,i)=><div key={i} className="stack">
        {!current(o)&&<small className="fail">{i18n.t(strings.atlas.assessment.outdatedScope)}</small>}
        <small>{o.subject} · {o.revision} · {o.environment} · {o.knownAt}</small>
        <div className="row"><select required aria-label={i18n.t(strings.atlas.assessment.checkResult)} value={o.result} onChange={e=>observe(o,{result:e.target.value})}>
          <option value="">{i18n.t(strings.atlas.assessment.chooseAResult)}</option><option value="pass">{i18n.t(strings.atlas.assessment.pass)}</option><option value="fail">{i18n.t(strings.atlas.assessment.fail)}</option>
        </select><button type="button" className="icon-btn" aria-label={i18n.t(strings.atlas.assessment.removeObservation)} onClick={()=>set({...draft,observations:observations.filter(x=>x!==o)})}><X size={16}/></button></div>
        <input required aria-label={i18n.t(strings.atlas.assessment.evidenceReference)} placeholder={i18n.t(strings.atlas.assessment.evidenceReference)} value={o.source} onChange={e=>observe(o,{source:e.target.value})}/>
        <input aria-label={i18n.t(strings.atlas.assessment.evidenceDetail)} placeholder={i18n.t(strings.atlas.assessment.whatHappened)} value={o.detail} onChange={e=>observe(o,{detail:e.target.value})}/>
        <label className="field">{i18n.t(strings.atlas.assessment.expiresAtISO8601)}<input required placeholder={i18n.t(strings.atlas.assessment.label20300101T000000Z)} value={o.expiresAt} onChange={e=>observe(o,{expiresAt:e.target.value})}/></label>
      </div>)}
      <button type="button" className="btn" disabled={!complete} onClick={()=>set({...draft,observations:[...observations,{scope,readerId:reader.id,revision:reader.revision,subject:draft.subject,environment:draft.environment,knownAt:new Date().toISOString(),source:'',detail:'',expiresAt:'',result:''}]})}>{i18n.t(strings.atlas.assessment.recordObservation)}</button>
    </div>)}
    <div className="row"><button type="button" className="btn" onClick={()=>set({...draft,readers:[...readers,fresh(false)]})}><Plus size={15}/>{i18n.t(strings.atlas.assessment.reader)}</button><button type="button" className="btn" onClick={()=>set({...draft,readers:[...readers,fresh(true)]})}><Plus size={15}/>{i18n.t(strings.atlas.assessment.jointCheck)}</button></div>
    <label className="row"><input type="checkbox" checked={draft.coverage==='complete'} onChange={e=>set({...draft,coverage:e.target.checked?'complete':'partial'})}/>{i18n.t(strings.atlas.assessment.allRequiredReadersAreRepresented)}</label>
    {error&&<p role="alert">{error}</p>}
    <button className="btn primary" disabled={busy}>{i18n.t(strings.atlas.assessment.saveAssess)}</button>
  </form>
}
