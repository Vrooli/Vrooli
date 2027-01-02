import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useEffect, useRef, useState } from 'react'
import { useAtlas } from '../context'
import type { SystemItem, Tile } from '../model'
import { hierarchy } from '../plan/hierarchy'
import { type Assignment, removal } from './decisions'
import { systemTitle } from './matching'

interface MatrixProps {
  tile: Tile
  selected?: SystemItem
  systems: SystemItem[]
  decisions: Assignment[]
  choose:(target:string, system:string)=>void
}

function page<T>(items:T[], index:number, size:number) {
  const count = Math.ceil(items.length/size)
  const current = Math.max(0,Math.min(index,count-1))
  return {rows:items.slice(current*size,(current+1)*size), count, current}
}

export function Matrix({tile, selected, systems, decisions, choose}:MatrixProps) {
  const atlas = useAtlas()
  const tree = hierarchy(atlas)
  const [row,setRow] = useState(0), [column,setColumn] = useState<number>()
  const active = useRef<HTMLButtonElement>(null)
  const [filter,setFilter] = useState('')
  const rows = new Map<string,Map<string,string>>()
  function mark(id:string, system:string, symbol:string) {
    const cells = rows.get(id) ?? new Map<string,string>()
    cells.set(system, symbol)
    rows.set(id,cells)
  }
  for (const link of atlas.links) {
    if (link.status==='accepted' && ['reuse','compose','merge'].includes(link.relation)) mark(link.target,link.system,'●')
    if (link.status==='proposed') mark(link.target,link.system,'○')
  }
  const visited = new Set<string>()
  for (const decision of decisions) {
    if (visited.has(decision.target)) continue
    visited.add(decision.target)
    if (decision.status !== 'draft') continue
    const targets = rows.get(decision.target)
    if (!removal(decision.relation)) {
      targets?.forEach((_,id) => { if (!decision.providers.includes(id)) mark(decision.target,id,'×') })
    }
    for (const id of decision.providers) {
      mark(decision.target,id,removal(decision.relation) ? '×' : '○')
    }
    for (const id of decision.successors) mark(decision.target,id,'○')
  }
  const query = filter.trim().toLowerCase()
  const plans = [...new Set([tile.id,...rows.keys()])].flatMap(id=>{
    const item = tree.byId.get(id)
    return item && tree.has(item.id) ? [item] : []
  })
  const visible = new Set([...rows.values()].flatMap(cells=>[...cells.keys()]))
  const ordered = [...systems].sort((a,b) => Number(visible.has(b.id))-Number(visible.has(a.id)) ||
    systemTitle(a).localeCompare(systemTitle(b)))
  const rr = page(plans,row,16)
  const selectedPage = Math.floor(ordered.findIndex(item=>item.id===selected?.id)/20)
  const cc = page(ordered.filter(item=>[item.name,item.id,systemTitle(item)].join(' ').toLowerCase().includes(query)),column ?? selectedPage,20)
  useEffect(()=>{
    active.current?.scrollIntoView({block:'nearest',inline:'nearest'})
  },[tile.id, selected?.id])
  return <div className="cx-matrix">
    <div className="cx-actions">
      <input type="search" aria-label={i18n.t(strings.atlas.connect.findASystemColumn)} placeholder={i18n.t(strings.atlas.connect.findAnAppOrResource)}
        value={filter} onChange={e=>{setFilter(e.currentTarget.value); setColumn(0)}}/>
      {cc.count > 1 && <button className="btn" onClick={()=>setColumn((cc.current+1)%cc.count)}>{i18n.t(strings.atlas.connect.apps)} {cc.current+1} / {cc.count} →</button>}
      {rr.count > 1 && <button className="btn" onClick={()=>setRow((rr.current+1)%rr.count)}>{i18n.t(strings.atlas.connect.plans)} {rr.current+1} / {rr.count} →</button>}
    </div>
    {cc.rows.length ? <div className="cx-table">
      <table aria-label={i18n.t(strings.atlas.connect.planAndProviderRelationships)}>
        <thead><tr><th scope="col">{i18n.t(strings.atlas.connect.planApp)}</th>
          {cc.rows.map(item=><th key={item.id} scope="col">
            <button title={systemTitle(item)} onClick={()=>choose(tile.id,item.id)}>{systemTitle(item)}</button>
          </th>)}
        </tr></thead>
        <tbody>{rr.rows.map(plan=><tr key={plan.id}>
          <th scope="row"><button onClick={()=>choose(plan.id,'')}>{plan.name}</button></th>
          {cc.rows.map(item=>{
            const symbol = rows.get(plan.id)?.get(item.id) ?? '+'
            const state = symbol === '●' ? 'Accepted' : symbol === '○' ? 'Proposed' : symbol === '×' ? 'Removal' : 'Explore'
            return <td key={item.id}>
              <button data-status={state} aria-pressed={plan.id===tile.id && item.id===selected?.id}
                ref={plan.id===tile.id && item.id===selected?.id ? active : null}
                aria-label={`${plan.name} and ${systemTitle(item)} · ${state}`}
                onClick={()=>choose(plan.id,item.id)}>{symbol}</button>
            </td>
          })}
        </tr>)}</tbody>
      </table>
    </div> : <p>{i18n.t(strings.atlas.connect.noProvidersMatchTryAnotherName)}</p>}
    <p>{i18n.t(strings.atlas.connect.acceptedProposedRemovalExplorePair)}</p>
  </div>
}
