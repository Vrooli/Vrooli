import {describe, expect, it} from 'vitest'
import {changePlace,placeUrl,readPlace} from './navigation'
import {applyChanges,project} from './projection'
import {searchRecords} from './searchRecords'
import {stressCut} from './scale'

const base='http://atlas.local'
describe('Atlas locations',()=>{
  it.each([
    ['/ontology','plan','','repository'],
    ['/graph','systems','','learning'],
    ['/connect','connect','','learning'],
    ['/planning','plan','proposals','learning'],
    ['/settings','plan','settings','learning'],
    ['/?scale','plan','','scale'],
    ['/#bridge/428/agent-manager','connect','','learning']
  ])('retains direct entry at %s',(path,view,panel,world)=>{
    expect(readPlace(new URL(path,base))).toMatchObject({view,panel,world})
  })
  it('opens observed inventory and respects a named world on direct panel links',()=>{
    expect(readPlace(new URL('/graph',base)).system).toBe('inventory')
    expect(readPlace(new URL('/?world=labs#routes',base),'learning')).toMatchObject({world:'labs',panel:'routes'})
  })
  it('preserves opaque IDs, proxy mount and query flags across reload',()=>{
    const url=new URL(base+'/apps/tech-tree-designer/proxy/?theme=night')
    const place=changePlace(readPlace(url),{view:'systems',system:'scenario: device',target:'a/b%?#',panel:'contracts',focus:'契約',world:'A & B'})
    const href=new URL(placeUrl(place,url))
    expect(readPlace(href)).toEqual(place)
    expect(href.searchParams.get('theme')).toBe('night')
    expect(href.pathname).toBe('/apps/tech-tree-designer/proxy/')
    expect(changePlace(place,{world:'blank'})).toMatchObject({target:'',system:'',view:'plan',panel:'',focus:''})
  })
  it('retains the shared selection when changing perspectives',()=>{
    const entry=readPlace(new URL(base+'/#bridge/428/agent-manager'))
    expect(changePlace(entry,{view:'plan'})).toMatchObject({target:'seat-handoff',system:'agent-manager'})
  })
})

describe('immutable revision projections',()=>{
  it('inverts an edit, creation and tombstone without aliasing two kinds',()=>{
    const source=[
      {kind:'thought',id:'a',data:{id:'a',body:'Original'}},
      {kind:'release',id:'a',data:{id:'a',cost:0}}
    ]
    const change=applyChanges(source,[{kind:'thought',id:'a',data:{id:'a',body:'Revised'}},
      {kind:'release',id:'a',data:{},remove:true},{kind:'tile',id:'b',data:{id:'b'}}],5)
    expect(change.docs).toHaveLength(2)
    expect(source[0]?.data.body).toBe('Original')
    const restored=applyChanges(change.docs,change.inverse,6)
    expect(restored.docs).toEqual(source.map(s=>({...s,revision:6})))
  })
  it('excludes children of archived placements from global search',()=>{
    const result=searchRecords({tiles:[
      {kind:'sector',id:'old',name:'Legacy',archived:true,parent:''},
      {kind:'domain',id:'nested',name:'Obsolete',parent:'old'}
    ],docs:[],links:[],systems:[]},'Obsolete',10)
    expect(result.total).toBe(0)
  })
  it('recovers the original thought by a later reason, trigger, interpretation or finding',()=>{
    const at='2026-12-31T12:00:00Z'
    const docs=[
      {kind:'thought',id:'lab',data:{at,id:'lab',body:'Where do we start?',by:'Ava',reference:'',source:'Text'}},
      {kind:'belief',id:'lab',data:{at,id:'lab',targets:[],systems:[],priority:2,structure:{unknown:'Recover the context?'}}},
      {kind:'resolution',id:'r',data:{at,id:'r',thought:'lab',choice:'Test the relay',reason:'A'.repeat(160)+' Readers disagree',trigger:'A new console',review:'',basis:''}},
      {kind:'evidence',id:'ev',data:{at,id:'ev',thought:'lab',stance:'Challenges',finding:'Readers disagree after attach',source:'log.txt',expires:''}},
      {kind:'evidence',id:'ev2',data:{at,id:'ev2',thought:'deleted',stance:'Challenges',finding:'orphan',source:'log.txt',expires:''}}
    ]
    const lookup=(q:string)=>searchRecords({tiles:[],systems:[],links:[],docs},q,10)
    for (const q of ['recover the context','new console','readers disagree','log.txt','relay']) {
      expect(lookup(q).total).toBe(1)
      expect(lookup(q).hits[0]?.place).toEqual({panel:'knowledge',focus:'lab'})
    }
    expect(lookup('A Readers').hits[0]?.label).toContain('Readers disagree')
    expect(lookup('orphan').total).toBe(0)
  })
  it('reaches the final placement even with a one-item search window',async()=>{
    const {docs}=await stressCut()
    const {tiles}=project(docs)
    expect(tiles).toHaveLength(202220)
    expect(tiles.filter(t=>t.kind==='app')).toHaveLength(200000)
    const {hits,total}=searchRecords({tiles,docs,links:[],systems:[]},'202220',1)
    expect(total).toBe(1)
    expect(hits[0]?.place.target).toBe('202220')
    expect(tiles.some(t=>t.name.includes('undefined'))).toBe(false)
  })
})
