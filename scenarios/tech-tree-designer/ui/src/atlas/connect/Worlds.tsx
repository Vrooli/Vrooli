import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useEffect, useMemo, useState } from 'react'
import { loadWorld, type Snapshot } from '../client'
import { useAtlas } from '../context'
import { uid, type Tile, type World } from '../model'
import { hierarchy, labels } from '../plan/hierarchy'
import { project } from '../projection'
import { Modal } from '../shared'
import { compareEntries, pairKinds, providerIndex, type Comparison } from './decisions'
import { Flow, type Branch } from './Flow'
import { systemTitle } from './matching'

export function WorldComparison({tile,history,compare}:{
  tile: Tile
  history: Comparison[]
  compare:(target:string, world:string, peer?:string)=>void
}) {
  const atlas = useAtlas()
  const tree = hierarchy(atlas)
  const choices = atlas.worlds.filter(w=>w.id !== atlas.world.id && w.id !== 'scale')
  const query = new URLSearchParams(atlas.focus.split('?')[1])
  const peerWorld = choices.find(w=>w.id===query.get('world')) ?? choices[0]
  const [snapshot,setSnapshot] = useState<Snapshot>()
  const [error,setError] = useState('')
  const [attempt,retry] = useState(0)
  const [recording,setRecording] = useState(false)
  const otherId = peerWorld?.id, revision = peerWorld?.revision
  useEffect(()=>{
    if (!otherId) return
    const abort = new AbortController()
    setError('')
    setSnapshot(undefined)
    void loadWorld(otherId,undefined,abort.signal).then(data=>{
      if (!abort.signal.aborted) setSnapshot(data)
    }).catch((err:unknown)=>{
      if (!abort.signal.aborted) setError(err instanceof Error ? err.message : 'Could not load the other world.')
    })
    return ()=>abort.abort()
  },[otherId,revision,attempt])
  const dest = useMemo(()=>{
    if (!snapshot || snapshot.world.id !== otherId) return
    const {tiles,links} = project(snapshot.docs)
    const other = hierarchy({tiles,links,systems:atlas.systems})
    return {tiles:tiles.filter(t=>other.has(t.id)),links:providerIndex(links),world:snapshot.world}
  },[snapshot,otherId,atlas.systems])
  const entries = useMemo(()=>atlas.tiles.filter(t=>tree.has(t.id)),[atlas.tiles,tree])
  const providers = useMemo(()=>providerIndex(atlas.links),[atlas.links])
  const pairs = useMemo(()=>dest ? compareEntries(tile,dest.tiles,providers,dest.links,history,atlas.world,dest.world) : [],
    [tile,dest,providers,history,atlas.world])
  const selected = pairs.find(pair=>pair.entry.id===query.get('entry')) ?? pairs[0]
  const header = <div className="cx-head">
    <strong>{atlas.world.name} {i18n.t(strings.atlas.connect.r)}{atlas.world.revision}</strong>
    {peerWorld && <select aria-label={i18n.t(strings.atlas.connect.otherWorld)} value={peerWorld.id} onChange={e=>compare(tile.id,e.currentTarget.value)}>
      {choices.map(w=><option key={w.id} value={w.id}>{w.name} {i18n.t(strings.atlas.connect.r)}{w.id===otherId && dest ? dest.world.revision : w.revision}</option>)}
    </select>}
  </div>
  if (!selected || !dest) return <section className="cx-plot cx-single">
    {header}
    {error ? <><p role="alert">{error}</p><button className="btn" onClick={()=>retry(attempt+1)}>{i18n.t(strings.atlas.connect.retry)}</button></> :
      !peerWorld || dest ? <>
        <p>{!peerWorld ? 'Create another world to compare responsibilities.' : 'The other world has no active entries.'}</p>
        <button className="btn" onClick={()=>atlas.open('worlds')}>{i18n.t(strings.atlas.connect.editWorlds)}</button>
      </> : <p role="status">{i18n.t(strings.atlas.connect.loadingTheOtherWorld)}</p>}
  </section>
  const other = dest.world, peer = selected.entry
  const name = (ids:string[] = []) => ids.map(id=>{
    const item = atlas.systems.find(s=>s.id===id)
    return item ? systemTitle(item) : id
  }).join(', ') || 'Unassigned'
  const visible = pairs.slice(0,4)
  if (!visible.includes(selected)) visible[3] = selected
  const branches: Branch[] = visible.map(pair=>({
    id:pair.entry.id, name:pair.entry.name, label:pair.hint,
    style:pair.stale || pair.decision?.relation === 'Keep separate' || (!pair.decision && pair.score===0) ? 'weak' : undefined,
  }))
  const test = (item:Tile) => item.outcome || item.description || 'No expected behavior recorded.'
  return <>
    <div className="cx-left">
      <div className="cx-plot">
        {header}
        <div className="cx-head cx-picker">
          <EntrySelect label={i18n.t(strings.atlas.connect.sourceEntry)} entries={entries} selected={tile} change={id=>compare(id,other.id)}/>
          <EntrySelect label={i18n.t(strings.atlas.connect.compareEntry)} entries={dest.tiles} selected={peer} change={id=>compare(tile.id,other.id,id)}/>
        </div>
        <Flow worlds selected={peer.id} branches={branches} choose={id=>compare(tile.id,other.id,id)}
          plan={<>
            <div className="eyebrow">{labels[tile.kind]}</div><h2>{tile.name}</h2>
            <p>{test(tile)}</p><strong>{name(providers.get(tile.id))}</strong>
          </>}/>
        <div className="cx-caption">
          <div>{atlas.world.name} · {atlas.world.description || 'No assumptions recorded.'}</div>
          <div>{other.name} · {other.description || 'No assumptions recorded.'}</div>
        </div>
      </div>
      <div className="cx-actions">
        {atlas.world.id==='scale' ? <span>{i18n.t(strings.atlas.plan.switchToAnEditableWorldToSaveChanges)}</span> :
          <button className="btn primary" onClick={()=>setRecording(true)}>{i18n.t(strings.atlas.connect.recordDecision)}</button>}
        <button className="btn" onClick={()=>atlas.open('worlds')}>{i18n.t(strings.atlas.connect.editWorlds2)}</button>
        <button className="btn" onClick={()=>atlas.go({world:other.id,target:peer.id,view:'plan'})}>{i18n.t(strings.atlas.connect.openPlan)}</button>
      </div>
    </div>
    <section className="cx-side">
      <span className="eyebrow">{labels[peer.kind]}</span><h2>{peer.name}</h2>
      <p>{test(peer)}</p><strong>{name(dest.links.get(peer.id))}</strong>
      <div className="cx-risk">
        <strong>{selected.same ? 'Same provider' : selected.shared ? 'Shared identity' : 'Compare responsibilities'}</strong>
        <p>{test(tile) === test(peer) ? 'The descriptions match. Check whether both worlds allow the same assumptions.' :
          'The expectations differ. Could one operation meet both?'}</p>
      </div>
      <p>{i18n.t(strings.atlas.connect.textCosine)} {selected.cosine.toFixed(3)}<br/>{i18n.t(strings.atlas.connect.sharedTerms)} {selected.words.join(', ') || 'none'}</p>
      <details>
        <summary>{i18n.t(strings.atlas.connect.howEntriesMatch)}</summary>
        <p>{i18n.t(strings.atlas.connect.weCompareNamesAndResponsibilitiesThenAddOne)}</p>
      </details>
      {selected.decision ? <>
        <div className="eyebrow">{selected.stale ? 'World changed · recheck' : 'Recorded decision'}</div>
        <h3>{selected.decision.relation}</h3><p>{selected.decision.rationale}</p>
      </> : <p>{i18n.t(strings.atlas.connect.eachEntryCanHaveSeveralComparisonsRecordingA)}</p>}
    </section>
    {recording && <RecordComparison tile={tile} peer={peer} other={other} close={()=>setRecording(false)}/>}
  </>
}

function EntrySelect({label,entries,selected,change}:{label:string;entries:Tile[];selected:Tile;change:(id:string)=>void}) {
  const [search,setSearch] = useState('')
  const [limit,setLimit] = useState(100)
  const long = entries.length > 500
  const others = useMemo(()=>long ? entries.filter(t=>t.id!==selected.id &&
    (t.name+' '+t.id).toLowerCase().includes(search.toLowerCase())) : [],[entries,selected,long,search])
  const matches = long ? [selected,...others.slice(0,limit)] : entries
  return <div className="stack">
    {long && <input type="search" aria-label={label+' filter'} placeholder={i18n.t(strings.atlas.connect.searchAllEntries)} value={search} onChange={e=>{setSearch(e.currentTarget.value);setLimit(100)}}/>}
    <select aria-label={label} value={selected.id} onChange={e=>change(e.currentTarget.value)}>
      {matches.map(entry=><option key={entry.id} value={entry.id}>{entry.name}</option>)}
    </select>
    {others.length>limit && <button className="btn" onClick={()=>setLimit(limit+100)}>{i18n.t(strings.atlas.connect.showMore)}</button>}
  </div>
}

function RecordComparison({tile,peer,other,close}:{tile:Tile;peer:Tile;other:World;close:()=>void}) {
  const atlas = useAtlas()
  const [kind,setKind] = useState('Share implementation')
  const [reason,setReason] = useState('')
  async function save() {
    if (!reason.trim()) return
    const data:Comparison = {
      type:'comparison', id:uid(), from:atlas.world.id, fromWorld:atlas.world.name, fromRevision:atlas.world.revision,
      to:other.id, toWorld:other.name, toRevision:other.revision, target:tile.id, targetName:tile.name, peer:peer.id,
      peerName:peer.name, relation:kind, rationale:reason.trim(), createdAt:new Date().toISOString(), author:atlas.prefs.reviewer,
    }
    try {
      await atlas.commit('Compared '+tile.name+' with '+peer.name,[{kind:'decision',id:data.id,data}])
      close()
    } catch { /* Save conflicts are reported by the workspace. */ }
  }
  return <Modal title={i18n.t(strings.atlas.connect.reconcileEntries)} subtitle={tile.name+' ↔ '+peer.name} onClose={close}>
    <div className="stack">
      <select aria-label={i18n.t(strings.atlas.connect.relationship)} value={kind} onChange={e=>setKind(e.currentTarget.value)}>
        {pairKinds.map(name=><option key={name}>{name}</option>)}
      </select>
      <label className="field">{i18n.t(strings.atlas.connect.reason)}<textarea required maxLength={800} rows={4} value={reason} onChange={e=>setReason(e.currentTarget.value)}
          placeholder={i18n.t(strings.atlas.connect.whichConstraintOrTestSupportsThisChoice)}/>
      </label>
      <button className="btn primary" disabled={atlas.busy || !reason.trim()} onClick={()=>void save()}>{i18n.t(strings.atlas.connect.saveDecision)}</button>
    </div>
  </Modal>
}
