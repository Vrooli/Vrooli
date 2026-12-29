/**
 * Geometry and camera math for the illustrated archipelago.
 *
 * The world is addressed in a fixed 1240 x 840 canvas. The camera stores the
 * world point at the centre of the stage, a zoom multiplier over the fitted
 * scale and a rotation in radians. Keeping this math pure makes the pan, zoom
 * and focus controls testable without a browser.
 */

export interface Point { x: number; y: number }
export interface Size { width: number; height: number }
export interface Camera { x: number; y: number; zoom: number; rotation: number }

export interface IslandLayout { point: Point; width: number }
export interface IslandSeat {
  island: number
  ids: readonly (string | null)[]
  point: Point
  width: number
}

export const CANVAS_WIDTH = 1240
export const CANVAS_HEIGHT = 840
export const MIN_ZOOM = 0.55
export const MAX_ZOOM = 4
export const ISLAND_ASPECT = 5 / 4

/** Seat anchor positions in island-relative fractions (matching world.css). */
export const SEAT_POSITIONS: ReadonlyArray<Point> = [
  { x: 0.25, y: 0.42 },
  { x: 0.75, y: 0.55 },
  { x: 0.21, y: 0.6 },
  { x: 0.59, y: 0.73 },
  { x: 0.5, y: 0.5 },
]

export function clamp(value: number, min: number, max: number) {
  return Math.min(max, Math.max(min, value))
}

export function easeOutCubic(t: number) {
  const value = clamp(t, 0, 1)
  return 1 - Math.pow(1 - value, 3)
}

function jitter(seed: number, spread: number) {
  const value = Math.sin(seed * 127.1 + 311.7) * 43758.5453
  return (value - Math.floor(value) - 0.5) * 2 * spread
}

export function layoutIslands(count: number): IslandLayout[] {
  if (count <= 1) return [{ point: { x: CANVAS_WIDTH / 2, y: CANVAS_HEIGHT / 2 }, width: 600 }]
  if (count === 2) return [
    { point: { x: 410, y: 380 }, width: 380 },
    { point: { x: 830, y: 450 }, width: 380 },
  ]
  if (count === 3) return [
    { point: { x: 350, y: 310 }, width: 330 },
    { point: { x: 890, y: 310 }, width: 330 },
    { point: { x: 620, y: 610 }, width: 330 },
  ]
  if (count === 4) return [
    { point: { x: 340, y: 300 }, width: 320 },
    { point: { x: 900, y: 300 }, width: 320 },
    { point: { x: 340, y: 610 }, width: 320 },
    { point: { x: 900, y: 610 }, width: 320 },
  ]
  const columns = count <= 6 ? 3 : count <= 12 ? 4 : 5
  const rows = Math.ceil(count / columns)
  const usableWidth = 1020
  const usableHeight = 620
  const cellWidth = usableWidth / columns
  const cellHeight = usableHeight / rows
  // Keep every island inside its grid cell even when the world grows to
  // hundreds of agents; the camera and minimap stay bounded to the canvas.
  const fitWidth = Math.min(cellWidth * 0.9, cellHeight * ISLAND_ASPECT * 0.86)
  const width = Math.max(20, Math.min(250, fitWidth))
  const spreadX = Math.min(18, Math.max(0, (cellWidth - width) * 0.25))
  const spreadY = Math.min(16, Math.max(0, (cellHeight - width / ISLAND_ASPECT) * 0.35))
  return Array.from({ length: count }, (_, index) => {
    const row = Math.floor(index / columns)
    const column = index % columns
    const stagger = row % 2 === 0 ? 0 : Math.min(cellWidth * 0.12, (cellWidth - width) * 0.5)
    return {
      point: {
        x: 110 + (column + 0.5) * cellWidth + stagger + jitter(index + 1, spreadX),
        y: 110 + (row + 0.5) * cellHeight + jitter(index + 17, spreadY),
      },
      width,
    }
  })
}

/** Group occupied seats into islands of five and place each island once. */
export function layoutSeats(seats: readonly (string | null)[]): IslandSeat[] {
  const groups: Array<readonly (string | null)[]> = []
  for (let index = 0; index < seats.length; index += 5) {
    const group = seats.slice(index, index + 5)
    if (group.some(id => id)) groups.push(group)
  }
  const layout = layoutIslands(Math.max(1, groups.length))
  return groups.map((ids, index) => ({
    island: index,
    ids,
    point: layout[index]?.point ?? { x: CANVAS_WIDTH / 2, y: CANVAS_HEIGHT / 2 },
    width: layout[index]?.width ?? 600,
  }))
}

/** Connect every island to a deterministic nearest-neighbour bridge network. */
export function buildEdges(points: readonly Point[], radius: number) {
  const edges: Array<{ key: string; d: string; from: number; to: number }> = []
  const connected = new Set<number>([0])
  const pending = new Set<number>(points.map((_, index) => index).slice(1))
  while (pending.size) {
    let best: { from: number; to: number; distance: number } | undefined
    for (const to of pending) {
      for (const from of connected) {
        const fromPoint = points[from]
        const toPoint = points[to]
        if (!fromPoint || !toPoint) continue
        const dx = fromPoint.x - toPoint.x
        const dy = fromPoint.y - toPoint.y
        const distance = dx * dx + dy * dy
        if (!best || distance < best.distance) best = { from, to, distance }
      }
    }
    if (!best) break
    pending.delete(best.to)
    connected.add(best.to)
    const a = points[best.from]
    const b = points[best.to]
    if (!a || !b) continue
    const dx = b.x - a.x
    const dy = b.y - a.y
    const length = Math.hypot(dx, dy) || 1
    const ux = dx / length
    const uy = dy / length
    const inset = Math.min(radius * 0.62, length * 0.28)
    const x1 = a.x + ux * inset
    const y1 = a.y + uy * inset
    const x2 = b.x - ux * inset
    const y2 = b.y - uy * inset
    const bend = (best.to % 2 === 0 ? 1 : -1) * Math.min(28, length * 0.08)
    const mx = (x1 + x2) / 2 - uy * bend
    const my = (y1 + y2) / 2 + ux * bend
    edges.push({
      key: `${best.from}-${best.to}`,
      from: best.from,
      to: best.to,
      d: `M ${x1.toFixed(1)} ${y1.toFixed(1)} Q ${mx.toFixed(1)} ${my.toFixed(1)} ${x2.toFixed(1)} ${y2.toFixed(1)}`,
    })
  }
  return edges
}

/** World-space anchor for an island seat. */
export function seatPoint(island: Pick<IslandSeat, 'point' | 'width'>, slot: number): Point {
  const position = SEAT_POSITIONS[slot] ?? SEAT_POSITIONS[0] ?? { x: 0.5, y: 0.5 }
  return {
    x: island.point.x + (position.x - 0.5) * island.width,
    y: island.point.y + (position.y - 0.5) * island.width * (1 / ISLAND_ASPECT) - island.width * 0.04,
  }
}

/** A deterministic point on the sandy rim of an island. */
export function islandRimPoint(island: Pick<IslandSeat, 'point' | 'width'>, seed: number, spread = 0.58): Point {
  const angle = seed * 137.5 * (Math.PI / 180)
  const noise = Math.abs(Math.sin(seed * 12.9898) * 43758.5453) % 1
  const radius = island.width * spread * (0.66 + 0.34 * noise)
  return {
    x: island.point.x + Math.cos(angle) * radius,
    y: island.point.y + Math.sin(angle) * radius * 0.62,
  }
}

/** Deterministic point inside the sandy interior of an island. */
export function islandGroundPoint(island: Pick<IslandSeat, 'point' | 'width'>, seed: number, spread = 0.3): Point {
  const angle = seed * 137.5 * (Math.PI / 180)
  const noise = Math.abs(Math.sin(seed * 12.9898 + 4.1) * 43758.5453) % 1
  const radius = island.width * spread * (0.58 + 0.42 * noise)
  return {
    x: island.point.x + Math.cos(angle) * radius,
    y: island.point.y + Math.sin(angle) * radius * 0.56,
  }
}

/** Keep a point inside an island's ground ellipse (used by land critters). */
export function clampToIslandEllipse(
  island: Pick<IslandSeat, 'point' | 'width'>,
  point: Point,
  spreadX = 0.36,
  spreadY = 0.25,
): Point {
  const rx = Math.max(1, island.width * spreadX)
  const ry = Math.max(1, island.width * spreadY)
  const dx = point.x - island.point.x
  const dy = point.y - island.point.y
  const distance = Math.hypot(dx / rx, dy / ry)
  if (distance <= 1) return point
  const scale = 1 / distance
  return {
    x: island.point.x + dx * scale,
    y: island.point.y + dy * scale,
  }
}

export function computeFit(width: number, height: number, islandCount: number) {
  const single = islandCount <= 1
  const base = Math.min(width / CANVAS_WIDTH, height / CANVAS_HEIGHT)
  return Math.max(0.24, base * (single ? 1.18 : 0.98))
}

/** Zoom multiplier that frames one island comfortably on the current stage. */
export function islandFocusZoom(stage: Size, islandWidth: number, fit: number) {
  if (!fit || !islandWidth) return 1
  const compact = stage.width < 620
  const target = Math.min(
    stage.width * (compact ? 0.82 : 0.46),
    stage.height * 0.7,
  )
  const zoom = target / (islandWidth * fit)
  return clamp(Number(zoom.toFixed(3)), 1.05, compact ? 3.8 : 3)
}

/** Fit the camera to the visible island bounds, keeping every visible district
 * inside the stage with margin instead of fitting the full grid. */
export function fitCameraToIslands(
  islands: readonly Pick<IslandSeat, 'point' | 'width'>[],
  stage: Size,
  fit: number,
): Camera {
  if (!islands.length || !stage.width || !stage.height || !fit) {
    return { x: CANVAS_WIDTH / 2, y: CANVAS_HEIGHT / 2, zoom: 1, rotation: 0 }
  }
  const halfW = (island: Pick<IslandSeat, 'width'>) => island.width * 0.5
  const halfH = (island: Pick<IslandSeat, 'width'>) => island.width * 0.5 / ISLAND_ASPECT
  const minX = Math.min(...islands.map(item => item.point.x - halfW(item)))
  const maxX = Math.max(...islands.map(item => item.point.x + halfW(item)))
  const minY = Math.min(...islands.map(item => item.point.y - halfH(item)))
  const maxY = Math.max(...islands.map(item => item.point.y + halfH(item)))
  const targetScale = Math.min(
    (stage.width * 0.86) / Math.max(1, maxX - minX),
    (stage.height * 0.76) / Math.max(1, maxY - minY),
  )
  return {
    x: (minX + maxX) / 2,
    y: (minY + maxY) / 2,
    zoom: clamp(Number((targetScale / fit).toFixed(3)), MIN_ZOOM, MAX_ZOOM),
    rotation: 0,
  }
}

export function cameraScale(fit: number, camera: Camera) {
  return fit * camera.zoom
}

function rotate(x: number, y: number, radians: number): Point {
  const cos = Math.cos(radians)
  const sin = Math.sin(radians)
  return { x: cos * x - sin * y, y: sin * x + cos * y }
}

function rotateInverse(x: number, y: number, radians: number): Point {
  const cos = Math.cos(radians)
  const sin = Math.sin(radians)
  return { x: cos * x + sin * y, y: -sin * x + cos * y }
}

/** CSS translation for the canvas element (applied after scale and rotation). */
export function cameraTranslate(camera: Camera, scale: number): Point {
  const rotated = rotate(camera.x - CANVAS_WIDTH / 2, camera.y - CANVAS_HEIGHT / 2, camera.rotation)
  return { x: -scale * rotated.x, y: -scale * rotated.y }
}

export function cameraTransform(camera: Camera, fit: number) {
  const scale = cameraScale(fit, camera)
  const translate = cameraTranslate(camera, scale)
  return `translate(-50%, -50%) translate(${translate.x.toFixed(2)}px, ${translate.y.toFixed(2)}px) scale(${scale.toFixed(4)}) rotate(${camera.rotation.toFixed(4)}rad)`
}

/** Stage-local screen point to world point. */
export function screenToWorld(local: Point, camera: Camera, scale: number, stage: Size): Point {
  const relative = rotateInverse(
    (local.x - stage.width / 2) / scale,
    (local.y - stage.height / 2) / scale,
    camera.rotation,
  )
  return { x: camera.x + relative.x, y: camera.y + relative.y }
}

/** World point to stage-local screen point. */
export function worldToScreen(world: Point, camera: Camera, scale: number, stage: Size): Point {
  const relative = rotate(world.x - camera.x, world.y - camera.y, camera.rotation)
  return { x: stage.width / 2 + scale * relative.x, y: stage.height / 2 + scale * relative.y }
}

/** Convert a screen-space direction (for example WASD) into world space. */
export function vecScreenToWorld(dx: number, dy: number, radians: number): Point {
  return rotateInverse(dx, dy, radians)
}

/** Drag the world by a screen-space delta. */
export function panCamera(camera: Camera, dxScreen: number, dyScreen: number, scale: number): Camera {
  const delta = rotateInverse(dxScreen / scale, dyScreen / scale, camera.rotation)
  return { ...camera, x: camera.x - delta.x, y: camera.y - delta.y }
}

/** Zoom while keeping the world point under the cursor fixed. */
export function zoomCameraAt(camera: Camera, nextZoom: number, local: Point, stage: Size, fit: number): Camera {
  const zoom = clamp(nextZoom, MIN_ZOOM, MAX_ZOOM)
  const anchor = screenToWorld(local, camera, fit * camera.zoom, stage)
  const relative = rotateInverse(
    (local.x - stage.width / 2) / (fit * zoom),
    (local.y - stage.height / 2) / (fit * zoom),
    camera.rotation,
  )
  return clampCamera({ ...camera, zoom, x: anchor.x - relative.x, y: anchor.y - relative.y })
}

export function clampCamera(camera: Camera): Camera {
  return {
    ...camera,
    x: clamp(camera.x, -160, CANVAS_WIDTH + 160),
    y: clamp(camera.y, -160, CANVAS_HEIGHT + 160),
    zoom: clamp(camera.zoom, MIN_ZOOM, MAX_ZOOM),
  }
}

export function nearestIsland(islands: readonly IslandSeat[], point: Point) {
  let nearest: { index: number; distance: number } | null = null
  for (const island of islands) {
    const distance = Math.hypot(island.point.x - point.x, island.point.y - point.y)
    if (!nearest || distance < nearest.distance) nearest = { index: island.island, distance }
  }
  return nearest
}
