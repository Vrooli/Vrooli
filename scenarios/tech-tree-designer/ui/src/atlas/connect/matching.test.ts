import {describe,expect,it} from 'vitest'
import type { Connection, SystemItem, Tile, World } from '../model'
import { assignmentError, compareEntries, decisions, outdated, providerIndex, reviewChanges, type Assignment, type Comparison } from './decisions'
import { compareText, defaultTarget, rank, systemTitle } from './matching'

const seat: Tile = {id:'seat',name:'Seat handoff',parent:'lab',kind:'capability'}
const queue: Tile = {id:'queue',name:'Turn Queue',description:'Students request a turn and pass it on.',
  source:'scenarios/device-control/README.md',parent:'seat',kind:'app'}
const terminal: Tile = {id:'terminal',name:'Terminal Workspace',parent:'session',kind:'app',
  description:'Arrange command sessions into named panes and reconnect.'}
const tiles = new Map([seat,queue,terminal].map(t=>[t.id,t]))
function system(id:string,name:string,description=''):SystemItem {
  return {id,name,kind:'scenario',source:'Repository',description,dependencies:[],revision:'v1'}
}
const consoleApp = system('web-console','Aquila','Standalone browser terminal with pane-based workspaces, command shortcuts and session management')
const device = system('device-control','Device Control','Operate authorized surfaces and record verification evidence')
const runner = system('runner','Task Runner','Schedule repository builds and deploy services')
const agent = system('agent-manager','Mizar','Govern running agents')
const systems = [consoleApp,device,runner,agent]
const byId = new Map(systems.map(s=>[s.id,s]))
const authored: Connection = {id:'entry',target:seat.id,system:agent.id,relation:'compose',status:'proposed',rationale:'First check eligibility'}
const accepted: Connection = {...authored,status:'accepted'}

describe('Provider matching',()=>{
  it('uses slug names and manifest brands as evidence without merging identities',()=>{
    expect(systemTitle(consoleApp)).toBe('Web Console')
    const list = [...systems,system('other','Aquila')]
    const matches = rank(terminal,list,[],tiles,'Aquila').filter(lead=>lead.exact)
    expect(matches.map(m=>m.item.id).sort()).toEqual(['other','web-console'])
    expect(rank(terminal,systems,[],tiles,'Web Console')[0]?.exact).toBe(true)
    expect(rank(terminal,systems,[],tiles)[0]).toMatchObject({item:consoleApp,clear:true})
  })
  it('abstains on a citation or lone word and excludes unresolved inventory',()=>{
    const leads = rank(queue,[...systems,system('other','Turn Scheduler'),{...system('gone','Turn Queue'),missing:true}],[],tiles)
    expect(leads.filter(x=>x.clear)).toEqual([])
    expect(leads.find(x=>x.cited)?.item).toBe(device)
    expect(compareText('the and', ['the and'])).toEqual([{cosine:0,words:[]}])
    expect(compareText('device', ['device'])[0]?.words).toEqual(['device'])
    expect(compareText('grant', ['permission'])[0]?.words).toEqual(['≈ grant'])
  })
  it('distinguishes imported evidence and declared optional integrations',()=>{
    const apps = [{...consoleApp,imports:[agent.id],edges:[{to:agent.id,kind:'declared'}]},agent]
    const match = rank(queue,apps,[authored],tiles).find(x=>x.item.id===consoleApp.id)
    expect(match?.edges).toEqual(['Web Console imports Agent Manager','Web Console lists Agent Manager (optional)'])
    expect(match?.clear).toBe(false)
    expect(rank(seat,apps,[authored],tiles)[0]).toMatchObject({item:agent,clear:true})
    expect(rank(seat,apps,[authored],tiles,'terminal')[0]?.item).toBe(apps[0])
    expect(defaultTarget([queue,seat],[authored],()=>true)).toBe('seat')
    expect(defaultTarget([queue,seat],[authored,{...accepted,target:queue.id}],()=>true,agent.id)).toBe(queue.id)
  })
})

const draft: Assignment = {
  id:'a',type:'assignment',target:seat.id,targetName:seat.name,worldRevision:2,createdAt:'2026-12-31T18:30:00Z',
  status:'draft',relation:'merge',providers:[agent.id,device.id],successors:[],rationale:'Unify checks',author:'Editor',
  versions:{[agent.id]:'v1',[device.id]:'v1'},
}
describe('Review boundaries',()=>{
  it('requires distinct successors or an explicit gap and enough owners',()=>{
    expect(assignmentError('replace',[agent.id],[],false)).toContain('gap')
    expect(assignmentError('replace',[agent.id],[],true)).toBe('')
    expect(assignmentError('replace',[agent.id],[agent.id],false)).toContain('own successor')
    expect(assignmentError('merge',[agent.id],[],false)).toContain('two')
    expect(assignmentError('build',[],[],false)).toBe('')
  })
  it('prepares one reviewed mapping per provider, preserves other targets and detects new evidence',()=>{
    const unrelated = {...accepted,target:queue.id,id:'other'}
    const changes = reviewChanges(draft,[accepted,unrelated],byId)
    expect(changes).toHaveLength(3)
    expect(changes[0]?.data).toMatchObject({status:'accepted',relation:'merge',system:agent.id,id:accepted.id,revision:'v1'})
    expect(changes[1]?.data).toMatchObject({status:'accepted',relation:'merge',system:device.id})
    expect(changes[2]?.data).toMatchObject({id:draft.id,status:'accepted'})
    expect(changes.map(c=>c.id)).not.toContain('other')
    expect(outdated(draft,byId)).toBe(false)
    expect(outdated(draft,new Map(byId).set(agent.id,{...agent,revision:'v2'}))).toBe(true)
    expect(outdated(draft,new Map())).toBe(true)
  })
  it('retains unselected owners on a retirement nomination and never counts proposals as accepted',()=>{
    const second = {...accepted,id:'helper',system:runner.id}
    const changes = reviewChanges({...draft,relation:'archive'},[second,accepted],byId)
    expect(changes.filter(c=>c.remove).map(c=>c.id)).toEqual([accepted.id])
    expect(changes.some(c=>c.id==='helper')).toBe(false)
    expect(providerIndex([authored,second]).get(seat.id)).toEqual([runner.id])
  })
  it('rejects inconsistent imported drafts and stale sources before submitting any changes',()=>{
    expect(()=>reviewChanges({...draft,relation:'build'},[accepted],byId)).toThrow(/no existing/)
    expect(()=>reviewChanges({...draft,providers:[agent.id,agent.id]},[],byId)).toThrow(/distinct/)
    expect(()=>reviewChanges({...draft,relation:'replace',successors:[runner.id],unresolved:true},[],byId)).toThrow(/gap/)
    expect(()=>reviewChanges({...draft,status:'accepted'},[],byId)).toThrow(/draft/)
    expect(()=>reviewChanges(draft,[accepted,{...accepted,id:'dup'}],byId)).toThrow(/duplicate/)
    expect(()=>reviewChanges(draft,[],new Map())).toThrow(/inventory/)
  })
  it('keeps accepted owners unrelated to replacement and explicit gaps uncovered',()=>{
    const before=[accepted,{...accepted,id:'other',system:runner.id}]
    const replace:Assignment={...draft,relation:'replace',providers:[agent.id],successors:[device.id]}
    const changes=reviewChanges(replace,before,byId)
    expect(changes[0]).toMatchObject({remove:true,id:accepted.id})
    expect(changes[1]?.data).toMatchObject({relation:'reuse',system:device.id,status:'accepted'})
    expect(changes.map(c=>c.id)).not.toContain('other')
    const gap=reviewChanges({...replace,successors:[],unresolved:true},before,byId)
    expect(gap.filter(c=>c.kind==='connection')).toEqual([{kind:'connection',remove:true,id:accepted.id,data:{}}])
  })
})

describe('Cross-world reconciliation',()=>{
  const left:World = {id:'a',name:'First',revision:4}
  const right:World = {id:'b',name:'Other',revision:8}
  const record:Comparison = {
    id:'pair',type:'comparison',target:seat.id,peer:queue.id,targetName:seat.name,peerName:queue.name,
    from:left.id,fromWorld:left.name,to:right.id,toWorld:right.name,fromRevision:3,toRevision:8,
    relation:'Keep separate',rationale:'Different access policies',author:'Reviewer',createdAt:'2026-12-31T18:00:00Z',
  }
  it('pins the compared revisions and direction while allowing the recording commit',()=>{
    const match = (a:World,b:World) => compareEntries(seat,[queue],new Map(),new Map(),[record],a,b)[0]
    expect(match(left,right)).toMatchObject({decision:record,stale:false})
    expect(match({...left,revision:5},right)?.stale).toBe(true)
    expect(match(left,{...right,revision:9})?.stale).toBe(true)
    expect(match(right,left)?.decision).toBeUndefined()
    const docs = [record,draft,{id:'foreign',type:'other'}].map(data=>({kind:'decision',id:data.id,data}))
    expect(decisions(docs,left)).toEqual({comparisons:[record],assignments:[draft]})
    expect(decisions(docs,right).comparisons).toEqual([])
  })
})

