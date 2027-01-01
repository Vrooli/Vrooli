import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { ArrowUpRight, Crosshair, Minus, Plus } from 'lucide-react'
import {
  useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState,
  type KeyboardEvent, type PointerEvent,
} from 'react'
import { useAtlas } from '../context'
import type { Tile } from '../model'
import { drop, fmt, type Placement } from './hierarchy'
import {
  LayoutIndex, bound, center, clamp, flight, hit, home, minimap, zoom,
  type Box, type Camera, type Layout, type Point, type Size,
} from './layout'
import { gradient, metrics, type Palette } from './palette'
import { clearWidths, paintMap, paintMini } from './paint'

interface MapProps {
  palette: Palette
  mode: Layout
  dense: boolean
  base: string
  arranging: boolean
  onCenter: (id: string)=>void
  onSelect: (id: string)=>void
  onPlace: (tile: Tile, placement: Placement)=>void
  onMenu: (tile: Tile, point: Point)=>void
  onZoom: ()=>void
}

function useCamera() {
  const [camera, setCamera] = useState(home)
  const current = useRef(home)
  const raf = useRef(0)
  const cancel = useCallback(() => {
    cancelAnimationFrame(raf.current)
    raf.current = 0
  }, [])
  const update = useCallback((next: Camera) => {
    cancel()
    current.current = next
    setCamera(next)
  }, [cancel])
  const fly = useCallback((view: Size, next: Camera, instant = false) => {
    cancel()
    const travel = flight(view, current.current, next)
    if (instant || !travel.duration || document.body.dataset.motion === 'off' || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      update(next)
      return
    }
    const start = performance.now()
    function step(now: number) {
      const ms = now - start
      current.current = travel.at(ms)
      setCamera(current.current)
      raf.current = ms < travel.duration ? requestAnimationFrame(step) : 0
    }
    raf.current = requestAnimationFrame(step)
  }, [cancel, update])
  useEffect(() => cancel, [cancel])
  return {camera, current, update, cancel, fly, raf}
}

function Legend({palette, minimum, radial}: { palette: Palette; minimum: boolean; radial: boolean }) {
  const { metric, tint, scale } = palette
  const area = radial ? 'Arc' : 'Area'
  if (!palette.active) {
    const description = {
      'Sector': 'Hue · sector   /   Intensity · mapped share',
      'Mapping': 'Teal · majority mapped   /   Orange · majority planned',
      'Planned %': 'Teal · mapped   /   Red · planned',
      'Work': 'Blue · has briefs, connections, decisions, releases or simulations',
    }
    if (!palette.tree.count('')) return <div className="plan-key">{area+' · equal siblings   /   Add applications to size the map by count'}</div>
    return <div className="plan-key">{area} {i18n.t(strings.atlas.plan.appCount)} {minimum && '(minimum tile size)'}   /   {description[tint]}</div>
  }
  return <div className="plan-key"><span>{area} {i18n.t(strings.atlas.plan.apps)}</span>
    {scale.value !== null && <span>0 <i style={{background:gradient(metric)}}/> {scale.label}{metric === 'tam' && '+'}</span>}
    <span>{i18n.t(strings.atlas.plan.unknown)}</span>
    {palette.tree.summary().matches > 0 && <span>{i18n.t(strings.atlas.plan.inventoryNameMatch)}</span>}
  </div>
}

function location(e: PointerEvent<HTMLCanvasElement>) {
  const r = e.currentTarget.getBoundingClientRect()
  return { x:e.clientX-r.left, y:e.clientY-r.top }
}
const distance = (a: Point, b: Point) => Math.hypot(a.x-b.x, a.y-b.y)
const midpoint = (box:Box) => ({ x:box.x + box.w/2, y:box.y + box.h/2 })
interface Hover extends Point { box: Box; caption?: string }

export function PlanMap({ palette, mode, dense, arranging, base, onCenter, onSelect, onPlace, onMenu, onZoom }: MapProps) {
  const {target, prefs, pinned, open, notify, world, tiles} = useAtlas()
  const tree = palette.tree
  const canvas = useRef<HTMLCanvasElement>(null)
  const miniature = useRef<HTMLCanvasElement>(null)
  const boxes = useRef<Box[]>([])
  const pointers = useRef(new Map<number,Point>())
  const drag = useRef<{origin: Point; moving: boolean; item?: Tile}>()
  const [hover, setHover] = useState<Hover>()
  const [expanded, setExpanded] = useState(new Set<string>())
  const [folded, setFolded] = useState(new Set<string>())
  const [size, setSize] = useState({w:0,h:0})
  const [minimum, setMinimum] = useState(false)
  const [loaded, setLoaded] = useState(false)
  const {camera, current, update, cancel, fly, raf} = useCamera()
  const index = useMemo(() => new LayoutIndex(tree, size), [tree,size])
  const radial = mode === 'Branches', overview = mode === 'Overview'
  const focusable = radial && target && target!==base && tree.children(target).length>0
  const showCenter = !!(radial && (base || focusable))
  const mobile = window.innerWidth <= 760
  const showMini = camera.z > 1.1 && !radial
  const miniDrag = useRef<number>()
  const [movingMini, setMovingMini] = useState(false)
  const [above, setAbove] = useState(false)
  const [grab, setGrab] = useState(false)
  const [refocus, setRefocus] = useState(0)
  const [tipRef, setTipRef] = useState<HTMLDivElement | null>(null)

  useLayoutEffect(() => {
    const node = canvas.current
    if (!node) return
    const measure = () => setSize(prev => {
      const w = node.clientWidth, h = node.clientHeight
      return w === prev.w && h === prev.h ? prev : { w, h }
    })
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(node)
    let active = true
    void document.fonts.ready.then(() => {
      if (active) { clearWidths(); setLoaded(true) }
    })
    return () => { observer.disconnect(); active = false }
  }, [])

  const prior = useRef<{target:string; mode:Layout; base:string; size:Size; tiles:Tile[]; refocus:number}>()
  useLayoutEffect(() => {
    if (!size.w || !size.h) return
    const prev = prior.current
    prior.current = {target, mode, base, size, tiles, refocus}
    setHover(undefined)
    // The first wheel or pinch on Overview has already applied its transformation.
    if (prev?.mode === 'Overview' && mode === 'Tiles' && !target && current.current.z > 1) return
    if (prev && prev.target===target && prev.tiles===tiles && prev.mode===mode && prev.base===base && prev.refocus===refocus) {
      // Inventory refreshes change the markings, never the user's camera.
      if (prev.size===size) return
      const c = current.current
      if (!target || c.z===1) {
        update(bound(size, {z:c.z,x:c.x*size.w/prev.size.w,y:c.y*size.h/prev.size.h}))
        return
      }
    }
    const path = new Set(tree.path(target).map(t=>t.id))
    setExpanded(path)
    setFolded(current=>new Set([...current].filter(id=>!path.has(id))))
    const destination = overview ? home : radial ? index.orbit(target,base) : index.frame(target)
    fly(size, destination, !prev || prev.mode !== mode || base !== prev.base)
  }, [size,target,mode,tiles,tree,index,base,fly,update,current,overview,radial,refocus])

  const activeHover = radial ? hover?.box.tile.id : undefined
  useLayoutEffect(() => {
    const node = canvas.current
    const brush = node?.getContext('2d')
    if (!node || !brush || !size.w || !size.h) return
    const scale = Math.min(window.devicePixelRatio,2)
    const width = Math.round(size.w*scale), height = Math.round(size.h*scale)
    if (node.width !== width || node.height !== height) {
      node.width = width
      node.height = height
    }
    brush.setTransform(scale,0,0,scale,0,0)
    const result = paintMap(brush,index,camera,palette,{
      selected:target, pinned:new Set(pinned), mobile, overview, radial, base, dense, expanded, folded, hover:activeHover,
      large:prefs.largeLabels, numbers:prefs.showValues, metric:palette.active,
    })
    boxes.current = result.boxes
    setMinimum(result.minimumUsed)
    const mini = miniature.current?.getContext('2d')
    if (mini && showMini) {
      paintMini(mini,index,camera,palette)
      // Keep the control away from a small selected tile. Never jump under a captured pointer.
      if (!movingMini && !raf.current) {
        const focus = boxes.current.find(b => b.tile.id === target)
        setAbove(!!focus && focus.w < size.w*.6 && focus.h < size.h*.6 &&
          focus.x+focus.w > size.w - mini.canvas.clientWidth-20 && focus.y+focus.h > size.h - mini.canvas.clientHeight-20)
      }
    }
  }, [size,index,camera,palette,target,pinned,mobile,overview,radial,base,dense,expanded,folded,activeHover,prefs,loaded,showMini,movingMini,raf])

  const zoomAt = useCallback((factor: number, anchor?: Point) => {
    if (!size.w || !size.h) return
    const destination = zoom(size,current.current,factor,anchor)
    if (overview && destination.z > 1) onZoom()
    if (destination.z === 1) setExpanded(new Set())
    setHover(undefined)
    update(destination)
  }, [size, current, onZoom, overview, update])
  const fit = () => { setHover(undefined); setExpanded(new Set()); setFolded(new Set()); fly(size,home) }

  useEffect(() => {
    const node = canvas.current
    if (!node) return
    const wheel = (e: WheelEvent) => {
      e.preventDefault()
      const units = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? size.h : 1
      zoomAt(Math.exp(-clamp(e.deltaY*units,-150,150)*.003), {x:e.offsetX,y:e.offsetY})
    }
    node.addEventListener('wheel',wheel,{passive:false})
    return () => node.removeEventListener('wheel',wheel)
  }, [zoomAt,size.h])

  function select(box: Box, toggle = false) {
    const {tile} = box
    const id = tile.id
    setHover(undefined)
    if (!overview && tree.children(id).length && (toggle || (id===target && (box.head || folded.has(id))))) {
      const fold = !!box.head
      const hidden = new Set(folded), visible = new Set(expanded)
      if (fold) { hidden.add(id); visible.delete(id) }
      else { hidden.delete(id); visible.add(id) }
      setFolded(hidden)
      setExpanded(visible)
      return
    }
    if (target === id) setRefocus(n => n+1)
    onSelect(id)
  }
  const focus = (e: PointerEvent<HTMLCanvasElement>) => {
    if (e.button !== 0) return
    cancel()
    setHover(undefined)
    const point = location(e)
    pointers.current.set(e.pointerId,point)
    e.currentTarget.setPointerCapture(e.pointerId)
    const item = arranging ? hit(boxes.current,point)?.tile : undefined
    drag.current = {origin:point,item,moving:pointers.current.size > 1}
    setGrab(true)
  }
  const move = (e: PointerEvent<HTMLCanvasElement>) => {
    const point = location(e), last = pointers.current.get(e.pointerId), gesture = drag.current
    const box = hit(boxes.current,point)
    if (!last || !gesture) {
      if (!raf.current && e.pointerType !== 'touch') setHover(box ? {box,...point} : undefined)
      return
    }
    if (!gesture.moving && distance(point,gesture.origin)<4) return
    gesture.moving = true
    pointers.current.set(e.pointerId,point)
    const dx = point.x-last.x, dy = point.y-last.y
    const c = current.current
    if (pointers.current.size >= 2) {
      const other = Array.from(pointers.current.values()).find(p => p !== point)
      if (!other) return
      zoomAt(distance(point,other)/Math.max(1,distance(last,other)),other)
      return
    }
    if (gesture.item && arranging) {
      const place = box && drop(tree,gesture.item,box.tile)
      const dest = place ? boxes.current.find(b => b.tile.id === (place.before ?? place.parent)) : undefined
      const hint = place ? (place.before ? 'before ' : 'into ') + (dest?.tile.name ?? world.name) : 'Choose a sibling or parent'
      setHover(box ? {...point,box:dest ?? box,caption:gesture.item.name+' → '+hint} : undefined)
    } else {
      update(bound(size,{z:c.z,x:c.x+dx,y:c.y+dy}))
    }
  }
  const finish = (e: PointerEvent<HTMLCanvasElement>) => {
    pointers.current.delete(e.pointerId)
    const gesture = drag.current
    if (pointers.current.size > 0) {
      if (gesture) { gesture.moving = true; gesture.item = undefined }
      return
    }
    drag.current = undefined
    setGrab(false)
    setHover(undefined)
    if (!gesture || e.type !== 'pointerup') return
    const b = hit(boxes.current,location(e))
    if (gesture.item && arranging) {
      if (!gesture.moving) return open('edit',gesture.item.id)
      const place = b && drop(tree,gesture.item,b.tile)
      if (place) onPlace(gesture.item,place)
      else notify('Drop on a sibling or a parent one level above.')
    } else if (b && !gesture.moving) {
      select(b,e.shiftKey)
    }
  }
  const panMini = (e: PointerEvent<HTMLCanvasElement>) => {
    if (miniDrag.current !== e.pointerId) return
    const rect = e.currentTarget.getBoundingClientRect()
    const relative = {x:(e.clientX-rect.left)/rect.width,y:(e.clientY-rect.top)/rect.height}
    update(minimap(size,current.current.z,relative))
  }
  const releaseMini = (e: PointerEvent<HTMLCanvasElement>) => {
    if (miniDrag.current !== e.pointerId) return
    if (e.type === 'pointerup') panMini(e)
    miniDrag.current = undefined
    setMovingMini(false)
  }
  const keyboard = (e: KeyboardEvent<HTMLCanvasElement>) => {
    const key = e.key, mini = e.currentTarget === miniature.current
    const active = hover?.box ?? boxes.current.find(b => b.tile.id === target)
    const point = active ? midpoint(active) : center(size)
    const dx = Number(key==='ArrowRight') - Number(key==='ArrowLeft')
    const dy = Number(key==='ArrowDown') - Number(key==='ArrowUp')
    if (dx || dy) {
      if (mini || e.shiftKey) {
        setHover(undefined)
        update(bound(size, { z:camera.z, x:camera.x-dx*size.w*.3, y:camera.y-dy*size.h*.3 }))
      } else {
        const nearest = boxes.current.reduce<{score:number; box?:Box}>((best,b) => {
          const p = midpoint(b), x = p.x-point.x, y = p.y-point.y
          const advance = x*dx+y*dy
          const score = advance + 2*Math.abs(x*dy-y*dx)
          return advance > 1 && score < best.score && p.x >= 0 && p.x <= size.w && p.y >= 0 && p.y <= size.h
            ? {score,box:b} : best
        },{score:Infinity}).box ?? (!active ? boxes.current[0] : undefined)
        if (nearest) setHover({box:nearest,...midpoint(nearest)})
      }
    } else if (key === '+' || key === '=') zoomAt(1.55,point)
    else if (key === '-') zoomAt(.65,point)
    else if (key === 'Home' || key === '0') fit()
    else if (key === 'Escape') { cancel(); setHover(undefined) }
    else if (key === 'Backspace') onSelect(tree.byId.get(target)?.parent ?? '')
    else if (key === 'Enter' || key === ' ') {
      if (active) select(active,e.shiftKey)
      else open('plan-inspect')
    } else if (key === 'F2' && active && world.id !== 'scale') open('edit',active.tile.id)
    else if ((key === 'ContextMenu' || (key === 'F10' && e.shiftKey)) && active) {
      const r = e.currentTarget.getBoundingClientRect()
      onMenu(active.tile,{x:r.left+point.x,y:r.top+point.y})
    } else return
    e.preventDefault()
    e.stopPropagation()
  }

  const card = hover?.box.tile
  const value = card ? palette.get(card) : undefined
  const summary = card ? tree.summary(card.id) : undefined
  const details = palette.active ? metrics[palette.metric][0]+' · '+(value?.label ?? '—')
    : summary?.apps ? fmt(summary.apps)+' apps · '+fmt(summary.apps-summary.mapped)+' planned'
      : card ? tree.childLabel(card.id) || 'No apps yet' : ''
  return <div className="plan-stage">
    <canvas ref={canvas} className="plan-map" tabIndex={0}
      aria-label={i18n.t(strings.atlas.plan.planMapUseArrowsToExploreEnterTo)}
      style={{cursor:grab ? 'grabbing' : hover ? 'pointer' : 'grab'}}
      onPointerDown={focus} onPointerMove={move} onPointerUp={finish} onPointerCancel={finish} onLostPointerCapture={finish}
      onPointerLeave={()=>setHover(undefined)} onBlur={()=>setHover(undefined)}
      onKeyDown={keyboard} onContextMenu={e=>{
        const b = hit(boxes.current,{x:e.nativeEvent.offsetX,y:e.nativeEvent.offsetY})
        e.preventDefault()
        pointers.current.clear()
        drag.current = undefined
        setGrab(false)
        setHover(undefined)
        if (b) onMenu(b.tile,{x:e.clientX,y:e.clientY})
      }}/>
    {hover && card && <>
      {!radial && <div className="plan-highlight" style={{left:hover.box.x+6,top:hover.box.y+6,width:hover.box.w,height:hover.box.h}}/>}
      {(prefs.tooltips || hover.caption) && <div className="plan-tip" role="status" ref={setTipRef} style={{
        left:clamp(hover.x+18,4,size.w-(tipRef?.offsetWidth ?? 245)),
        top:clamp(hover.y+18,4,size.h-(tipRef?.offsetHeight ?? 120)),
      }}>{hover.caption ?? <><strong>{card.name}</strong><span>{details}</span>
        {value?.detail && <small>{value.detail}</small>}
        <small>{card.kind === 'app' ? 'Inspect app' : 'Focus branch'}</small></>}</div>}
    </>}
    {showMini && <div className={'plan-mini'+(above ? ' above' : '')}>
      <canvas ref={miniature} width={304} height={184} tabIndex={0}
        aria-label={i18n.t(strings.atlas.plan.minimapDragOrUseArrowKeysToPan)} onKeyDown={keyboard}
        style={{cursor:movingMini ? 'grabbing' : 'grab'}}
        onPointerDown={e=>{
          if (e.button !== 0 || miniDrag.current !== undefined) return
          cancel()
          setHover(undefined)
          miniDrag.current=e.pointerId
          e.currentTarget.setPointerCapture(e.pointerId)
          setMovingMini(true)
          panMini(e)
        }}
        onPointerMove={panMini} onPointerUp={releaseMini} onPointerCancel={releaseMini} onLostPointerCapture={releaseMini}/>
    </div>}
    <div className="plan-zoom">
      <button type="button" aria-label={i18n.t(strings.atlas.plan.zoomOut)} onClick={()=>zoomAt(.65)}><Minus size={14}/></button>
      <button type="button" aria-label={i18n.t(strings.atlas.plan.fitPlan)} onClick={fit}>{Math.round(camera.z*100)}%</button>
      <button type="button" aria-label={i18n.t(strings.atlas.plan.zoomIn)} onClick={()=>zoomAt(1.55)}><Plus size={14}/></button>
    </div>
    <Legend palette={palette} minimum={minimum} radial={radial}/>
    {showCenter ? <button className="btn plan-center" onClick={()=>onCenter(focusable?target:'')}>
      <Crosshair size={15}/>{focusable?'Center branch':'Show full tree'}
    </button> : <button type="button" className="btn plan-compare" onClick={()=>open('routes')}>{i18n.t(strings.atlas.plan.comparePaths)} <ArrowUpRight size={13}/></button>}
  </div>
}
