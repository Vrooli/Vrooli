import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { PlanFindingSeverity, type PlannedScenario } from '@vrooli/proto-types/tech-tree-designer/v1/planning/planning_pb'
import { ArrowRight, Check, FileCode2, FilePlus2, Play, Plus, Save, Trash2 } from 'lucide-react'
import { useState } from 'react'

import { planningClient } from '../../api/techTree'
import { useAtlas } from '../context'
import { uid } from '../model'
import { Modal } from '../shared'
import { content, pinned, reviews } from './client'
import { Back, Problem } from './controls'

type EditorState = { path:string; text:string; fresh?:boolean }
function example(slug:string):EditorState {
  const name = slug.replace(/-/g,'_')
  return {
    path:slug+'/v1/api/service.proto',fresh:true,
    text:`syntax = "proto3";

// @stability experimental
package vrooli.${name}.v1.api;

option go_package = "github.com/vrooli/vrooli/packages/proto/gen/go/${slug}/v1/api;api_v1";

message Request {
  string id = 1;
}
`,
  }
}

function Create({cancel}:{cancel:()=>void}) {
  const {go} = useAtlas()
  const [slug,setSlug] = useState('')
  const [name,setName] = useState('')
  const [sector,setSector] = useState('')
  const [tier,setTier] = useState('')
  const create = useMutation({
    mutationFn:() => planningClient.createPlannedScenario({slug,displayName:name,sector,tier,targetStability:'experimental'}),
    onSuccess:scenario => go({panel:'proposals',focus:'contracts/'+scenario.slug},true),
  })
  return <form className="stack" onSubmit={event => {event.preventDefault();create.mutate()}}>
    <h3>{i18n.t(strings.atlas.review.planAScenario)}</h3>
    <label className="field">{i18n.t(strings.atlas.review.displayName)}<input value={name} required placeholder={i18n.t(strings.atlas.review.seatHandoff)} onChange={e => setName(e.target.value)}/></label>
    <label className="field">{i18n.t(strings.atlas.review.slug)}<input value={slug} required pattern="[a-z][a-z0-9\-]*" placeholder={i18n.t(strings.atlas.review.seatHandoff2)} onChange={e => setSlug(e.target.value)}/></label>
    <div className="row rv-pair">
      <label className="field">{i18n.t(strings.atlas.review.sector)}<input value={sector} onChange={e => setSector(e.target.value)}/></label>
      <label className="field">{i18n.t(strings.atlas.review.tier)}<input value={tier} onChange={e => setTier(e.target.value)}/></label>
    </div>
    <Problem error={create.error}/>
    <div className="rv-actions row">
      <button type="button" className="btn" onClick={cancel}>{i18n.t(strings.atlas.review.cancel)}</button>
      <button type="submit" className="btn primary push" disabled={create.isPending}>{i18n.t(strings.atlas.review.createScenario)}</button>
    </div>
  </form>
}

export function Contracts() {
  const {close,focus,go} = useAtlas()
  const [create,setCreate] = useState(false)
  const slug = focus.split('/')[1] ?? ''
  const result = useQuery({
    queryKey:['planned-contracts',slug],
    queryFn:async ({signal}) => slug
      ? [await planningClient.getPlannedScenario({slug},{signal})]
      : (await planningClient.listPlannedScenarios({},{signal})).scenarios,
    gcTime:0,retry:false,
  })
  if (slug && result.data?.[0]) return <Contract scenario={result.data[0]}/>
  return <Modal title={i18n.t(strings.atlas.review.plannedContracts)} subtitle="Experimental proto files" className="rv-modal" onClose={close}>
    <Back/>
    <Problem error={result.error} retry={() => {void result.refetch()}}/>
    {result.isPending && <p role="status">{i18n.t(strings.atlas.review.loadingPlannedScenarios)}</p>}
    {create ? <Create cancel={() => setCreate(false)}/> : result.data && <div className="stack">
      <p>{i18n.t(strings.atlas.review.writeAndValidateAContractBeforeTheScenario)}</p>
      {result.data.map(scenario => <button key={scenario.slug} className="rv-queue-item"
        onClick={() => go({panel:'proposals',focus:'contracts/'+scenario.slug})}>
        <FileCode2 size={18}/><span><strong>{scenario.displayName}</strong><small>{scenario.slug} · {scenario.files.length} {i18n.t(strings.atlas.review.files)}</small></span>
        <ArrowRight size={16} className="push"/>
      </button>)}
      <button className="btn primary" onClick={() => setCreate(true)}><Plus size={17}/>{i18n.t(strings.atlas.review.newPlannedScenario)}</button>
    </div>}
  </Modal>
}

function Contract({scenario}:{scenario:PlannedScenario}) {
  const cache=useQueryClient()
  const {world,go,close,notify} = useAtlas()
  const {slug,files} = scenario
  const [file,setFile]=useState<EditorState>(()=>files[0] ?? example(slug))
  const [deleting,setDeleting]=useState(false)
  const [exit,setExit]=useState<() => void>()
  const current=files.find(f => f.path===file.path)
  const dirty=file.fresh || file.text!==current?.text
  const leave=(next:()=>void) => {
    if (dirty) setExit(() => next)
    else next()
  }
  const check=useMutation({
    mutationFn:()=>planningClient.validatePlannedScenario({slug}),
  })
  function update(next:EditorState) {
    setFile(next)
    setDeleting(false)
    setExit(undefined)
    check.reset()
  }
  const save=useMutation({
    mutationFn:async (remove:boolean)=>{
      if (remove) await planningClient.deletePlannedProtoFile({slug,path:file.path})
      else await planningClient.putPlannedProtoFile({slug,path:file.path,text:file.text})
      return planningClient.getPlannedScenario({slug})
    },
    onSuccess:result=>{
      cache.setQueryData(['planned-contracts',slug],[result])
      update(result.files.find(f => f.path===file.path) ?? result.files[0] ?? example(slug))
      notify('Planned contracts updated.')
    },
  })
  const propose=useMutation({
    mutationFn:async ()=>{
      const entries=[]
      for(const source of files){
        const path='packages/proto/schemas/'+(source.path.startsWith(slug+'/')?source.path:slug+'/'+source.path)
        const base=await content(path)
        entries.push({path,text:source.text,baseDigest:base.baseDigest,baseMode:base.baseMode})
      }
      return reviews.reviseProposal({
        requestId:uid(),id:uid(),worldId:world.id,worldRevision:world.revision,
        title:scenario.displayName+' · Protocols',
        rationale:'Planned interface for '+scenario.displayName+'.',
        acceptance:'Compile the selected contracts and verify generated clients before use.',
        entries,
      })
    },
    onSuccess:p=>go({panel:'proposals',focus:pinned(p.summary)}),
  })
  const busy=propose.isPending || check.isPending || save.isPending
  return <Modal title={scenario.displayName} subtitle={slug+' · Planned contracts'} className="rv-modal" wide onClose={() => leave(close)}>
    <Back cancel={() => leave(() => go({panel:'proposals',focus:'contracts'}))}/>
    <div className="rv-columns">
      <div className="stack">
        <div className="eyebrow">{i18n.t(strings.atlas.review.files2)} {files.length}</div>
        <div className="rv-list">
          {files.map(f=><button key={f.path} aria-pressed={!file.fresh && f.path===file.path}
            disabled={busy} onClick={() => leave(() => update(f))}><FileCode2 size={16}/>{f.path}</button>)}
        </div>
        <button className="btn" disabled={busy || file.fresh} onClick={() => update({...example(slug),path:slug+'/v1/api/'})}><FilePlus2 size={16}/>{i18n.t(strings.atlas.review.addFile)}</button>
        <p>{i18n.t(strings.atlas.review.editingASharedPlannedScenarioAffectsItsPlanned)}</p>
      </div>
      <div className="stack">
        <label className="field">{i18n.t(strings.atlas.review.schemaPath)}<input value={file.path} disabled={!file.fresh || busy}
          onChange={e => update({...file,path:e.target.value})}/></label>
        <label className="field">{i18n.t(strings.atlas.review.protocolBufferSource)}<textarea className="rv-code" value={file.text} disabled={busy}
          onChange={e => update({...file,text:e.target.value})} spellCheck={false} rows={14}/></label>
        {file.fresh && current && <div className="rv-error">{i18n.t(strings.atlas.review.thisPathAlreadyExistsChooseANewPath)}</div>}
        {check.data && <div role="status" className="stack">
          <div className={check.data.passed?'row rv-good':'rv-error'}>{check.data.passed && <Check size={16}/>}{check.data.passed?'Contracts compiled':'Validation failed'}</div>
          {check.data.findings.map((f,i)=><div key={i} className={f.severity===PlanFindingSeverity.ERROR?'rv-error':'rv-warn'}><strong>{f.location}</strong> · {f.message} {f.suggestion}</div>)}
        </div>}
      </div>
    </div>
    <Problem error={check.error ?? save.error ?? propose.error}/>
    <div className="rv-actions row">
      {exit || deleting ? <>
        <span>{exit?'Discard unsaved edits?':'Remove this planned file?'}</span>
        <button className="btn push" onClick={() => {setExit(undefined);setDeleting(false)}}>{i18n.t(strings.atlas.review.keepEditing)}</button>
        <button className="btn" disabled={busy} onClick={() => exit ? exit() : save.mutate(true)}>{exit?'Discard':'Remove'}</button>
      </> : <>
        {!file.fresh && <button type="button" className="icon-btn" aria-label={i18n.t(strings.atlas.review.removePlannedFile)} onClick={() => setDeleting(true)} disabled={busy}><Trash2 size={16}/></button>}
        <span className="push"/>
        <button className="btn" disabled={busy || dirty} onClick={() => check.mutate()}><Play size={15}/>{i18n.t(strings.atlas.review.validate)}</button>
        {dirty ? <button className="btn primary" disabled={busy || (file.fresh && !!current) || !file.path.endsWith('.proto')} onClick={() => save.mutate(false)}>
          <Save size={15}/>{i18n.t(strings.atlas.review.saveFile)}</button> :
          <button className="btn primary" disabled={busy || !check.data?.passed} onClick={() => propose.mutate()}>{i18n.t(strings.atlas.review.createProposal)}<ArrowRight size={16}/></button>}
      </>}
    </div>
  </Modal>
}
