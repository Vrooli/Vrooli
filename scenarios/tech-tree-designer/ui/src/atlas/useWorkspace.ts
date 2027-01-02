import {download} from './download'
import {sendOnce} from './client'
import {benchmark,stressCut} from './scale'
import {useCallback, useEffect, useRef, useState} from 'react'
import { Code, ConnectError } from '@connectrpc/connect'
import { commitChanges, inventory, loadWorld, worldsList, type Inventory, type Snapshot } from './client'
import { uid, type Change, type World } from './model'
import { applyChanges } from './projection'

const inactive: Inventory = {systems:[],source:'Reading repository…'}
export function messageOf(error:unknown) {
  return error instanceof Error ? error.message : 'Request failed. Try again.'
}

export function useInventory() {
  const [data,setData] = useState(inactive)
  const [pending,setPending] = useState(false)
  const active = useRef<AbortController>()
  const refreshSource = useCallback(async()=>{
    active.current?.abort()
    const handle = new AbortController()
    active.current = handle
    setPending(true)
    const alarm = setTimeout(()=>handle.abort('timeout'),30000)
    try {
      const info=await inventory(handle.signal)
      if(!handle.signal.aborted) setData(info)
    } catch(error) {
      if(!handle.signal.aborted || handle.signal.reason==='timeout') setData(previous=>({
        ...previous, source:previous.systems.length?'Stale inventory · last scan failed':'Inventory unavailable',
        warnings:[messageOf(error)]
      }))
    } finally {
      clearTimeout(alarm)
      if(active.current===handle) setPending(false)
    }
  },[])
  useEffect(()=>{void refreshSource(); return ()=>active.current?.abort()},[refreshSource])
  return {data,refreshSource,pending,initializing:data===inactive}
}

interface Action {changes:Change[]; message:string}
interface Timeline {applied:Action[]; undone:Action[]}
const fresh = ():Timeline=>({applied:[],undone:[]})
export function useWorkspace(worldId:string,notify:(text:string)=>void) {
  const [snapshot,setSnapshot] = useState<Snapshot>()
  const [progress,reading] = useState<{world:World;read:number}>()
  const [worlds,setWorlds] = useState<World[]>([])
  const [error,setError] = useState('')
  const [conflict,setConflict] = useState('')
  const [generation,advance]=useState(0)
  const rejected=useRef<{worldId:string; expectedRevision:number; requestId:string; changes:Change[]; message:string}>()
  const keepDraft=useCallback(()=>{
    const pending=rejected.current
    if(pending) download('atlas-unsaved-'+pending.worldId,pending)
  },[])
  const [busy,setBusy] = useState(false)
  const [history,setHistory] = useState(fresh)
  const writing = useRef(false)
  const active = useRef<AbortController>()
  const refresh = useCallback(async()=>{
    active.current?.abort()
    const load = new AbortController()
    active.current = load
    setError('');reading(undefined)
    try {
      const list=await worldsList(load.signal)
      load.signal.throwIfAborted()
      setWorlds([...list,benchmark])
      const next = worldId==='scale' ? await stressCut(load.signal) : await loadWorld(worldId, undefined, load.signal,(world,read)=>{
        if(!load.signal.aborted)reading({world,read})
      })
      load.signal.throwIfAborted()
      setSnapshot(next);reading(undefined)
      setHistory(fresh())
      setConflict('');rejected.current=undefined;advance(n=>n+1)
      try {localStorage.setItem('atlas.world', worldId)} catch { /* server remains authoritative */ }
    } catch(err) {
      if(!load.signal.aborted) setError(messageOf(err))
    }
  },[worldId])
  useEffect(()=>{void refresh();return ()=>active.current?.abort()},[refresh])

  const save=useCallback(async(message:string,changes:Change[],mode:'save'|'undo'|'redo')=>{
    if(writing.current || !snapshot || snapshot.world.id!==worldId) {
      notify('Wait for this workspace to finish saving.')
      throw new Error('Save in progress')
    }
    const {world,docs}=snapshot
    if(world.id==='scale') {notify('The scale study is read-only. Switch worlds to save work.'); throw new Error('Read-only study')}
    const handle = active.current
    writing.current=true; setBusy(true)
    const requestId=uid()
    try {
      const submit = () => commitChanges(world,message,changes,requestId)
      const next = await sendOnce(submit)
      if(handle!==active.current) return
      const updated=applyChanges(docs,changes,next.revision)
      setConflict('');rejected.current=undefined
      setSnapshot({world:next,docs:updated.docs})
      setWorlds(prev=>prev.map(w=>w.id===next.id?next:w))
      setHistory(({applied,undone})=>{
        const inverse={changes:updated.inverse,message:message.replace(/^(Undo|Redo) · /,'')}
        if(mode==='undo') return {applied:applied.slice(0,-1),undone:[...undone,inverse]}
        return {applied:[...applied.slice(-29),inverse],undone:mode==='redo'?undone.slice(0,-1):[]}
      })
      notify(message)
    } catch(err) {
      if(handle!==active.current) throw err
      const reason = messageOf(err)
      if(err instanceof ConnectError && [Code.Aborted,Code.AlreadyExists,Code.FailedPrecondition,Code.Unavailable,Code.DeadlineExceeded].includes(err.code)) {
        rejected.current={worldId,expectedRevision:world.revision,requestId,changes,message}
        setConflict(reason)
      }
      notify(reason)
      throw err
    } finally {
      setBusy(false);writing.current=false
    }
  },[snapshot,worldId,notify])
  const commit=useCallback((message:string,changes:Change[])=>save(message,changes,'save'),[save])
  const undo=useCallback(async()=>{
    const item=history.applied[history.applied.length-1]
    if(item) await save('Undo · '+item.message,item.changes,'undo')
  },[history,save])
  const redo=useCallback(async()=>{
    const item=history.undone[history.undone.length-1]
    if(item) await save('Redo · '+item.message,item.changes,'redo')
  },[history,save])
  return {progress,generation,keepDraft, snapshot:snapshot?.world.id===worldId?snapshot:undefined,worlds,error,conflict,busy,refresh,commit,undo,redo,
    canUndo:history.applied.length>0,canRedo:history.undone.length>0}
}
