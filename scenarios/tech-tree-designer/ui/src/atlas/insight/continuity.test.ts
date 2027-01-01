import { describe, expect, it } from 'vitest'
import learning from '../../../../api/internal/atlas/learning.json'
import seed from '../../../../api/internal/atlas/portfolio.json'
import type { Document, World } from '../model'
import { project } from '../projection'
import { defaults, portfolio } from '../strategy/model'
import { saveSnapshot } from '../strategy/snapshot'
import { solve } from '../strategy/solver'
import { advance, blankReply, draft, projectBoards, state, type Action, type Board } from './briefs'
import { packet } from './exports'
import { isRecord, record, understand } from './records'

const original: World = {id:'learning',name:'Learning systems',revision:1}
const base = project(learning.map(tile => record('tile',tile)))
const hidden = base.tiles.map(t => t.id==='live-caption-desk' ? {...t, archived:true} : t)
const claim = {type:'claim',ticket:'claim',owner:{name:'Lab planner',type:'Agent',reviewer:'Lee'}} satisfies Action

function read(docs: Document[], world=original, tiles=base.tiles) {
  const data = understand({...base,tiles,docs,systems:[]})
  const {boards} = projectBoards(data,world)
  const board = boards[0]
  if (!board) throw new Error('No plan to review')
  const task = board.tasks[0]
  if (!task) throw new Error('Missing work')
  return {boards,board,task,send:(action:Action) => advance(boards,board,task,action)}
}
function comparison() {
  const {items} = portfolio(hidden,seed)
  const winner = solve(items,defaults).best
  if (!winner) throw new Error('Expected a release')
  expect(winner.ids[0]).toBe('pair-notebook')
  expect(winner.score).toBe(25724859)
  const saved = saveSnapshot('study',original,items,defaults,winner,[])
  const docs: Document[] = [...seed,record('comparison',saved)]
  const plan = draft(understand({...base,tiles:hidden,docs,systems:[]}),original,saved.id)
  return [...docs,record('brief',plan)]
}

describe('Comparison provenance',() => {
  it('blocks a claim on the obsolete winner when a better candidate is restored',() => {
    const docs = comparison()
    const before = read(docs,original,hidden)
    expect(before.board.stale).toBe('')
    const winner = solve(portfolio(base.tiles,seed).items,defaults).best
    expect(winner?.ids[0]).toBe('live-caption-desk')
    expect(winner?.score).toBe(30544789)
    const restored = read(docs)
    expect(restored.board.stale).toMatch(/shortlist/i)
    expect(() => restored.send(claim)).toThrow(/shortlist/i)
    expect(() => draft(understand({...base,docs,systems:[]}),original,'study')).toThrow(/shortlist/i)
    const claimed = read([...docs,...before.send(claim)])
    expect(packet(claimed.boards,claimed.board,claimed.task).reply).toBeUndefined()
  })
  it('retains older plans with verified inputs and rechecks their archived candidates',() => {
    const docs = comparison()
    const plan = read(docs,original,hidden).board.plan
    const model = understand({...base,tiles:hidden,docs,systems:[]})
    const refs = [model.index.stamp('comparison',plan.subject)]
    for (const d of seed) if (d.kind==='release') {
      refs.push(model.index.stamp('release',d.id))
      if (d.data.pool) refs.push(model.index.stamp('market',d.data.pool))
    }
    refs.push(...model.index.targets(plan.steps.map(step => step.id)))
    const earlier = {...plan,shortlist:undefined,basis:JSON.stringify([...new Set(refs)].sort())}
    const legacy = [...docs.filter(d=>d.kind!=='brief'),record('brief',earlier)]
    expect(read(legacy,original,hidden).board.stale).toBe('')
    expect(read(legacy).board.stale).toMatch(/shortlist/i)
  })
  it('ignores changes to an inactive candidate and stays pinned to the chosen forecast',() => {
    const docs = comparison().map(d => d.kind==='release' && d.id==='live-caption-desk' ? {...d,revision:8} : d)
    const forecast = record('preference',{...defaults,id:'forecast',budget:125000})
    const current = read([...docs,forecast],original,hidden)
    expect(current.board.stale).toBe('')
  })
})

// Match Atlas forks. The immutable payloads survive, the document revisions are all 1,
// and IDs control the order the client sees them. Force that order to oppose causality.
function branch(docs:Document[]) {
  return docs.map(doc => ({...doc,revision:1})).sort((a,b) => a.id.localeCompare(b.id))
}
function completed() {
  const plan = draft(understand({...base,docs:seed,systems:[]}),original,'turn-queue')
  const docs:Document[] = [...seed,record('brief',plan)]
  let rev = 2
  function send(position:number, action:Action) {
    const {board,boards} = read(docs)
    const step = board.tasks[position]
    if (!step) throw new Error('Missing step')
    const [event] = advance(boards,board,step,action)
    if (!event || !isRecord(event.data)) throw new Error('Missing event')
    const id = 'event-'+String(100-rev)
    docs.push({...record('brief-event',{...event.data,id,at:'2026-10-01T00:00:00Z'}),revision:rev++})
  }
  for (const position of [0,1]) {
    send(position,{...claim,ticket:'ticket-'+String(position)})
    const step = read(docs).board.tasks[position]
    if (!step) throw new Error('Missing claim')
    const reply = blankReply(step)
    send(position,{type:'return',reply:{...reply,summary:'Seat held',replay:'Run the retry',
      checks:reply.checks.map(row => ({...row,result:'Pass',evidence:'One lease'}))}})
    send(position,{type:'accept',note:'Replayed independently'})
  }
  return docs
}
function historical(board:Board) {
  expect(board.stale).toMatch(/different world/i)
  for (const task of board.tasks) {
    expect(task.history.map(e=>e.action.type)).toEqual(['claim','return','accept'])
    expect(task.accepted?.submission.summary).toBe('Seat held')
    expect(state([board],board,task)).toBe('Read only')
    expect(packet([board],board,task).reply).toBeUndefined()
  }
}
describe('Evidence inherited through forks',() => {
  it.each(['current','legacy','mixed'])('preserves %s accepted results and prerequisite order across two generations',mode => {
    const docs = completed()
    const events = docs.filter(d => d.kind==='brief-event')
    if (mode!=='legacy') expect(events.map(d => isRecord(d.data) && d.data.planSequence)).toEqual([1,2,3,4,5,6])
    if (mode!=='current') for (const doc of events.slice(0,mode==='legacy' ? 6 : 3)) {
      if (isRecord(doc.data)) delete doc.data.planSequence
    }
    const first = branch(docs)
    historical(read(first,{...original,id:'fork',sourceWorldId:original.id}).board)
    historical(read(branch(first),{...original,id:'descendant',sourceWorldId:'fork'}).board)
  })
  it('rejects gaps and contradictory causal order, including a dependent claim before acceptance',() => {
    const docs = completed()
    const events = docs.filter(d => d.kind==='brief-event')
    const dependent = events[3]?.data
    if (!isRecord(dependent)) throw new Error('No dependent claim')
    dependent.planSequence = 2
    expect(read(docs).board.stale).toMatch(/invalid/i)
    const fork = read(branch(docs),{...original,id:'branch',sourceWorldId:original.id})
    expect(fork.board.stale).toMatch(/invalid/i)
    expect(fork.board.tasks[1]?.accepted).toBeUndefined()
  })
  it('does not grant a claim when an imported step omits its prerequisites',() => {
    const stored = draft(understand({...base,docs:seed,systems:[]}),original,'turn-queue')
    const plan = {...stored,steps:stored.steps.map(step => ({...step,deps:[]}))}
    const {board,boards} = read([...seed,record('brief',plan)])
    const next = board.tasks[1]
    if (!next) throw new Error('Missing dependent')
    expect(board.stale).toContain('prerequisites')
    expect(() => advance(boards,board,next,claim)).toThrow(/prerequisites/)
  })
  it('derives acceptance from validated history even if a step contains an injected approval',() => {
    const originalPlan = draft(understand({...base,docs:seed,systems:[]}),original,'turn-queue')
    const plan = {...originalPlan,steps:originalPlan.steps.map(step=>({...step,accepted:{by:'Me'}}))}
    const {board,boards} = read([...seed,record('brief',plan)])
    const next = board.tasks[1]
    if (!next) throw new Error('Missing dependent')
    expect(state(boards,board,next)).toBe('Blocked')
    expect(() => advance(boards,board,next,claim)).toThrow(/unavailable/)
  })
})

it('keeps an earlier worksheet retired when the shortlist changes back', () => {
  const docs = comparison()
  const before = read(docs,original,hidden)
  docs.push(...before.send(claim).map(d=>({...d,revision:2})))
  expect(read(docs).board.stale).toBeTruthy()

  const next = draft(understand({...base,docs,systems:[]}),original,before.task.id)
  docs.push(record('brief',next))
  const now = read(docs)
  const live = now.boards.find(b => b.plan.id===next.id)
  const step = live?.tasks.find(t => t.id===before.task.id)
  if (!live || !step) throw new Error('Missing current task')
  expect(state(now.boards,live,step)).toBe('Ready to claim')
  const handoff = advance(now.boards,live,step,{...claim,ticket:'another',owner:{...claim.owner,name:'Another person'}})
  docs.unshift(...handoff.map(d=>({...d,revision:3}))) // The server may return IDs in any order.
  const restored = read(docs,original,hidden)
  const active = restored.boards.flatMap(b=>b.tasks.flatMap(t=>packet(restored.boards,b,t).reply?.ticket ?? []))
  expect(active).toEqual(['another'])
  const previous = restored.boards.find(b=>b.plan.id===before.board.plan.id)
  expect(previous?.stale).toMatch(/newer claim/i)
})
