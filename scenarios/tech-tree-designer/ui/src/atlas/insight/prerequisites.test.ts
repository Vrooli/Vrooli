import { describe, expect, it } from 'vitest'
import tiles from '../../../../api/internal/atlas/learning.json'
import portfolio from '../../../../api/internal/atlas/portfolio.json'
import type { Document } from '../model'
import { project } from '../projection'
import { example, run } from '../systems/simulation'
import { advance, draft, projectBoards, state } from './briefs'
import { blankBelief, record, settled, understand, type Thought } from './records'

const world = {id:'learning',name:'Learning systems',revision:1}
const at = '2026-11-12T13:45:00Z'
const thought: Thought = {
  id:'study', source:'Conversation', by:'Lab planner', at, reference:'',
  body:'Can the handoff log trust a lease after losing a receipt?',
}
const lease = 'lease-broker'
const target = 'handoff-log'
const guard = {...example(lease,'handoff'),revision:1}
const seed: Document[] = [
  ...tiles.map(tile => record('tile',tile)), ...portfolio,
  record('thought',thought), record('belief',{...blankBelief(thought.id,target),at}),
  record('contract',guard),
]
function read(docs: Document[]) {
  const data = understand({...project(docs),docs,systems:[]})
  const thread = data.threads.get(thought.id)
  if (!thread) throw new Error('Missing question')
  const {boards} = projectBoards(data,world)
  return {thread,data,boards}
}
function start() {
  const {data,thread} = read(seed)
  const resolution = record('resolution',{
    id:'plan', at, thought:thought.id, choice:'Review a log entry', reason:'Lease checks passed',
    trigger:'The handoff rules change', review:'', basis:data.index.basis(thread),
  })
  const docs = [...seed,resolution]
  const selected = read(docs)
  const investigation = draft(selected.data,world,thought.id)
  const delivery = draft(selected.data,world,target)
  docs.push(record('brief',investigation),record('brief',delivery))
  const {boards} = read(docs)
  for (const board of boards) {
    const step = board.tasks[0]
    if (!step) throw new Error('No work step')
    docs.push(...advance(boards,board,step,{
      type:'claim', ticket:board.plan.id, owner:{type:'Agent',name:'Planner',reviewer:'Reviewer'},
    }))
  }
  return docs
}
function change(docs: Document[],doc: Document) {
  return [...docs.filter(d => d.kind!==doc.kind || d.id!==doc.id),doc]
}
function verify(docs: Document[], stable: boolean) {
  const {thread,boards} = read(docs)
  expect(settled(thread)).toBe(stable)
  expect(boards).toHaveLength(2)
  for (const board of boards) {
    const task = board.tasks[0]
    if (!task) throw new Error('No work step')
    expect(state(boards,board,task)).toBe(stable ? 'Claimed' : 'Read only')
    if (!stable) expect(() => advance(boards,board,task,{type:'release',note:'Continue'})).toThrow()
  }
}

describe('Handoff Log depends on Turn Queue and, through it, Lease Broker',() => {
  it('reopens the decision and blocks both handoffs when a transitive guard allows unsafe writes',() => {
    const docs = start()
    verify(docs,true)
    const unsafe = {...guard, guard:false, revision:2}
    expect(run(guard,'missing').result).toBe('Held')
    expect(run(unsafe,'missing').result).toBe('Counterexample')
    verify(change(docs,record('contract',unsafe)),false)
  })
  it.each(['contract','simulation','release-check'])('tracks %s changes only on the selected path',kind => {
    const docs = start()
    for (const id of [lease,'turn-queue',target,'bench-diagnostics','live-caption-desk']) {
      const revised = {...record(kind,{id}),revision:7}
      verify(change(docs,revised),id==='bench-diagnostics' || id==='live-caption-desk')
    }
  })
  it('follows changed prerequisites, including missing releases, without following reverse edges',() => {
    const docs = start()
    const item = portfolio.find(d => d.id===lease && d.kind==='release')
    if (!item) throw new Error('Missing lease')
    verify(change(docs,record('release',{...item.data,deps:['handoff-log']})),false)
    verify(docs.filter(d => d.kind!=='release' || d.id!==lease),false)
    verify(docs.filter(d => d.kind!=='release' || d.id!=='bench-diagnostics'),true)
  })
})
