import type { Tile } from '../model'
import { Hierarchy, kinds } from './hierarchy'

export interface Point { x: number; y: number }
export interface Size { w: number; h: number }
export interface Rect extends Point, Size {}
export interface Camera extends Point { z: number }
export interface Box extends Rect { tile: Tile; head: number }
export type Layout = 'Tiles' | 'Overview' | 'Branches' | 'List'
export interface Detail {
  expanded: Set<string>
  folded?: Set<string>
  dense: boolean
  mobile: boolean
  overview: boolean
  metric: boolean
}

export const home: Camera = { x: 0, y: 0, z: 1 }
const maximum = 2048
export const clamp = (v: number, low: number, high: number) => Math.max(low, Math.min(v, high))
export const center = ({ w, h }: Size) => ({ x: w / 2, y: h / 2 })
export function bound({ w, h }: Size, camera: Camera): Camera {
  const z = clamp(camera.z, 1, maximum)
  return { x: clamp(camera.x, w * (1 - z), 0), y: clamp(camera.y, h * (1 - z), 0), z }
}
export function zoom(view: Size, camera: Camera, factor: number, at = center(view)): Camera {
  const z = clamp(camera.z * factor, 1, maximum)
  return bound(view, {
    z, x: at.x - (at.x - camera.x) * z / camera.z,
    y: at.y - (at.y - camera.y) * z / camera.z,
  })
}

export function minimap(view: Size, z: number, relative: Point): Camera {
  return bound(view, {z, x: view.w * (.5 - relative.x * z), y: view.h * (.5 - relative.y * z)})
}

/** Interpolate centre and field of view together. Distant flights pass through an overview. */
export function flight(size: Size, from: Camera, to: Camera) {
  const { x, y } = center(size)
  const start = { x: (x - from.x) / from.z, y: (y - from.y) / from.z }
  const dx = (x - to.x) / to.z - start.x
  const dy = (y - to.y) / to.z - start.y
  const span = Math.hypot(size.w, size.h)
  const a = span / from.z, b = span / to.z
  const distance = 2 * Math.hypot(dx, dy)
  const lateral = distance > .001
  const first = lateral ? Math.asinh((a*a - b*b - distance*distance) / (2*a*distance)) : 0
  const last = lateral ? Math.asinh((a*a - b*b + distance*distance) / (2*b*distance)) : Math.log(b/a)
  const duration = Math.abs(last - first) < .02 ? 0 : Math.min(1250, 300 + 110 * Math.abs(last - first))
  return {
    duration,
    at(ms: number) {
      if (ms >= duration) return to
      const t = clamp(ms / duration, 0, 1)
      const eased = t * t * (3 - 2 * t)
      const q = (last - first) * eased
      const progress = lateral ? a * Math.sinh(q) / (distance * Math.cosh(first + q)) : eased
      const scale = lateral ? Math.cosh(first + q) / Math.cosh(first) : Math.exp(-q)
      const z = clamp(from.z * scale, 1, maximum)
      return bound(size, {
        x: x - (start.x + progress * dx) * z,
        y: y - (start.y + progress * dy) * z, z,
      })
    },
  }
}

const pad = (tile: Tile) => tile.kind === 'sector' ? 2.5 : 1
const heading = (r: Rect) => r.w > 112 && r.h > 74 ? 28 : 20
function inset(r: Rect, margin: number, top = margin): Rect {
  return {
    x: r.x + margin, y: r.y + top,
    w: Math.max(0, r.w - margin * 2), h: Math.max(0, r.h - margin - top),
  }
}
function visible({x,y,w,h}: Rect, view: Size) {
  return x < view.w && y < view.h && x + w > 0 && y + h > 0
}

/**
 * Split contiguous siblings at the nearest weight midpoint. Each cut holds its
 * original axis through a flight. A clipped half can be skipped in one step.
 */
class Partition {
  readonly cumulative: Float64Array
  private readonly axes: Int8Array
  private readonly positions?: Map<string, number>
  readonly floor: number
  readonly total: number
  readonly minimumUsed: boolean

  constructor(private readonly items: Tile[], tree: Hierarchy) {
    const n = items.length
    this.floor = Math.max(1, items.reduce((a, t) => a + tree.count(t.id), 0) / (8 * n))
    this.axes = new Int8Array(n)
    this.cumulative = new Float64Array(n + 1)
    if (n > 120) this.positions = new Map()
    let sum = 0, floorUsed = false
    for (const [i, tile] of items.entries()) {
      const weight = tree.count(tile.id)
      floorUsed ||= weight < this.floor
      sum += Math.max(weight, this.floor)
      this.cumulative[i + 1] = sum
      this.positions?.set(tile.id, i)
    }
    this.minimumUsed = floorUsed
    this.total = sum
  }

  position(tile: Tile) { return this.positions?.get(tile.id) ?? this.items.indexOf(tile) }
  private prefix(index: number) { return this.cumulative[index] ?? 0 }

  visit(box: Rect, draw: (tile: Tile, rectangle: Rect) => void, clip?: Size, find?: Tile) {
    const index = find ? this.position(find) : -1
    const visit = (lo: number, hi: number, r: Rect) => {
      if (clip && !visible(r, clip)) return
      if (hi - lo === 1) {
        const item = this.items[lo]
        if (item) draw(item, r)
        return
      }
      const left = this.prefix(lo), right = this.prefix(hi), mid = (left + right) / 2
      let start = lo + 1, end = hi - 1
      while (start < end) {
        const j = (start + end) >>> 1
        if (this.prefix(j) < mid) start = j + 1
        else end = j
      }
      const cut = start > lo + 1 && mid - this.prefix(start - 1) <= this.prefix(start) - mid
        ? start - 1 : start
      const portion = (this.prefix(cut) - left) / (right - left)
      if (!this.axes[cut]) this.axes[cut] = r.w >= r.h ? 1 : -1
      const horizontal = this.axes[cut] === 1
      const dx = horizontal ? r.w * portion : 0, dy = horizontal ? 0 : r.h * portion
      if (!find || index < cut) visit(lo, cut, { x: r.x, y: r.y, w: horizontal ? dx : r.w, h: horizontal ? r.h : dy })
      if (!find || index >= cut) visit(cut, hi, { x: r.x + dx, y: r.y + dy, w: r.w - dx, h: r.h - dy })
    }
    if (this.items.length) visit(0, this.items.length, box)
  }
}

export class LayoutIndex {
  private readonly partitions = new Map<string, Partition>()
  constructor(readonly tree: Hierarchy, readonly size: Size) {}

  private partition(id: string) {
    let group = this.partitions.get(id)
    if (!group) {
      group = new Partition(this.tree.children(id), this.tree)
      this.partitions.set(id, group)
    }
    return group
  }

  overview(draw: (tile: Tile, rectangle: Rect) => void, parent = '') {
    this.partition(parent).visit({ x: 0, y: 0, ...this.size }, draw)
  }

  locate(id: string, z: number): Rect {
    let rect = { x: 0, y: 0, w: this.size.w * z, h: this.size.h * z }
    for (const tile of this.tree.path(id)) {
      this.partition(tile.parent).visit(rect, (_, r) => {
        const body = inset(r, pad(tile))
        rect = id === tile.id ? body : inset(body, 3, heading(body))
      }, undefined, tile)
    }
    return rect
  }

  frame(id: string): Camera {
    if (!id || !this.tree.has(id)) return home
    const app = this.tree.byId.get(id)?.kind === 'app'
    const { w, h } = this.size
    const width = app ? Math.min(300, w * .65) : w * .82
    const height = app ? Math.min(205, h * .48) : h * .82
    let lo = 1, hi = maximum
    for (let i = 0; i < 21; i++) {
      const z = (lo + hi) / 2
      const box = this.locate(id, z)
      const narrow = app ? box.w < Math.min(160, w * .54) && box.h < h * .75 : Math.min(box.w, box.h) < 85
      if ((box.w < width && box.h < height) || narrow) lo = z
      else hi = z
    }
    const r = this.locate(id, hi)
    return bound(this.size, { x: (w - r.w) / 2 - r.x, y: (h - r.h) / 2 - r.y, z: hi })
  }

  layout(camera: Camera, detail: Detail) {
    const boxes: Box[] = []
    let minimumUsed = false
    const draw = (id: string, rectangle: Rect) => {
      const group = this.partition(id)
      minimumUsed ||= group.minimumUsed
      group.visit(rectangle, (tile, rect) => {
        const r = inset(rect, pad(tile))
        if (r.w < 2 || r.h < 2) return
        const count = this.tree.children(tile.id).length
        const show = count > 0 && this.showChildren(tile, r, count, camera.z, detail)
        const head = show ? heading(r) : 0
        boxes.push({ ...r, tile, head })
        if (show) draw(tile.id, inset(r, 3, head))
      }, this.size)
    }
    draw('', { x: camera.x, y: camera.y, w: this.size.w * camera.z, h: this.size.h * camera.z })
    return { boxes, minimumUsed }
  }

  private showChildren(tile: Tile, rect: Rect, n: number, zoom: number, detail: Detail) {
    const { w, h } = rect
    if (detail.overview || detail.folded?.has(tile.id) || w < 54 || h < 52) return false
    const expanded = detail.expanded.has(tile.id)
    if (!detail.dense && !expanded) {
      if (tile.kind === 'capability' && zoom < 2.1) return false
      if (tile.kind === 'domain' && zoom < 1.3 && !(detail.metric && !detail.mobile && w * h > 28000)) return false
    }
    const area = (w - 6) * (h - heading(rect) - 3)
    let threshold = tile.kind === 'sector' ? (detail.mobile ? 1850 : 670) : tile.kind === 'domain' ? 2950 : 1900
    if (detail.dense) threshold *= .38
    if (expanded) threshold = Math.min(threshold, 560)
    return area >= Math.max(1200, n * threshold)
  }

  // Branches use the same subtree weights as Tiles. Labels rotate on the
  // outside of each node, with an upright reading direction on either side.
  angles(tile: Tile, start: number, span: number): [number, number] {
    const part = this.partition(tile.parent)
    const i = part.position(tile)
    const left = part.cumulative[i] ?? 0, right = part.cumulative[i + 1] ?? left
    return [start + span * left / part.total, span * (right - left) / part.total]
  }

  orbit(id: string, base: string): Camera {
    if (!id || id === base || !this.tree.has(id)) return home
    const path = this.tree.path(id).slice(this.tree.path(base).length)
    let start = -Math.PI / 2, span = 2 * Math.PI
    for (const tile of path) [start, span] = this.angles(tile, start, span)
    const { w, h } = this.size
    const depth = path.length
    const r = Math.min(w, h) * .47 * (.23 + .67 * depth / (kinds.length - this.tree.path(base).length))
    const z = Math.max([1, 1.35, 2.1, 4, 8][depth] ?? 1, Math.min(128, 18 / (span * r)))
    return bound(this.size, {
      x: w / 2 - z * (w / 2 + Math.cos(start + span / 2) * r),
      y: h / 2 - z * (h / 2 + Math.sin(start + span / 2) * r), z,
    })
  }
}

export function hit(boxes: Box[], { x, y }: Point): Box | undefined {
  for (let i = boxes.length - 1; i >= 0; i--) {
    const b = boxes[i]
    if (b && x >= b.x && x < b.x + b.w && y >= b.y && y < b.y + b.h) return b
  }
}
