import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useMutation, useQuery } from '@tanstack/react-query'
import type { Proposal } from '@vrooli/proto-types/tech-tree-designer/v1/review/review_pb'
import { ArrowRight, FilePlus2, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'

import { useAtlas } from '../context'
import { uid } from '../model'
import { Modal } from '../shared'
import { content, pinned, reviews } from './client'
import { Back, EntryLabel, Problem } from './controls'

interface DraftEntry {
  path: string
  text?: string
  baseDigest: string
  baseMode: string
  remove?: boolean
  requires: string[]
}

interface EditorProps {
  proposal?: Proposal
  cancel?: () => void
}

function FileEditor({entry, proposal, update, discard, previous}: {
  entry:DraftEntry
  proposal?:Proposal
  update:(entry:DraftEntry)=>void
  discard:()=>void
  previous:DraftEntry[]
}) {
  const authored = entry.path.startsWith('atlas/')
  const current = useQuery({
    queryKey:['amend-entry',proposal?.summary?.id,proposal?.summary?.revision,entry.path],
    queryFn: ({signal}) => content(entry.path,proposal,false,signal),
    enabled: entry.text===undefined && !entry.remove,
    retry:false, gcTime:0,
  })
  const refresh = useMutation({
    mutationFn:() => content(entry.path),
    onSuccess:latest => update({...entry,baseMode:latest.baseMode,baseDigest:latest.baseDigest,text:entry.text ?? current.data?.text}),
  })
  const value = entry.text ?? current.data?.text
  return <div className="stack">
    <div className="row rv-wrap">
      <strong>{entry.remove?'Remove':entry.baseDigest?'Edit':'Create'}</strong>
      <code>{entry.path}</code>
      <button className="icon-btn push" aria-label={i18n.t(strings.atlas.review.excludeFromProposal)} title={i18n.t(strings.atlas.review.excludeFromProposal)} onClick={discard}><Trash2 size={16}/></button>
    </div>
    <Problem error={current.error} retry={() => {void current.refetch()}}/>
    {entry.remove ? <p>{i18n.t(strings.atlas.review.removeThisAuthoredDocumentFromThePlanIts)}</p> :
      <label className="field">{i18n.t(strings.atlas.review.proposedText)}<textarea className="rv-code" spellCheck={false} disabled={value===undefined}
          value={value ?? ''} rows={14} onChange={e => update({...entry,text:e.target.value})}/>
      </label>}
    {!authored && <>
      <div className="row rv-wrap">
        <small>{i18n.t(strings.atlas.review.base)} {entry.baseDigest ? entry.baseDigest.slice(0,12)+' · '+entry.baseMode : 'Expected absent'}</small>
        <button className="rv-back push" disabled={refresh.isPending || value===undefined} onClick={() => refresh.mutate()}>
          <RefreshCw size={14}/>{i18n.t(strings.atlas.review.refreshBase)}</button>
      </div>
      <Problem error={refresh.error}/>
      {refresh.data && <details open><summary>{i18n.t(strings.atlas.review.currentBaseCheckBeforeSaving)}</summary>
        <pre>{refresh.data.absent?'No file exists.':refresh.data.text}</pre>
      </details>}
    </>}
    {previous.length>0 && !authored && <details>
      <summary>{i18n.t(strings.atlas.review.requiredEarlierChanges)} {entry.requires.length}</summary>
      {previous.map(item => <label key={item.path} className="row rv-dep">
        <input type="checkbox" checked={entry.requires.includes(item.path)} onChange={e => update({...entry,requires:e.target.checked ? [...entry.requires,item.path] : entry.requires.filter(p => p!==item.path)})}/>{item.path}
      </label>)}
    </details>}
  </div>
}

export function Editor({proposal,cancel}:EditorProps) {
  const {world,go,close} = useAtlas()
  const [title,setTitle] = useState(proposal?.summary?.title ?? '')
  const [rationale,setRationale] = useState(proposal?.rationale ?? '')
  const [acceptance,setAcceptance] = useState(proposal?.acceptance ?? '')
  const [planRef,setPlanRef] = useState(proposal?.planRef ?? '')
  const [files,setFiles] = useState<DraftEntry[]>(() => proposal?.entries.map(e => ({
    path:e.path,baseDigest:e.baseDigest,baseMode:e.baseMode,requires:e.requires,remove:e.operation==='remove',
  })) ?? [])
  const [path,setPath] = useState('')
  const [index,setIndex] = useState(0)
  const [id] = useState(() => proposal?.summary?.id ?? uid())
  const [dirty,setDirty] = useState(false)
  const [exit,setExit] = useState<() => void>()
  const entry = files[index]
  const add = useMutation({
    mutationFn: async () => {
      const filename=path.trim()
      if (files.some(f => f.path===filename)) throw new Error('This file is already included.')
      return {path:filename,...await content(filename),requires:[]}
    },
    onSuccess: file => {
      setIndex(files.length)
      setFiles([...files,file])
      setPath('')
      setDirty(true)
    },
  })
  const save = useMutation({
    mutationFn: () => reviews.reviseProposal({
      id,requestId:uid(),expectedRevision:proposal?.summary?.revision,
      worldId:world.id,worldRevision:world.revision,title,rationale,acceptance,planRef:planRef.trim(),
      entries:files.map(({path,text,baseDigest,baseMode,remove,requires}) => ({path,text,baseDigest,baseMode,remove,requires})),
    }),
    onSuccess: result => {
      setDirty(false)
      go({panel:'proposals',focus:pinned(result.summary)},true)
    },
  })
  useEffect(() => {
    if (!dirty) return
    const warn = (event: BeforeUnloadEvent) => {event.preventDefault()}
    window.addEventListener('beforeunload',warn)
    return () => window.removeEventListener('beforeunload',warn)
  },[dirty])
  function leave(continueTo:() => void) {
    if (dirty) setExit(() => continueTo)
    else continueTo()
  }
  function discard() {
    setFiles(files.filter((_,i)=>i!==index).map(file=>({...file,requires:file.requires.filter(dep=>dep!==entry?.path)})))
    setIndex(Math.max(0,index-1))
    setDirty(true)
  }
  return <Modal title={proposal?'Amend proposal':'New proposal'} subtitle={world.name+' · Revision '+String(world.revision)} wide className="rv-modal"
    onClose={() => leave(close)}>
    <Back cancel={() => leave(cancel ?? (() => go({panel:'proposals'})))}/>
    <div className="rv-columns rv-editor">
      <div className="stack" onChange={() => setDirty(true)}>
        <label className="field">{i18n.t(strings.atlas.review.title)}<input value={title} placeholder={i18n.t(strings.atlas.review.whatNeedsToChange)} maxLength={240} onChange={e => setTitle(e.target.value)}/></label>
        <label className="field">{i18n.t(strings.atlas.review.rationale)}<textarea value={rationale} rows={3} placeholder={i18n.t(strings.atlas.review.whyNowWhatCouldGoWrong)} onChange={e => setRationale(e.target.value)}/></label>
        <label className="field">{i18n.t(strings.atlas.review.acceptanceCheck)}<input value={acceptance} placeholder={i18n.t(strings.atlas.review.whatWouldProveItWorks)} onChange={e => setAcceptance(e.target.value)}/></label>
        <details open={!!proposal?.planRef}><summary>{i18n.t(strings.atlas.review.linkPlanManager)}</summary>
          <label className="field">{i18n.t(strings.atlas.review.planSlugAndFullContentHash)}<input value={planRef} placeholder={i18n.t(strings.atlas.review.slugSha256)} onChange={e => setPlanRef(e.target.value)}/></label>
        </details>
        {!!files.length && <div className="rv-list">
          {files.map((file,i) => <button key={file.path} aria-pressed={i===index} onClick={() => setIndex(i)}><EntryLabel path={file.path}/></button>)}
        </div>}
      </div>
      <div className="stack">
        <form className="row rv-path" onSubmit={e => {e.preventDefault();add.mutate()}}>
          <label className="field">{i18n.t(strings.atlas.review.repositoryPath)}<input value={path} spellCheck={false} placeholder={i18n.t(strings.atlas.review.scenariosPRDMd)} onChange={e => setPath(e.target.value)} disabled={add.isPending}/></label>
          <button type="submit" className="btn" disabled={!path.trim() || add.isPending}><Plus size={16}/>{i18n.t(strings.atlas.review.add)}</button>
        </form>
        <Problem error={add.error}/>
        {entry ? <FileEditor key={entry.path} entry={entry} previous={files.slice(0,index).filter(item=>!item.path.startsWith('atlas/'))} proposal={proposal}
          update={next => {setFiles(files.map((file,i)=>i===index?next:file));setDirty(true)}} discard={discard}/> :
          <div className="rv-empty stack">
            <FilePlus2 size={32}/>
            <h3>{i18n.t(strings.atlas.review.addAFileToBegin)}</h3>
            <p>{i18n.t(strings.atlas.review.enterAnExistingOrNewPathAtlasReads)}</p>
            <code>{i18n.t(strings.atlas.review.docsHandoffMd)}</code>
            <code>{i18n.t(strings.atlas.review.resourcesDeviceREADMEMd)}</code>
            <code>{i18n.t(strings.atlas.review.packagesProtoSchemasDeviceV1ApiProto)}</code>
          </div>}
      </div>
    </div>
    <Problem error={save.error}/>
    <div className="rv-actions row">
      {exit ? <>
        <span>{i18n.t(strings.atlas.review.discardUnsavedEdits)}</span>
        <button className="btn push" onClick={() => setExit(undefined)}>{i18n.t(strings.atlas.review.keepEditing)}</button>
        <button className="btn" onClick={exit}>{i18n.t(strings.atlas.review.discard)}</button>
      </> : <>
        <small>{files.length} {files.length===1?'entry':'entries'} {i18n.t(strings.atlas.review.nothingPublishes)}</small>
        <button className="btn primary push" disabled={!title.trim() || files.length===0 || save.isPending || add.isPending} onClick={() => save.mutate()}>{i18n.t(strings.atlas.review.saveRevision)}<ArrowRight size={16}/>
        </button>
      </>}
    </div>
  </Modal>
}
