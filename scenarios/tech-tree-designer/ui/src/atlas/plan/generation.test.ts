import { describe, expect, it } from 'vitest'
import { applyChanges, project } from '../projection'
import type { Tile } from '../model'
import recorded from './seat-handoff.json'
import { Hierarchy, changeTile } from './hierarchy'
import { batch, chooseBranch, defaults, importReply, propose, requestFor, validation } from './generation'

const tiles: Tile[] = [
  {id:'a',name:'Education',kind:'sector',parent:''},
  {id:'b',name:'Labs',kind:'domain',parent:'a'},
  {id:'c',name:'Seat handoff',kind:'capability',parent:'b',description:'Prevent simultaneous attachment.'},
  {id:'d',name:'Turn Queue',kind:'app',parent:'c',description:'Prioritize a request.'},
]
const tree = new Hierarchy(tiles)
const config = defaults(tree.byId.get('c'))
const original = propose(tree,'c',config)
const sample = {name:'Lease clock',description:'Warn before the current turn ends.',parent:-1}

describe('propose and review a branch',()=>{
  it('accepts a subset as one undoable batch and leaves excluded descendants out',()=>{
    const full = propose(tree,'',defaults()).rows
    expect(full).toHaveLength(15)
    const selected = chooseBranch(full,1,false)
    expect(selected.filter(r=>r.take)).toHaveLength(8)
    const changes = batch(tree,'',selected,'Offline pattern')
    const before = tiles.map(changeTile)
    const result = applyChanges(before,changes,2)
    const revised = new Hierarchy(project(result.docs).tiles)
    expect(revised.summary().apps).toBe(5)
    const reversed = applyChanges(result.docs,result.inverse,3)
    expect(project(reversed.docs).tiles).toEqual(tiles)
  })
  it('protects authored text across rewrites and skips locked subtrees',()=>{
    const options = {...config,mode:'rewrite' as const}
    expect(propose(tree,'c',options).rows).toHaveLength(0)
    expect(propose(tree,'c',{...options,human:true}).rows).toHaveLength(2)
    const locked = new Hierarchy(tiles.map(t=>t.id==='b'?{...t,locked:true}:t))
    expect(propose(locked,'c',config).rows).toHaveLength(0)
    expect(propose(locked,'a',{...options,human:true}).rows).toHaveLength(1)
    const edited = original.rows.map(r=>({...r,manual:true,description:'Human review.'}))
    const applied = applyChanges(tiles.map(changeTile),batch(tree,'c',edited,'Pattern'),2)
    expect(propose(new Hierarchy(project(applied.docs).tiles),'c',options).rows).toHaveLength(0)
  })
  it('enforces exclusions on generated text and the final review',()=>{
    const recipe = {...config,avoid:'QUEUE'}
    expect(propose(tree,'c',recipe).rows.some(r=>r.name.includes('queue'))).toBe(false)
    expect(validation(tree,'c',recipe,original.rows)).toMatch(/excluded/)
  })
  it('sends bounded local-only context without editable IDs or example names',()=>{
    const local = {...config,route:'local' as const}
    const small = requestFor(tree,'c','Lab',local,original.rows)
    expect(small.allowed).toBe(true)
    expect(small.payload.profile).toBe('PROFILE_LOCAL_ONLY')
    expect(small.payload.source).toContain('Seat handoff')
    expect(small.payload.source).not.toContain('Lease timer')
    expect(small.payload.source).not.toContain('"id"')
    expect(requestFor(tree,'','Lab',local,propose(tree,'',defaults()).rows).allowed).toBe(false)
  })
  it('requires valid rates, model and sufficient budget to export a quote',()=>{
    const hosted = {...config,route:'hosted' as const,model:'External',budget:1}
    const quote = (patch:Partial<typeof hosted>)=>requestFor(tree,'c','Lab',{...hosted,...patch},original.rows)
    expect(quote({}).allowed).toBe(true)
    expect(quote({budget:0.00001}).allowed).toBe(false)
    expect(quote({model:''}).allowed).toBe(false)
    expect(quote({outRate:-1}).allowed).toBe(false)
  })
  it('takes only name, parent index and text from a reply, never provider-supplied identity',()=>{
    const input = {validated:true,model:'Local',valueJson:JSON.stringify({items:[{...sample,id:'d',locked:true}]})}
    const accepted = importReply(input,tree,'c',config,original.rows)
    const changes = batch(tree,'c',accepted.rows,accepted.source)
    expect(changes[0]?.id).not.toBe('d')
    expect(changes[0]?.data).toMatchObject({name:'Lease clock',parent:'c',kind:'app'})
    expect(changes[0]?.data).not.toHaveProperty('locked')
  })
  it('validates the recorded one-call local response against the same import rules',()=>{
    const reply = importReply(recorded.reply,tree,'c',config,original.rows)
    expect(reply.rows.map(row=>row.kind)).toEqual(['app','app'])
    expect(reply.source).toBe(recorded.reply.model)
    expect(recorded.reply.providerCallsMade).toBe(1)
  })
  it.each([
    {items:[{...sample,parent:0}]},
    {items:[sample,{...sample,parent:0,name:'Deeper'}]},
    {items:[{...sample,name:'Turn Queue'}]},
    {items:[sample,sample]},
    {items:[{...sample,description:'  '}]},
    {items:[sample],validated:false},
  ])('rejects invalid replies before review',input=>{
    expect(()=>importReply(input,tree,'c',config,original.rows)).toThrow()
  })
})
