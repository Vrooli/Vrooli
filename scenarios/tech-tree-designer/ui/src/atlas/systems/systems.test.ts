import {describe,expect,it} from 'vitest'
import {type Assignment} from '../connect/decisions'
import type {Document,SystemItem,Tile} from '../model'
import {checkScope,contractFor,receiptFor,subject,type Receipt} from './evidence'
import {estimatedRelease,initialRelease,inventory,price,releases,topology,traceImpact} from './graph'
import {example,run,simulate,type Contract} from './simulation'

const system = (id: string, dependencies: string[] = []): SystemItem =>
  ({id,name:id,dependencies,kind:'scenario',source:'manifest',revision:'r1'})

function release(id: string, weeks: number, cost: number, deps: string[], providers: string[] = []) {
  return {kind:'release',id,data:{...initialRelease(id,[]),weeks,cost,costUnknown:false,deps,providers}}
}

function study() {
  const docs: Document[] = [
    release('desk',7,17000,['queue','log']),
    release('log',3,6000,['queue']),
    release('queue',5,13000,['lease'],['web-console','agent-manager']),
    release('lease',4,9000,[],['device-control']),
    release('badge',8,35000,[]),
  ]
  const tiles: Tile[] = docs.map(d => ({id:d.id,kind:'app',name:d.id,parent:'seat-handoff'}))
  tiles.push({id:'seat-handoff',name:'Seat handoff',kind:'capability',parent:''})
  const index = new Map(tiles.map(t => [t.id,t]))
  const systems = [system('web-console'),system('agent-manager'),system('device-control')]
  const world = {id:'learning',revision:1,name:'Learning'}
  return {docs,tiles,index,links:[],systems,world}
}

describe('release graph',() => {
  it('charges each prerequisite once and never charges a proposed provider',() => {
    const {docs,tiles} = study()
    const before = estimatedRelease(docs,tiles,'desk')
    expect(before.items.map(v => v.id)).toEqual(['lease','queue','log','desk'])
    expect(before).toMatchObject({weeks:19,cost:45000})
    docs[0] = release('desk',7,17000,['queue','log','badge'])
    expect(estimatedRelease(docs,tiles,'desk')).toMatchObject({weeks:27,cost:80000})
  })
  it('distinguishes an unknown cost from a zero estimate throughout the chain',() => {
    const {docs,tiles} = study()
    docs[3] = {id:'lease',kind:'release',data:initialRelease('lease',docs)}
    expect(price(estimatedRelease(docs, tiles, 'lease'))).toBe('Cost unknown')
    expect(price(estimatedRelease(docs, tiles, 'desk'))).toBe('≥ $36,000')
    docs[3] = release('lease',4,0,[])
    expect(price(estimatedRelease(docs, tiles, 'lease'))).toBe('$0')
    expect(price(estimatedRelease(docs, tiles, 'desk'))).toBe('$36,000')
  })
  it('preserves identity across a plan and an inventory item with the same slug',() => {
    const {docs} = study()
    docs.push(release('web-console',1,0,[]))
    const graph = topology(releases(docs))
    expect(graph.vertices.filter(v => v.id === 'web-console')).toHaveLength(2)
    expect(graph.lines).toContainEqual({from:'system/web-console',to:'app/queue',provider:true})
    expect(graph.lines).toContainEqual({from:'app/lease',to:'app/queue',provider:false})
    expect(graph.vertices.find(v => v.id === 'desk')?.level).toBe(4)
  })
  it('blocks cycles, missing requirements and archived ancestors',() => {
    const {docs,tiles} = study()
    docs[3] = release('lease',4,9000,['desk'])
    expect(estimatedRelease(docs,tiles,'desk').error).toMatch(/Circular/)
    docs.splice(3,1)
    expect(estimatedRelease(docs,tiles,'desk')).toMatchObject({failed:'lease',consumer:'queue'})
    const archived = tiles.map(t => t.kind === 'capability' ? {...t,archived:true} : t)
    expect(estimatedRelease(docs,archived,'desk').error).toMatch(/Archived/)
  })
  it('follows shortest incoming paths across cycles without crossing source boundaries',() => {
    const api = {...system('api'),edges:[
      {kind:'declared',to:'cache',required:true}, {kind:'import',to:'lib'},
    ]}
    const items = [api,system('lib'),system('cache',['api']),system('other',['api','cache']),system('user',['other'])]
    const all = traceImpact(inventory(items,'all'),'cache')
    expect(all.size).toBe(3)
    expect(all.get('user')).toEqual(['user','other','cache'])
    expect(traceImpact(inventory(items,'import'),'cache').size).toBe(0)
    expect(traceImpact(inventory(items,'import'),'lib').get('api')).toEqual(['api','lib'])
    expect(traceImpact(inventory(items,'declared'),'lib').size).toBe(0)
  })
})

describe('simulation and release checks',() => {
  it.each([[true,true,'Held'],[true,false,'Passed'],[false,true,'Counterexample'],[false,false,'Passed']] as const)('guard=%s, missing=%s yields %s',(guard,missing,outcome) => {
      expect(simulate(guard,missing)).toBe(outcome)
      const contract = {...example('queue','handoff'),guard}
      const trace = run(contract,missing ? 'missing' : 'normal')
      expect(trace.result).toBe(outcome)
      expect(trace.writes).toBe(outcome === 'Held' ? 0 : 1)
    })
  it('validates fields and blocks invalid requests without calling a provider',() => {
    const c = example('lease','reservation','owner')
    const cases: Partial<Contract>[] = [
      {required:'requestId:string, requestId:number'}, {provided:'requestId:string, units:string'},
      {payload:'[]'}, {payload:'{"units":0,"requestId":"a"}'}, {capacity:1.5}, {owner:''},
    ]
    for (const change of cases) expect(run({...c,...change},'normal')).toMatchObject({result:'Blocked',writes:0})
  })
  it('reveals a double debit only if capacity permits the unsafe retry',() => {
    const c = example('lease','reservation','owner')
    expect(run(c,'outage')).toMatchObject({writes:0,result:'Held',remaining:2})
    for (const fault of ['lost','duplicate'] as const) {
      expect(run(c,fault)).toMatchObject({writes:1,result:'Passed',remaining:1})
      expect(run({...c,deduplicate:false},fault)).toMatchObject({writes:2,result:'Counterexample',remaining:0})
      expect(run({...c,deduplicate:false,capacity:1},fault)).toMatchObject({writes:1,remaining:0})
    }
  })
  it('does not trust a passing normal request when an upstream guard is bypassed',() => {
    const data = study()
    const contract = {...contractFor('queue',data.docs,data.index),revision:1,guard:false}
    const receipt: Receipt = {id:'queue',contract,at:new Date().toISOString(),fault:'normal',revision:1,
      result:run(contract,'normal').result,subject:subject(data,data.index,contract)}
    data.docs.push({kind:'contract',id:'queue',data:contract},{kind:'simulation',id:'queue',data:receipt})
    const report = checkScope(data,data.index,'desk')
    expect(report.rows.map(row => row.id)).toEqual(['lease','queue','log','desk'])
    expect(report.rows[1]).toMatchObject({prior:'Passed',check:'Counterexample',traces:{missing:{result:'Counterexample'}}})
    expect(report.executionAuthorized).toBe(false)
    expect(report.aggregate).toBe('Unverified')
    expect(receiptFor('queue',[{kind:'simulation',id:'queue',data:{...receipt,fault:'missing'}}])).toBeUndefined()
  })
  it('preserves the reviewed conflict when a new draft agrees with the proposed implementation',()=>{
    const data=study()
    const draft:Assignment={
      id:'new',target:'queue',targetName:'Queue',author:'Operator',type:'assignment',
      relation:'compose',status:'draft',rationale:'Trial',createdAt:'2026-12-31T18:00:00Z',
      providers:['web-console','agent-manager'],successors:[],worldRevision:1,versions:{}
    }
    data.docs.push({kind:'decision',id:draft.id,data:draft})
    expect(checkScope(data,data.index,'queue').rows.at(-1)?.conflict).toBe(false)
    const mapped={...data,links:[{id:'approved',target:'queue',system:'agent-manager',relation:'reuse',status:'accepted',rationale:'Use one'}]}
    expect(checkScope(mapped,data.index,'queue').rows.at(-1)?.conflict).toBe(true)
    const replace:Assignment={...draft,id:'old',status:'accepted',relation:'replace',providers:['device-control'],
      successors:['other-provider'],createdAt:'2026-12-30T18:00:00Z'}
    data.docs.push({kind:'decision',id:replace.id,data:replace})
    expect(checkScope(data,data.index,'queue').rows.at(-1)?.conflict).toBe(true)
    replace.successors=['web-console','agent-manager']
    expect(checkScope(data,data.index,'queue').rows.at(-1)?.conflict).toBe(false)
  })
  it('requires every replacement without displacing an unaffected provider',()=>{
    const data=study()
    const revised=['web-console','device-control']
    const replace:Assignment={id:'change',target:'queue',targetName:'Queue',author:'Reviewer',type:'assignment',
      relation:'replace',status:'accepted',rationale:'Keep sharing, update attachment',providers:['agent-manager'],
      successors:['device-control'],createdAt:'2026-12-31T18:00:00Z',worldRevision:1,versions:{}}
    data.docs.push({kind:'decision',id:replace.id,data:replace})
    const mapped={...data,links:revised.map(system=>({id:system,target:'queue',system,relation:'reuse',status:'accepted',rationale:'Review'}))}
    function conflict(providers:string[]){
      data.docs[2]=release('queue',5,13000,['lease'],providers)
      return checkScope(mapped,data.index,'queue').rows.at(-1)?.conflict
    }
    expect(conflict(revised)).toBe(false)
    expect(conflict([...revised,'agent-manager'])).toBe(true)
    expect(conflict(['device-control'])).toBe(true)
    expect(conflict(['web-console'])).toBe(true)
  })
  it('invalidates only receipts affected by changes to scope, intent or provider revision',() => {
    const data = study()
    const c = contractFor('desk',data.docs,data.index)
    const original = subject(data,data.index,c)
    data.docs[4] = release('badge',2,1,[])
    data.world.revision++
    expect(subject(data,data.index,c)).toBe(original)
    data.docs.push({kind:'contract',id:'queue',data:{...contractFor('queue',data.docs,data.index),guard:false,revision:1}})
    expect(subject(data,data.index,c)).not.toBe(original)
    data.docs.pop()
    const assignment: Assignment = {
      id:'no-reuse',target:'queue',targetName:'Queue',author:'Operator',type:'assignment',
      relation:'build',status:'draft',rationale:'Avoid shared access',createdAt:'2026-12-31T18:00:00Z',
      providers:[],successors:[],worldRevision:1,versions:{},
    }
    data.docs.push({kind:'decision',id:assignment.id,data:assignment})
    expect(subject(data,data.index,c)).not.toBe(original)
    expect(checkScope(data,data.index,'desk').rows[1]?.conflict).toBe(true)
    data.docs.pop()
    data.systems[0] = {...system('web-console'),revision:'r2'}
    expect(subject(data,data.index,c)).not.toBe(original)
  })
})
