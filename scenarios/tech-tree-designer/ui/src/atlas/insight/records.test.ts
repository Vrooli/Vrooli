import { describe, expect, it } from 'vitest'
import type { Document, Tile } from '../model'
import { example } from '../systems/simulation'
import { buildInsightMeasures } from './measures'
import { blankBelief, record, settled, understand, type Evidence, type Snapshot, type Thought } from './records'
import { related, suggest } from './suggestions'

const at = '2026-11-01T09:02:03Z'
const thought: Thought = {
  id:'t', at, source:'Conversation', by:'Avery', reference:'discussion.md',
  body:'\nMaybe Web Console should embed a terminal in Agent Manager.\nWhich workflows depend on it?\n',
}
const tiles: Tile[] = [
  {kind:'sector',id:'s',parent:'',name:'Services'},
  {kind:'domain',id:'d',parent:'s',name:'Remote access'},
  {kind:'capability',id:'c',parent:'d',name:'Device control'},
  {kind:'app',id:'a',parent:'c',name:'Terminal'},
  {kind:'app',id:'b',parent:'c',name:'Control'},
  {kind:'app',id:'old',parent:'c',name:'Archived app',archived:true},
]
const systems = [
  {id:'web-console',name:'Web Console',kind:'scenario',source:'sda',revision:'r1',dependencies:['device-control']},
  {id:'device-control',name:'Device Control',kind:'scenario',source:'sda',revision:'r1',dependencies:[]},
  {id:'agent-manager',name:'Agent Manager',kind:'scenario',source:'sda',revision:'r1',dependencies:['web-console']},
]
const belief = {...blankBelief('t'),at,targets:['a','c'],systems:['web-console'],priority:4,structure:{hypothesis:'Embed the terminal'}}
const evidence: Evidence = {
  id:'ev', at, thought:'t', stance:'Supports', source:'replay.md', finding:'The same input worked.', expires:'2027-01-01',
}
const docs = [record('thought',thought),record('belief',belief),record('evidence',evidence)]
const snapshot = (list:Document[]):Snapshot => ({docs:list,tiles,systems,links:[]})
function first(data:Snapshot,today='2026-12-10') {
  const info = understand(data,today)
  const thread = info.threads.get('t')
  if (!thread) throw new Error('Missing thought')
  return {info,thread}
}
function decide() {
  const {info,thread} = first(snapshot(docs))
  return record('resolution',{id:'r',thought:'t',at,choice:'Embed',reason:'Tests passed',trigger:'New needs',review:'2027-01-05',basis:info.index.basis(thread)})
}

describe('Captures and their changing context',() => {
  it('retains the source verbatim, separates suggestions and identifies related dependencies',() => {
    const {info,thread} = first(snapshot([record('thought',thought)]))
    const proposal = suggest(info.index,thought.body)
    expect(thread.thought.body).toEqual(thought.body)
    expect(thread.belief.targets).toEqual([])
    expect(thread.belief.structure).toEqual({})
    expect(proposal.structure.unknown).toBe('Which workflows depend on it?')
    expect(proposal.candidates.map(c => c.name)).toContain('Web Console')
    expect(proposal.neighbors.map(c => c.name)).toContain('Device Control')
    expect(proposal.candidates.map(c => c.name)).not.toContain('Control')
  })
  it('preserves unresolved, related and conflicting interpretations without overwriting the original',() => {
    const list = [...docs,record('thought',{...thought,id:'t2',body:'Maybe Web Console should stay standalone.'}),
      record('belief',{...belief,id:'t2',structure:{hypothesis:'Keep standalone access'}})]
    const {info,thread} = first(snapshot(list))
    expect(related(info,thread).map(r => r.other.thought.id)).toEqual(['t2'])
    expect(thread.belief.structure.hypothesis).toBe('Embed the terminal')
    expect(thread.thought.body).toEqual(thought.body)
  })
  it('invalidates decisions when evidence, a linked provider, or the decision date changes',() => {
    const decision = decide()
    const list = [...docs,decision]
    const current = snapshot(list)
    expect(settled(first(current).thread)).toBe(true)
    expect(settled(first(snapshot([...list,record('contract',example('b','review'))])).thread)).toBe(true)
    expect(settled(first({...current,systems:systems.map(s => ({...s,revision:'r2'}))}).thread)).toBe(false)
    expect(settled(first({...current,tiles:tiles.map(t => t.id==='a'?{...t,name:'Changed'}:t)}).thread)).toBe(false)
    expect(settled(first(snapshot([...list,record('decision',{id:'x',type:'assignment',target:'a'})])).thread)).toBe(false)
    expect(first(current,'2027-01-02').thread.expired.map(e => e.id)).toEqual(['ev'])
    expect(first(current,'2027-01-05').thread.reasons).toContain('Review date reached')
    const contradiction = record('evidence',{...evidence,id:'new',stance:'Challenges',supersedes:'ev'})
    const {thread} = first(snapshot([...list,contradiction]))
    expect(thread.current.map(e => e.stance)).toEqual(['Challenges'])
    expect(thread.evidence).toHaveLength(2)
    expect(thread.latest?.choice).toBe('Embed')
    expect(settled(thread)).toBe(false)
  })
  it('keeps previous interpretations and invalidates a decision only when its own interpretation changes',() => {
    const revised = record('belief',{...belief,id:'b2',thought:'t',structure:{hypothesis:'Compare both designs'}})
    const {thread} = first(snapshot([...docs,decide(),{...revised,revision:3}]))
    expect(thread.belief.id).toBe('b2')
    expect(thread.beliefs.map(b => b.structure.hypothesis)).toEqual(['Compare both designs','Embed the terminal'])
    expect(settled(thread)).toBe(false)
  })
  it('does not let invalid imported dates or empty observations displace current evidence',() => {
    const invalid = [
      {expires:'2027-02-29'}, {expires:'permanent'}, {source:' '}, {finding:'\u200b'}, {supersedes:'bad4'},
    ].map((value,i) => record('evidence',{...evidence,id:'bad'+String(i),supersedes:'ev',...value}))
    const {info,thread} = first(snapshot([...docs,...invalid]))
    expect(info.unreadable).toBe(5)
    expect(thread.current.map(e => e.id)).toEqual(['ev'])
  })
  it('includes outcomes in the decision basis and identifies invalid imported records',() => {
    const outcome = record('outcome',{id:'observed',at,thought:'t',resolution:'r',result:'Unexpected',source:'pilot',finding:'Standalone use still needed.'})
    const bad = {kind:'evidence',id:'malformed',data:{thought:'t',id:'malformed',stance:true}}
    const {info,thread} = first(snapshot([...docs,decide(),outcome,bad]))
    expect(thread.outcomes).toHaveLength(1)
    expect(settled(thread)).toBe(false)
    expect(info.unreadable).toBe(1)
  })
})

describe('Measures of understanding',() => {
  it('counts a linked thought once across multiple targets and reports unknown importance separately',() => {
    const contradiction = record('evidence',{...evidence,id:'new',stance:'Challenges'})
    const measure = buildInsightMeasures(snapshot([...docs,decide(),contradiction,record('contract',example('a','review'))]),'2026-12-10')
    expect(measure('s','gaps').value).toBe(1)
    expect(measure('s','contradictions').value).toBe(1)
    expect(measure('s','importance').value).toBe(4)
    expect(measure('s','research').value).toBe(4)
    expect(measure('s','uncertainty').value).toBe(1)
    expect(measure('s','stale').value).toBe(1)
    expect(measure('s','formal').value).toBe(50)
    expect(measure('b','importance').value).toBeNull()
    expect(measure('b','research').value).toBeNull()
    expect(measure('old','gaps').value).toBeNull()
  })
  it('does not treat a malformed contract, blocked model or unaccepted mapping as evidence',() => {
    const link = {id:'map',target:'b',system:'web-console',relation:'reuse',status:'candidate',rationale:'possible'}
    const rows = snapshot([record('contract',{id:'a'}),record('contract',example('b','reservation'))])
    const measure = buildInsightMeasures({...rows,links:[link]})
    expect(measure('','gaps').value).toBe(2)
    expect(measure('','formal').value).toBe(0)
    expect(buildInsightMeasures({...rows,links:[{...link,status:'accepted'}]})('','gaps').value).toBe(1)
  })
})
