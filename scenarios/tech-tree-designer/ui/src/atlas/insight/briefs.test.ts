import { describe, expect, it } from 'vitest'
import type { Document, Tile } from '../model'
import { initialRelease } from '../systems/graph'
import {
  advance, blankReply, draft, parseReply, projectBoards, state, workError,
  type Action, type Plan,
} from './briefs'
import { exportText, markdown, packet } from './exports'
import { record, understand, type Thought } from './records'

const world = {id:'learning',revision:1,name:'Learning systems'}
const tiles: Tile[] = [
  {kind:'sector',id:'s',parent:'',name:'Learning'},
  {kind:'domain',id:'d',parent:'s',name:'Remote labs'},
  {kind:'capability',id:'c',parent:'d',name:'Hand off seats'},
  {kind:'app',id:'a',parent:'c',name:'Lease Broker',notes:'private tile',ref:'do-not-export.txt'},
  {kind:'app',id:'b',parent:'c',name:'Turn Queue'},
]
const first = {...initialRelease('a',[]),costUnknown:false,cost:75000,note:'private forecast'}
const second = {...initialRelease('b',[]),costUnknown:false,deps:['a'],weeks:5}
const claim: Action = {type:'claim',ticket:'t-1',owner:{type:'Agent',name:'Alex',reviewer:'Devi'}}
function fixture() {
  const docs: Document[] = [record('release',first),record('release',second)]
  const read = () => understand({docs,tiles,systems:[],links:[]})
  const add = (doc:Document) => {docs.push({...doc,revision:docs.length+1})}
  function start(subject:string) {
    const plan = draft(read(),world,subject)
    add(record('brief',plan))
    return plan
  }
  function get(plan:Plan,id:string) {
    const {boards} = projectBoards(read(),world)
    const board = boards.find(b => b.plan.id===plan.id)
    const task = board?.tasks.find(t => t.id===id)
    if (!board || !task) throw new Error('Plan or step unavailable')
    const send = (action:Action) => advance(boards,board,task,action).forEach(add)
    const exportOne = () => packet(boards,board,task)
    const reply = () => ({...blankReply(task),summary:'Held the seat.',replay:'Replay a late release.',
      checks:task.checks.map((_,i) => ({number:i+1,result:'Pass',evidence:'Single control.'}))})
    return {boards,board,task,send,reply,exportOne,status:state(boards,board,task)}
  }
  return {docs,read,get,start,add}
}
describe('Contributor handoff',() => {
  it('does not transfer reviewed evidence by number when a check is rewritten',() => {
    const f = fixture()
    const plan = f.start('b')
    f.get(plan,'a').send(claim)
    f.get(plan,'a').send({type:'return',reply:f.get(plan,'a').reply()})
    f.get(plan,'a').send({type:'accept',note:'Tested the original contract.'})
    expect(f.get(plan,'a').status).toBe('Accepted')
    const step = plan.steps[0]
    if (!step) throw new Error('Missing first step')
    step.checks[0] = 'A different condition with the same check number.'
    expect(f.get(plan,'a').task.accepted).toBeUndefined()
    expect(f.get(plan,'b').board.stale).toMatch(/invalid/)
    expect(f.get(plan,'b').status).toBe('Read only')
  })
  it('never downgrades a malformed financial comparison into a legacy order',() => {
    const f = fixture()
    f.add(record('comparison',{id:'incomplete',path:['a'],budget:0,score:300000}))
    expect(() => f.start('incomplete')).toThrow(/comparison/i)
    f.add(record('comparison',{id:'a',path:[],schema:'atlas.path/1'}))
    expect(() => f.start('a')).toThrow(/comparison/i)
  })
  it('preserves ordering, prices dependencies once and distinguishes competing claims from permission',() => {
    const f = fixture()
    f.add(record('comparison',{id:'reverse',path:['b','a']}))
    expect(() => f.start('reverse')).toThrow(/prerequisites/)
    const plan = f.start('b')
    expect(plan.steps.map(t => t.id)).toEqual(['a','b'])
    expect(plan.warning).toContain('over budget')
    expect(() => f.get(plan,'b').send(claim)).toThrow(/unavailable/)
    expect(() => f.get(plan,'a').send({...claim,owner:{...claim.owner,reviewer:'A\u200bLEX'}})).toThrow(/different/)
    expect(workError({scope:'scope',limits:'limit',checks:['Retry','re try']})).toMatch(/distinct/)
    f.get(plan,'a').send(claim)
    const other = f.start('a')
    expect(f.get(other,'a').status).toBe('Claimed elsewhere')
    expect(() => f.get(other,'a').send(claim)).toThrow(/open claim/)
    const data = f.get(plan,'a').exportOne()
    expect(data.executionAuthorized).toBe(false)
    for (const secret of ['private tile','private forecast','do-not-export.txt','75000','basis']) {
      expect(JSON.stringify(data)).not.toContain(secret)
      expect(markdown(data)).not.toContain(secret)
    }
    f.get(plan,'a').send({type:'release',note:'Unavailable.'})
    expect(f.get(other,'a').status).toBe('Ready to claim')
    expect(() => f.get(other,'a').send(claim)).toThrow(/fresh ticket/)
    expect(() => f.get(plan,'a').send(claim)).toThrow(/fresh ticket/)
    expect(f.get(plan,'a').exportOne().reply).toBeUndefined()
  })
  it('rejects forged, reordered and stale agent replies, preserves failures and unlocks only after correction',() => {
    const f = fixture()
    const plan = f.start('b')
    const lease = () => f.get(plan,'a')
    lease().send(claim)
    const original = lease().reply()
    const reverse = [...original.checks].reverse()
    const parse = (input:unknown) => parseReply(lease().task,JSON.stringify(input))
    expect(() => parse({...original,review:'Accept'})).toThrow(/template/)
    expect(() => parse({...original,checks:reverse})).toThrow(/order/)
    expect(() => parse({...original,checks:[]})).toThrow(/order/)
    expect(() => parse({...original,ticket:'old'})).toThrow(/ticket/)
    const failed = {...original,checks:original.checks.map((c,i) => i?{...c,result:'Fail',evidence:'Late release removed B.'}:c)}
    lease().send({type:'return',reply:parse(failed)})
    expect(() => lease().send({type:'accept',note:'Looks fine.'})).toThrow(/pass/)
    lease().send({type:'correct',note:'Retry.',ticket:'t-2'})
    const amended = lease().exportOne()
    expect(amended.previousReturn?.checks[1]?.result).toBe('Fail')
    expect(JSON.stringify(amended)).not.toContain('t-1')
    expect(markdown(amended)).toContain('Late release removed B.')
    expect(() => parse(original)).toThrow(/old brief/)
    lease().send({type:'return',reply:parse(lease().reply())})
    expect(lease().status).toBe('In review')
    lease().send({type:'accept',note:'Verified separately.'})
    expect(lease().task.history).toHaveLength(5)
    const queue = f.get(plan,'b')
    expect(queue.status).toBe('Ready to claim')
    const next = queue.exportOne()
    expect(next.requires[0]?.accepted?.by).toBe('Devi')
    expect(JSON.stringify(next)).not.toContain('t-2')
    expect(() => exportText(queue.boards,queue.board,queue.task,true,true)).toThrow(/review/)
    queue.send({...claim,ticket:'t-3'})
    f.get(plan,'b').send({type:'return',reply:f.get(plan,'b').reply()})
    f.get(plan,'b').send({type:'accept',note:'Replayed.'})
    const done = f.get(plan,'b')
    expect(exportText(done.boards,done.board,done.task,true,true)).not.toContain('ticket')
    expect(exportText(done.boards,done.board,done.task,true,false)).toContain('Turn Queue')
  })
  it('expires worksheets after estimate, provider and world changes without discarding history',() => {
    const f = fixture()
    const plan = f.start('b')
    f.get(plan,'a').send(claim)
    f.add(record('release',{...second,weeks:9}))
    const old = f.get(plan,'a')
    expect(old.status).toBe('Read only')
    expect(old.exportOne().staleReason).toContain('5 to 9 weeks')
    expect(old.exportOne().reply).toBeUndefined()
    expect(() => old.send({type:'release',note:'Changed.'})).toThrow(/weeks/)
    const revised = f.start('b')
    expect(f.get(revised,'a').status).toBe('Ready to claim')
    f.add(record('decision',{id:'action',target:'a',type:'assignment'}))
    expect(f.get(revised,'a').status).toBe('Read only')
    expect(projectBoards(f.read(),{...world,id:'branch'}).boards.every(b => !!b.stale)).toBe(true)
  })
  it('keeps competing comparisons separate across forecast changes and shares a single open claim',() => {
    const f = fixture()
    f.add(record('comparison',{id:'max-sales',path:['a','b']}))
    const baseline = f.start('max-sales')
    f.get(baseline,'a').send(claim)
    f.add(record('preference',{id:'forecast',budget:89000}))
    f.add(record('comparison',{id:'short-run',path:['a']}))
    const alternative = f.start('short-run')
    expect(f.get(baseline,'a').status).toBe('Claimed')
    expect(f.get(alternative,'a').status).toBe('Claimed elsewhere')
  })
  it('uses supplied acceptance criteria when available and keeps them editable',() => {
    const docs = [record('release',first)]
    const checks = ['Reject an expired lease.','Ignore an old release.']
    const info = understand({docs,links:[],systems:[],tiles:tiles.map(t => t.id==='a' ? {...t,checks} : t)})
    const plan = draft(info,world,'a')
    expect(plan.steps[0]?.checks).toEqual(checks)
    expect(plan.steps[0]?.checks).not.toBe(checks)
  })
  it('leaves unknown build costs unpriced and warns when the known subtotal already exceeds the limit',() => {
    const f = fixture()
    f.add(record('release',{...second,costUnknown:true}))
    const plan = f.start('b')
    expect(plan.assumptions?.join(' ')).toMatch(/Build cost incomplete/)
    expect(plan.assumptions?.join(' ')).not.toContain('$75')
    expect(plan.warning).toContain('missing build costs and over budget')
  })
  it('keeps a direct assignment valid after changes to an unrelated release',() => {
    const f = fixture()
    const plan = f.start('a')
    f.add(record('release',{...second,weeks:9}))
    expect(f.get(plan,'a').status).toBe('Ready to claim')
  })
  it('rejects malformed persisted status transitions',() => {
    const f = fixture()
    const plan = f.start('b')
    f.add(record('brief-event',{id:'bad',brief:plan.id,step:'b',sequence:1,at:new Date().toISOString(),action:claim}))
    expect(f.get(plan,'b').status).toBe('Read only')
    expect(f.get(plan,'b').task.owner).toBeUndefined()
  })
  it('keeps an investigation private and returns reviewed evidence to the originating thought',() => {
    const f = fixture()
    const thought: Thought = {id:'q',at:new Date().toISOString(),source:'Agent',by:'Author',body:'Private observation',reference:'private.md'}
    f.add(record('thought',thought))
    const plan = f.start('q')
    const investigation = () => f.get(plan,'q')
    investigation().send(claim)
    expect(JSON.stringify(investigation().exportOne())).not.toMatch(/Private observation|private.md/)
    investigation().send({type:'return',reply:investigation().reply()})
    investigation().send({type:'accept',note:'Both readings reproduced.'})
    expect(investigation().status).toBe('Accepted')
    expect(f.read().threads.get('q')?.current[0]?.brief).toBe(plan.id)
    expect(f.read().threads.get('q')?.current[0]?.stance).toBe('Inconclusive')
  })
})
