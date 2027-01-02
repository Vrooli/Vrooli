import type { Line } from './graph'

interface Gap {left: number; right: number; y: number; occupied: number}

function across(gaps: Gap[][], x: number, y: number, u: number, v: number) {
  let path = `M${x} ${y}`
  const curve = (tx: number, ty: number) => {
    const d = (tx - x) * .58
    path += ` C${x+d} ${y} ${tx-d} ${ty} ${tx} ${ty}`
    x = tx
    y = ty
  }
  // Long links travel through the nearest free gap in each intervening stage.
  for (const lane of gaps) {
    const head = lane[0]
    if (!head || head.left <= x + 1 || head.right >= u - 1) continue
    const expected = y + (v-y) * ((head.left + head.right)/2 - x)/(u-x)
    const score = (g: Gap) => Math.abs(g.y - expected) + 45 * g.occupied
    const gap = lane.reduce((a,b) => score(a) <= score(b) ? a : b)
    const offset = [0, 4, -4][gap.occupied++ % 3] ?? 0
    curve(gap.left - 5, gap.y + offset)
    x = gap.right + 5
    path += ` H${x}`
  }
  curve(u, v)
  return path
}

export function route(canvas: HTMLElement, lines: Line[], vertical: boolean) {
  const r = canvas.getBoundingClientRect()
  const boxes = new Map<string, DOMRect>()
  const tall = new Set<string>()
  const lanes = Array.from(canvas.querySelectorAll('.sys-nodes'), group => {
    const lane: Gap[] = []
    let bottom: number | undefined
    const vertices = group.querySelectorAll<HTMLElement>('[data-vertex]')
    for (const button of vertices) {
      const box = button.getBoundingClientRect()
      const key = button.dataset.vertex ?? ''
      boxes.set(key, box)
      if (vertices.length > 3) tall.add(key)
      const left = box.left - r.left, right = box.right - r.left
      lane.push({left, right, y: (bottom === undefined ? box.top - 12 : (box.top + bottom)/2) - r.top, occupied: 0})
      bottom = box.bottom
      if (button === vertices[vertices.length - 1]) lane.push({left, right, y: bottom - r.top + 12, occupied: 0})
    }
    return lane
  })
  const visible = lines.filter(line => boxes.has(line.from) && boxes.has(line.to))
  function port(id: string, end: 'from' | 'to', other: string) {
    const links = visible.filter(l => l[end] === id).map(l => end === 'from' ? l.to : l.from)
    const position = (key: string) => boxes.get(key)?.[vertical ? 'left' : 'top'] ?? 0
    links.sort((a,b) => position(a) - position(b))
    const span = Math.min(vertical ? 100 : 36, (links.length - 1) * (vertical ? 36 : 14))
    return links.length <= 1 ? 0 : (links.indexOf(other) / (links.length - 1) - .5) * span
  }
  return visible.flatMap(line => {
    const {from, to, provider} = line
    const a = boxes.get(from), b = boxes.get(to)
    if (!a || !b) return []
    let x = a.right - r.left, y = a.top + a.height/2 - r.top
    let u = b.left - r.left, v = b.top + b.height/2 - r.top
    let d: string, angle = 0
    if (!vertical) {
      y += port(from, 'from', to)
      v += port(to, 'to', from)
      d = across(lanes, x, y, u, v)
    } else if (tall.has(from) || tall.has(to)) {
      x = a.left - r.left
      const edge = provider ? 11 : 21
      d = `M${x} ${y} H${edge+8} Q${edge} ${y} ${edge} ${y+8} V${v-8} Q${edge} ${v} ${edge+8} ${v} H${u}`
    } else {
      x = a.left + a.width/2 - r.left + port(from, 'from', to)
      u = b.left + b.width/2 - r.left + port(to, 'to', from)
      y = a.bottom - r.top
      v = b.top - r.top
      const bend = (v - y) * .54
      d = `M${x} ${y} C${x} ${y+bend} ${u} ${v-bend} ${u} ${v}`
      angle = 90
    }
    return [{...line, x, y, d, arrow: `translate(${u} ${v}) rotate(${angle})`}]
  })
}
