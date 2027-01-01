import type { Tile } from '../model'
import { fmt, kinds } from './hierarchy'
import { clamp, type Box, type Camera, type Detail, type LayoutIndex, type Point, type Rect, type Size } from './layout'
import type { Palette } from './palette'

export interface PaintOptions extends Detail {
  selected: string
  pinned: Set<string>
  radial: boolean
  base: string
  hover?: string
  numbers: boolean
  large: boolean
}

type Brush = CanvasRenderingContext2D
const alpha = (color: string, value: number) => color + Math.round(255 * value).toString(16).padStart(2, '0')

function contrast(hex: string, opacity: number) {
  const luminance = [0.2126, 0.7152, 0.0722].reduce((sum, weight, channel) => {
    const raw = parseInt(hex.slice(1 + channel * 2, 3 + channel * 2), 16)
    const c = (raw * opacity + (13 + 4 * channel) * (1-opacity)) / 255
    return sum + weight * (c <= .04045 ? c / 12.92 : ((c + .055) / 1.055) ** 2.4)
  }, 0)
  return luminance > .18 ? '#050609' : '#fff'
}

function rectangle(ctx: Brush, box: Rect, radius: number, fill: string | CanvasGradient, stroke?: string) {
  ctx.beginPath()
  ctx.roundRect(box.x, box.y, box.w, box.h, radius)
  ctx.fillStyle = fill
  ctx.fill()
  if (stroke) { ctx.strokeStyle = stroke; ctx.stroke() }
}

function circle(ctx: Brush, p: Point, r: number, fill: string, stroke?: string) {
  ctx.beginPath()
  ctx.arc(p.x, p.y, r, 0, Math.PI*2)
  ctx.fillStyle = fill
  ctx.fill()
  if (stroke) { ctx.strokeStyle = stroke; ctx.stroke() }
}

function font(ctx: Brush, size: number, weight = 620) {
  ctx.font = String(weight) + ' ' + String(size) + 'px InterAtlas, Arial, sans-serif'
}

function label(ctx: Brush, text: string, x: number, y: number, size: number, ink: string, weight = 620, width?: number) {
  font(ctx, size, weight)
  ctx.fillStyle = ink
  if (width) ctx.fillText(text, x, y, width)
  else ctx.fillText(text, x, y)
}

const widthCache = new Map<string, number>()
export const clearWidths = () => widthCache.clear()

function fit(ctx: Brush, name: string, width: number, size: number) {
  font(ctx, size)
  const measure = (text: string) => {
    const key = String(size) + '/' + text
    const found = widthCache.get(key)
    if (found !== undefined) return found
    const pixels = ctx.measureText(text).width
    if (widthCache.size >= 30000) widthCache.clear()
    widthCache.set(key, pixels)
    return pixels
  }
  if (measure(name) <= width) return name
  // Do not cut through a surrogate pair.
  const letters = Array.from(name)
  let lo = 0, hi = letters.length
  while (hi - lo > 1) {
    const mid = (lo + hi) >>> 1
    if (measure(letters.slice(0, mid).join('') + '…') > width) hi = mid
    else lo = mid
  }
  return lo ? letters.slice(0, lo).join('') + '…' : ''
}

function overview(ctx: Brush, box: Box, palette: Palette) {
  const { tile, x, y, w, h } = box
  const item = palette.get(tile), hue = item.color
  const children = palette.tree.children(tile.id)
  const p = Math.min(16, w*.09), size = clamp(w / 10, 12, 21)
  rectangle(ctx, box, 7, '#151922', hue+'78')
  if (h < 24) return
  label(ctx, fit(ctx, tile.name, w - p*2, size), x+p, y+p+size*.8, size, hue, 640)
  const total = palette.tree.summary(tile.id)
  const count = w > 132 && !palette.active && total.apps && palette.tint==='Sector'
  if (h > 68) label(ctx, fit(ctx, item.label + (count ? ' apps' : ''), w-p*2, 14), x+p,y+p+size+18,14,'white',590)
  if (h > 112 && w > 100 && total.apps) {
    label(ctx, String(Math.round(100 - total.mapped / total.apps * 100)) + '% planned', x+p,y+p+size+36,12,'#b8c1ce', 450)
  }
  const height = Math.min(50, h - p*2 - size - (h > 112 ? 48 : 26))
  if (height < 9 || !total.apps || !children.length) return
  const step = (w - 2*p) / children.length
  children.forEach((t, i) => {
    const { apps, mapped } = palette.tree.summary(t.id)
    const bar = apps ? height * (1 - mapped/apps) : 0
    const rect = {x: x+p+step*i, y:y+h-p-height, w:step*.84, h:height}
    rectangle(ctx, rect, 1.5, hue+'1f')
    if (bar) rectangle(ctx, { ...rect, y: y+h-p-bar, h: bar }, 1.5, hue+'cf')
  })
}

function drawTile(ctx: Brush, view: Size, box: Box, palette: Palette, opts: PaintOptions, path: Set<string>) {
  const { tile, x, y, w, h, head } = box
  const picked = tile.id === opts.selected
  const { color, label: amount, value } = palette.get(tile)
  const { apps, mapped, matches } = palette.tree.summary(tile.id)
  const metric = palette.active
  ctx.lineWidth = picked ? 2.5 : 1
  if (opts.overview) { overview(ctx, box, palette); return }
  if (head) {
    rectangle(ctx, box, 5, '#0d1118', picked ? '#ffffff' : path.has(tile.id) ? color : color+'74')
    const sz = head === 28 ? 13 : 11
    const numbers = w > 170 && opts.numbers && !!amount
    const space = numbers ? Math.max(59, amount.length*7+14) : 14
    label(ctx, fit(ctx,tile.name,(w-space)*1.07,sz), x+8,y+head*.69,sz,metric ? '#cedce6' : color,650,w-space)
    if (numbers) {
      ctx.textAlign = 'right'
      label(ctx,amount,x+w-9,y+head*.69,11,'#bbc1cc',520)
      ctx.textAlign = 'left'
    }
    return
  }
  const app = tile.kind === 'app'
  const intensity = app ? (mapped ? .64 : .35)
    : palette.tint === 'Sector' ? .4 + mapped/Math.max(1,apps)*.4 : .66
  let paint: string | CanvasGradient = alpha(color, metric ? .94 : intensity)
  if (metric && value !== null && w > 28 && h > 26) {
    paint = ctx.createLinearGradient(x,y,x+w*.46,y+h)
    paint.addColorStop(0,color+'fb')
    paint.addColorStop(1,color+'cf')
  }
  rectangle(ctx, box, Math.min(4,w/5,h/5), paint, picked ? '#fff' : undefined)
  const left = Math.max(0, x), top = Math.max(0, y)
  const vw = Math.min(view.w,x+w)-left, vh = Math.min(view.h,y+h)-top
  const sz = (vw > 165 && vh > 85 ? 17 : vw > 98 && vh > 60 ? 14 : vw > 64 ? 11 : 10) + (opts.large ? 2 : 0)
  if (vw > 22 && vh > sz + 3) {
    const width = vw - 6
    const first = fit(ctx,tile.name,width*1.07,sz)
    const words = tile.name.split(' ')
    const lines = words.length === 2 && vh > 2*sz+5 && first !== tile.name
      ? words.map(word => fit(ctx,word,width*1.07,sz)) : [first]
    const extra = opts.numbers && !!amount && vh > lines.length * (sz+3)+20 && vw > (app ? 57 : 42)
    const markerOffset = metric && matches && vh < 85 && vw < 170 ? 5 : 0
    const start = top + markerOffset + vh/2 + sz*.35 - (lines.length-1)*(sz+2)/2 - (extra ? 8 : 0)
    const ink = contrast(color, metric ? .94 : intensity)
    ctx.textAlign = 'center'
    lines.forEach((text,i) => {
      const brief = !extra && opts.numbers && !!amount && !app && text.endsWith('…') && text.length <= 4 && !metric
      label(ctx, brief ? fit(ctx,amount,width,sz) : text, left+vw/2,start+i*(sz+2),sz,ink,620,width)
    })
    if (extra) {
      const hint = !app && !metric && apps && palette.tint === 'Sector' && vw > 92 ? amount+' apps' : amount
      const small = sz > 13 ? 13 : 11
      label(ctx, fit(ctx,hint,width,small), left+vw/2,start+(lines.length-1)*(sz+2)+16,small,ink,460)
    }
    ctx.textAlign = 'left'
  }
  if (metric && matches && w > 45 && h > 48) {
    rectangle(ctx, {x:x+7,y:y+7,w:15,h:15}, 4, '#101624dd')
    ctx.strokeStyle = '#a9edcf'
    ctx.lineWidth = 1.6
    ctx.strokeRect(x+11.5,y+11.5,6,6)
  }
  if (picked) circle(ctx,{x:x+w/2,y:y+7},4,'white')
  if (opts.pinned.has(tile.id)) circle(ctx,{x:x+w-7,y:y+6},3,'#ffe6a1')
  if (!metric && app && !mapped && w > 9 && h > 9) {
    ctx.setLineDash([3,3])
    ctx.strokeStyle = color
    ctx.lineWidth = 1
    ctx.strokeRect(x+2,y+2,w-4,h-4)
    ctx.setLineDash([])
  }
}

export function paintMap(ctx: Brush, layout: LayoutIndex, camera: Camera, palette: Palette, opts: PaintOptions) {
  const { w, h } = layout.size
  ctx.letterSpacing = '-0.24px'
  ctx.fillStyle = '#0a0c10'
  ctx.fillRect(0, 0, w, h)
  if (opts.radial) return { boxes: branches(ctx, layout, camera, palette, opts), minimumUsed: false }
  const result = layout.layout(camera, opts)
  const path = new Set(layout.tree.path(opts.selected).map(t => t.id))
  for (const box of result.boxes) drawTile(ctx, layout.size, box, palette, opts, path)
  return result
}

export function paintMini(ctx: Brush, layout: LayoutIndex, camera: Camera, palette: Palette) {
  const { width, height } = ctx.canvas
  const sx = width / layout.size.w, sy = height / layout.size.h
  ctx.clearRect(0, 0, width, height)
  layout.overview((tile,r) => {
    ctx.fillStyle = palette.get(tile).color+'88'
    ctx.fillRect(r.x*sx+1,r.y*sy+1,r.w*sx-2,r.h*sy-2)
  })
  const x = -camera.x * sx / camera.z, y = -camera.y * sy / camera.z
  ctx.lineWidth = 3
  ctx.strokeStyle = '#fff'
  ctx.strokeRect(x,y,width/camera.z,height/camera.z)
  if (camera.z > 22) circle(ctx, {x:x+width/camera.z/2,y:y+height/camera.z/2}, 6, 'white', '#121720')
}

function branches(ctx: Brush, layout: LayoutIndex, camera: Camera, palette: Palette, opts: PaintOptions) {
  const { tree, size: {w,h} } = layout
  const z = camera.z, cx = camera.x + w*z/2, cy = camera.y + h*z/2
  const levels = Math.max(1,kinds.length - tree.path(opts.base).length)
  const R = Math.min(w,h)*.47*z
  const radius = (depth: number) => depth ? R*(.23+.67*depth/levels) : 0
  const point = (a:number,r:number) => ({ x:cx+r*Math.cos(a), y:cy+r*Math.sin(a) })
  const path = new Set(tree.path(opts.hover ?? opts.selected).map(t => t.id))
  const boxes: Box[] = []
  const nodes: { tile:Tile; at:Point; space:number; angle:number; depth:number; color:string; head:number }[] = []
  ctx.lineWidth = 1
  for (let d = 1; d <= levels; d++) circle(ctx,{x:cx,y:cy},radius(d),'transparent','#262a32')
  const expands = (id:string, depth:number, span:number) => {
    const count = tree.children(id).length
    if (!count || opts.folded?.has(id)) return false
    if (depth===1 || opts.expanded.has(id)) return true
    const room = span*radius(depth+1)/count
    return (opts.dense || z>=1.35) && room>=(opts.dense ? 5 : 15)
  }
  const visit = (id:string, depth:number, start:number, span:number) => {
    const children = tree.children(id)
    const r = radius(depth), parentAngle = start+span/2, p = point(parentAngle,r)
    for (const t of children) {
      const [left, width] = layout.angles(t, start, span)
      const mid = left+width/2, outer = radius(depth+1), at = point(mid, outer)
      const extent = radius(levels)*width/2 + (radius(levels)-r)/2 + 24
      const bound = point(mid, (radius(levels)+r)/2)
      if (!path.has(t.id) && (bound.x + extent < 0 || bound.y + extent < 0 || bound.x - extent > w || bound.y - extent > h)) continue
      const color = depth ? palette.get(t).color : tree.color(t)
      if (!depth) {
        const pad = Math.min(.005,width/5)
        ctx.beginPath()
        ctx.arc(cx,cy,R*.975,left+pad,left+width-pad)
        ctx.strokeStyle = color+'a0'
        ctx.lineWidth = 3
        ctx.stroke()
      }
      const control = (outer+r)/2
      const a = point(depth ? parentAngle : mid, control), b = point(mid, control)
      ctx.beginPath()
      ctx.moveTo(p.x,p.y)
      ctx.bezierCurveTo(a.x,a.y,b.x,b.y,at.x,at.y)
      ctx.lineWidth = path.has(t.id) ? 2.3 : depth ? 1 : 1.9
      ctx.strokeStyle = color+(path.has(t.id) ? 'ff' : depth ? '76' : '98')
      ctx.stroke()
      const head = Number(expands(t.id,depth+1,width))
      if (at.x >= -12 && at.y >= -12 && at.x <= w+12 && at.y <= h+12) {
        nodes.push({tile:t,at,space:width*outer,angle:mid,depth:depth+1,color,head})
      }
      if (head) visit(t.id, depth+1, left, width)
    }
  }
  visit(opts.base,0,-Math.PI/2,Math.PI*2)
  for (const {tile,at,space,angle,depth,color,head} of nodes) {
    const rad = Math.min((depth===1 ? 8 : 4)*Math.min(z,1.5),Math.max(1.05,space*.36))
    const active = tile.id === opts.selected || tile.id === opts.hover
    ctx.lineWidth = 1.5
    if (active) circle(ctx,at,rad+5,color+'45','#fff')
    circle(ctx,at,rad,tile.kind === 'app' && !tree.summary(tile.id).mapped ? '#101215' : color,color)
    const target = clamp(space*.5,3,16)
    boxes.push({tile,x:at.x-target,y:at.y-target,w:target*2,h:target*2,head})
    if (active || (depth===1 && !opts.mobile && space>24) || (space>32 && z>3)) {
      const flip = Math.cos(angle) < 0
      ctx.save()
      ctx.translate(at.x,at.y)
      ctx.rotate(angle+(flip ? Math.PI : 0))
      if (head && space>60) ctx.translate(0,15)
      ctx.textAlign = flip ? 'right' : 'left'
      const name = fit(ctx,tile.name,Math.min(w*.2,163),11)
      const width = ctx.measureText(name).width+12
      rectangle(ctx,{x:flip?-width-rad-4:rad+4,y:-9,w:width,h:18},4,'#11151bf5')
      label(ctx,name,(flip?-1:1)*(rad+10),4,11,active?'white':color,600)
      ctx.restore()
    }
  }
  const middle = R*.21
  circle(ctx,{x:cx,y:cy},middle,'#141920','#474f59')
  ctx.textAlign = 'center'
  label(ctx,fmt(tree.count(opts.base)),cx,cy+2,Math.min(23,middle*.32),'#f1f4ff',650)
  label(ctx,'APPS',cx,cy+Math.min(20,middle*.4),Math.min(10,middle*.2),'#a2b0bf')
  ctx.textAlign = 'left'
  return boxes
}
