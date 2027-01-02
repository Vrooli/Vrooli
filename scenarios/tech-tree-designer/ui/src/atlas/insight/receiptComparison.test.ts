import { describe, expect, it } from 'vitest'
import learning from '../../../../api/internal/atlas/learning.json'
import seed from '../../../../api/internal/atlas/portfolio.json'
import type { Document } from '../model'
import { project } from '../projection'
import { defaults, portfolio } from '../strategy/model'
import { saveSnapshot } from '../strategy/snapshot'
import { solve } from '../strategy/solver'
import { advance, draft, projectBoards, state } from './briefs'
import { packet } from './exports'
import { blankBelief, record, settled, understand } from './records'

const world = {id:'learning',name:'Learning systems',revision:8}
const base = {...project(learning.map(t=>record('tile',t))),systems:[],world}
const inputs = (docs:Document[]) => portfolio(base.tiles,docs).items
function sensitivity(docs:Document[]) {
  const items = inputs(docs)
  const upper = solve(items,defaults).best
  const settings = {...defaults,ignore:true}
  const fixed = solve(items,settings,upper?.ids).best
  const adapted = solve(items,settings).best
  if (!upper || !fixed || !adapted) throw new Error('Missing seed comparison')
  return {upper,items,gap:adapted.score-fixed.score}
}
const baseline = sensitivity(seed)
const saved = saveSnapshot('receipt-case',world,baseline.items,defaults,baseline.upper,[])
const thought = {id:'question',at:saved.at,source:'Text',by:'Compare paths',
  reference:'Learning systems · revision 8 · comparison '+saved.id,body:'Could replanning recover $85,435.85?'}
function read(docs:Document[]) {
  const data = understand({...base,docs})
  const thread = data.threads.get(thought.id)
  if (!thread) throw new Error('Missing question')
  return {thread,data}
}
function openCase(legacy=false) {
  const docs:Document[] = [...seed,record('comparison',saved),
    record('thought',legacy ? thought : {...thought,comparisonId:saved.id}),
    record('belief',{...blankBelief(thought.id,'reference-checks'),at:saved.at})]
  const {thread,data} = read(docs)
  docs.push(record('resolution',{id:'decision',thought:thought.id,at:saved.at,choice:'Investigate',
    reason:'Exposure to unreported spending',trigger:'A budget changes',review:'',basis:data.index.basis(thread)}))
  const plan = draft(read(docs).data,world,thought.id)
  docs.push(record('brief',plan))
  const {boards} = projectBoards(read(docs).data,world)
  const board = boards[0]
  const step = board?.tasks[0]
  if (!board || !step) throw new Error('Missing investigation')
  docs.push(...advance(boards,board,step,{type:'claim',ticket:'active',owner:{name:'Planner',type:'Agent',reviewer:'Lee'}}))
  return docs
}
function check(docs:Document[],current:boolean) {
  const {thread,data} = read(docs)
  expect(settled(thread)).toBe(current)
  const {boards} = projectBoards(data,world)
  const board = boards[0]
  const step = board?.tasks[0]
  if (!board || !step) throw new Error('Missing claimed work')
  expect(state(boards,board,step)).toBe(current?'Claimed':'Read only')
  expect(packet(boards,board,step).reply?.ticket).toBe(current?'active':undefined)
  if (!current) expect(()=>draft(data,world,thought.id)).toThrow(/comparison/i)
}
describe('Missing receipts investigations',() => {
  it.each([false,true])('retires the decision and ticket when a competing budget changes, legacy %s',legacy=>{
    const docs = openCase(legacy)
    expect(baseline.gap).toBe(8543585)
    check(docs,true)
    check([...docs,record('market',{id:'outside',name:'Unrelated',tam:100,paid:0})],true)
    const changed = docs.map(d=>d.kind==='market' && d.id==='market-credentials' ?
      record('market',{id:d.id,name:'Credentials',period:'Example year',tam:15000000,paid:0}) : d)
    expect(sensitivity(changed).upper.ids[0]).toBe('badge-office')
    expect(sensitivity(changed).gap).toBe(0)
    check(changed,false)
  })
  it('keeps missing, unverifiable and unbound comparisons out of active work',()=>{
    const docs = openCase()
    check(docs.filter(d=>d.kind!=='comparison'),false)
    check(docs.map(d=>d.kind==='comparison'?record('comparison',{...saved,score:1}):d),false)
    check(docs.map(d=>d.kind==='thought'?record('thought',{...thought,reference:''}):d),false)
  })
})
