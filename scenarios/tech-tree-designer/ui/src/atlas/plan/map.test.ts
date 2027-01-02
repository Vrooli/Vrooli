import { beforeAll, describe, expect, it } from 'vitest'
import { project } from '../projection'
import { stressCut } from '../scale'
import { Hierarchy, drop, placementChanges, validateTile } from './hierarchy'
import { LayoutIndex, flight, hit, home, minimap, zoom, type Detail } from './layout'
import type { Connection, Tile } from '../model'

const plan: Tile[] = [
  {kind:'sector',parent:'',name:'Education',id:'school'},
  {kind:'domain',parent:'school',name:'Remote labs',id:'labs'},
  {kind:'capability',parent:'labs',name:'Transfer control',id:'handoff'},
  {kind:'capability',parent:'labs',name:'Record results',id:'results'},
  {kind:'app',parent:'handoff',name:'Control desk',id:'desk',description:'Take the next turn.'},
  {kind:'app',parent:'handoff',name:'Turn queue',id:'queue'},
  {kind:'app',parent:'handoff',name:'Reconciliation',id:'audit'},
]
function connection(relation:string,system:string,status='accepted'):Connection {
  return {id:system,relation,system,status,target:'desk',rationale:'Evidence still needed.'}
}
const detail:Detail = {mobile:false,dense:false,metric:false,overview:false,expanded:new Set()}
function tile(tree:Hierarchy,id:string) {
  const item = tree.byId.get(id)
  if (!item) throw new Error(id)
  return item
}

describe('placement and scope identity',()=>{
  it('separates matching names and accepted mappings, deduplicating multiple providers',()=>{
    const links = [connection('reuse','a','proposed'),connection('replace','b')]
    const systems = [{id:'x',kind:'scenario',name:'Control desk',source:'SDA',dependencies:[]}]
    expect(new Hierarchy(plan,links,systems).summary()).toEqual({apps:3,mapped:0,matches:1})
    links.push(connection('reuse','c'),connection('compose','d'))
    const tree = new Hierarchy(plan,links,systems)
    expect(tree.summary('school')).toEqual({apps:3,mapped:1,matches:1})
    expect(tree.summary('results')).toEqual({apps:0,mapped:0,matches:0})
    const archived = new Hierarchy(plan.map(t=>t.id==='labs'?{...t,archived:true}:t),links,systems)
    expect(archived.summary()).toEqual({apps:0,mapped:0,matches:0})
    expect(archived.has('desk')).toBe(false)
    expect(archived.path('desk').map(t=>t.id)).toEqual(['school','labs','handoff','desk'])
  })
  it('moves without re-identifying the app, keeps the source immutable and rejects duplicate ownership',()=>{
    const tree = new Hierarchy(plan)
    const desk = tile(tree,'desk')
    const target = drop(tree,desk,tile(tree,'results'))
    expect(target).toEqual({parent:'results'})
    expect(placementChanges(tree,{...desk,...target},0)).toEqual([
      {kind:'tile',id:'desk',data:{...desk,parent:'results',order:1}},
    ])
    expect(tree.children('results')).toHaveLength(0)
    expect(validateTile(tree,{...desk,name:' Turn   Queue '})).toMatch(/already/)
    expect(validateTile(tree,{...desk,parent:'labs'})).toMatch(/parent/)
    expect(drop(tree,tile(tree,'results'),desk)).toEqual({parent:'labs',before:'handoff'})
    expect(drop(tree,desk,tile(tree,'school'))).toBeUndefined()
  })
  it('establishes an unambiguous position when existing order keys collide',()=>{
    const tree = new Hierarchy(plan)
    const changed = placementChanges(tree,tile(tree,'audit'),1)
    const byId = new Map(changed.map(c=>[c.id,c]))
    const revised = project(plan.map(t=>byId.get(t.id) ?? {kind:'tile',id:t.id,data:t}))
    expect(new Hierarchy(revised.tiles).children('handoff').map(t=>t.id)).toEqual(['desk','audit','queue'])
  })
})

describe('200,000 app camera',()=>{
  let tree:Hierarchy
  let apps:Tile[]
  beforeAll(async()=>{
    const snapshot = await stressCut()
    const {tiles} = project(snapshot.docs)
    tree = new Hierarchy(tiles)
    apps = tiles.filter(t=>t.kind==='app')
    expect(tree.count('')).toBe(200000)
    expect(tree.byId.size).toBe(202220)
  },15000)
  it.each([{w:1090,h:744},{w:378,h:640},{w:308,h:460}])('finds 100 dispersed leaves in $w × $h without offscreen traversal',size=>{
    const layout = new LayoutIndex(tree,size)
    const options = {...detail,mobile:size.w<760}
    const initial = layout.layout(home,options)
    expect(initial.boxes.length).toBeLessThanOrEqual(220)
    expect(initial.boxes.length).toBeGreaterThanOrEqual(20)
    if (!options.mobile) expect(initial.boxes.length).toBe(220)
    for (let i=0;i<100;i++) {
      const app = apps[Math.floor((apps.length-1)*i/99)]
      if (!app) throw new Error('Missing app')
      const camera = layout.frame(app.id)
      const result = layout.layout(camera,{...options,expanded:new Set(tree.path(app.id).map(t=>t.id))})
      const box = result.boxes.find(b=>b.tile.id===app.id)
      if (!box) throw new Error('Could not locate '+app.id)
      expect(result.boxes.length).toBeLessThan(800)
      expect(box.x+box.w).toBeGreaterThan(0)
      expect(box.y+box.h).toBeGreaterThan(0)
      expect(box.x).toBeLessThan(size.w)
      expect(box.y).toBeLessThan(size.h)
      expect(hit(result.boxes,{x:box.x+box.w/2,y:box.y+box.h/2})?.tile.id).toBe(app.id)
      const radial = layout.orbit(app.id,'')
      expect(Number.isFinite(radial.z)).toBe(true)
    }
  })
  it('reaches applications with the wheel alone and collapses to the same overview',()=>{
    const size = {w:1090,h:750}, cursor = {x:348.8,y:225}
    const layout = new LayoutIndex(tree,size)
    const before = layout.layout(home,detail)
    let camera = home
    for (let step=0;step<11;step++) camera = zoom(size,camera,Math.exp(.435),cursor)
    const reached = layout.layout(camera,detail)
    expect(reached.boxes.some(b=>b.tile.kind==='app')).toBe(true)
    for (let step=0;step<12;step++) camera = zoom(size,camera,Math.exp(-.435),cursor)
    expect(camera.z).toBe(1)
    expect(layout.layout(camera,detail).boxes).toEqual(before.boxes)
  })
  it('preserves the zoom anchor and moves immediately with the minimap',()=>{
    const size = {w:1090,h:750}, point = {x:440,y:599}
    const next = zoom(size,home,3,point)
    expect((point.x-next.x)/next.z).toBeCloseTo(point.x)
    expect((point.y-next.y)/next.z).toBeCloseTo(point.y)
    const pressed = minimap(size,3,{x:.1,y:.2}), moved = minimap(size,3,{x:.5,y:.5})
    expect(pressed.x).toBe(0)
    expect(moved.x).toBe(-1090)
    expect(moved.y).toBe(-750)
  })
  it('shows geographic context on long jumps and lands exactly on target',()=>{
    const size={w:1090,h:750}, layout = new LayoutIndex(tree,size)
    const start = layout.frame(apps[0]?.id ?? ''), end = layout.frame(apps[apps.length-1]?.id ?? '')
    const travel = flight(size,start,end)
    expect(travel.duration).toBeLessThanOrEqual(1250)
    expect(travel.at(travel.duration/2).z).toBeLessThan(3)
    expect(travel.at(travel.duration)).toEqual(end)
  })
  it('keeps newly added empty sectors reachable without counting a fictitious app',()=>{
    const tiny: Tile = {id:'new',name:'New sector',kind:'sector',parent:''}
    const updated = new Hierarchy([...tree.byId.values(),tiny])
    const size={w:1090,h:750}, layout = new LayoutIndex(updated,size)
    const map = layout.layout(home,detail)
    expect(map.minimumUsed).toBe(true)
    expect(updated.count(tiny.id)).toBe(0)
    expect(updated.count('')).toBe(200000)
    expect(map.boxes.find(b=>b.tile===tiny)?.w).toBeGreaterThan(20)
  })
})
