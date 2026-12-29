import { describe, expect, it } from 'vitest'
import {
  CANVAS_HEIGHT,
  CANVAS_WIDTH,
  buildEdges,
  cameraScale,
  cameraTranslate,
  clampCamera,
  clampToIslandEllipse,
  computeFit,
  fitCameraToIslands,
  islandFocusZoom,
  islandGroundPoint,
  layoutSeats,
  panCamera,
  screenToWorld,
  seatPoint,
  vecScreenToWorld,
  worldToScreen,
  zoomCameraAt,
  type Camera,
  type Size,
} from './geometry'

const stage: Size = { width: 1050, height: 852 }
const camera: Camera = { x: CANVAS_WIDTH / 2, y: CANVAS_HEIGHT / 2, zoom: 1, rotation: 0 }

describe('archipelago layout', () => {
  it('groups five seats per island and preserves every occupied seat', () => {
    const seats = Array.from({ length: 48 }, (_, index) => `agent-${index}`)
    const islands = layoutSeats(seats)
    expect(islands).toHaveLength(10)
    expect(islands[0]?.ids).toEqual(seats.slice(0, 5))
    expect(islands[9]?.ids).toEqual(seats.slice(45))
    expect(islands.flatMap(island => island.ids).filter(Boolean)).toHaveLength(48)
  })

  it('ignores empty trailing groups and keeps a single-island world centered', () => {
    const islands = layoutSeats(['a', 'b', null, null, null, null, null, null])
    expect(islands).toHaveLength(1)
    expect(islands[0]?.point).toEqual({ x: CANVAS_WIDTH / 2, y: CANVAS_HEIGHT / 2 })
    expect(islands[0]?.width).toBe(600)
  })

  it('connects every island with one more node than edges and no duplicates', () => {
    const islands = layoutSeats(Array.from({ length: 50 }, (_, index) => `a-${index}`))
    const edges = buildEdges(islands.map(island => island.point), islands[0]?.width ?? 400)
    expect(edges).toHaveLength(islands.length - 1)
    expect(new Set(edges.map(edge => edge.key)).size).toBe(edges.length)
  })

  it('keeps large worlds non-overlapping and inside the bounded canvas', () => {
    for (const agents of [50, 200, 500]) {
      const islands = layoutSeats(Array.from({ length: agents }, (_, index) => `agent-${index}`))
      for (const island of islands) {
        const halfWidth = island.width / 2
        const halfHeight = island.width / (2 * (5 / 4))
        expect(island.point.x - halfWidth).toBeGreaterThan(0)
        expect(island.point.x + halfWidth).toBeLessThan(CANVAS_WIDTH)
        expect(island.point.y - halfHeight).toBeGreaterThan(0)
        expect(island.point.y + halfHeight).toBeLessThan(CANVAS_HEIGHT)
      }
      for (let i = 0; i < islands.length; i++) {
        for (let j = i + 1; j < islands.length; j++) {
          const a = islands[i]
          const b = islands[j]
          if (!a || !b) continue
          const separated = Math.abs(a.point.x - b.point.x) >= (a.width + b.width) / 2 ||
            Math.abs(a.point.y - b.point.y) >= ((a.width + b.width) / 2) / (5 / 4)
          expect(separated, `islands ${i} and ${j} overlap for ${agents} agents`).toBe(true)
        }
      }
    }
  })

  it('places seat anchors inside the island art and scales along the 5:4 aspect', () => {
    const island = layoutSeats(['a', 'b', null, null, null])[0]
    expect(island).toBeDefined()
    if (!island) return
    const first = seatPoint(island, 0)
    expect(first.x).toBeCloseTo(island.point.x - island.width * 0.25)
    expect(first.y).toBeCloseTo(island.point.y - island.width * 0.064 - island.width * 0.04)
    expect(seatPoint(island, 4)).toEqual({ x: island.point.x, y: island.point.y - island.width * 0.04 })
  })
})

describe('world camera', () => {
  it('keeps screen/world projection reversible at any rotation', () => {
    const rotated: Camera = { ...camera, x: 510, y: 390, zoom: 1.8, rotation: 0.7 }
    const scale = cameraScale(0.8, rotated)
    const world = { x: 720, y: 250 }
    const screen = worldToScreen(world, rotated, scale, stage)
    expect(screenToWorld(screen, rotated, scale, stage)).toEqual({
      x: expect.closeTo(world.x, 5),
      y: expect.closeTo(world.y, 5),
    })
  })

  it('zooms around the cursor without letting the anchored point drift', () => {
    const rotated: Camera = { ...camera, x: 420, y: 360, zoom: 1.2, rotation: -0.35 }
    const fit = 0.8
    const local = { x: 760, y: 280 }
    const anchor = screenToWorld(local, rotated, fit * rotated.zoom, stage)
    const zoomed = zoomCameraAt(rotated, 2.4, local, stage, fit)
    const after = worldToScreen(anchor, zoomed, fit * zoomed.zoom, stage)
    expect(after.x).toBeCloseTo(local.x, 2)
    expect(after.y).toBeCloseTo(local.y, 2)
  })

  it('drags the world by the inverse screen delta in rotated space', () => {
    const rotated: Camera = { ...camera, x: 500, y: 400, zoom: 1, rotation: Math.PI / 2 }
    const scale = cameraScale(1, rotated)
    const panned = panCamera(rotated, 40, 0, scale)
    expect(panned.x).toBeCloseTo(500)
    expect(panned.y).toBeCloseTo(400 + 40)
    const direction = vecScreenToWorld(1, 0, Math.PI / 2)
    expect(direction.x).toBeCloseTo(0)
    expect(direction.y).toBeCloseTo(-1)
  })

  it('computes canvas translation to center the chosen world point', () => {
    const centered = { ...camera, x: 700, y: 500, zoom: 1.5, rotation: 0 }
    const scale = cameraScale(0.8, centered)
    const translate = cameraTranslate(centered, scale)
    expect(translate.x).toBeCloseTo(-scale * (700 - CANVAS_WIDTH / 2))
    expect(translate.y).toBeCloseTo(-scale * (500 - CANVAS_HEIGHT / 2))
  })

  it('fits the camera to only the visible island bounds', () => {
    const islands = layoutSeats(Array.from({ length: 50 }, (_, index) => `a-${index}`))
    const only = islands.slice(0, 1)
    const fit = computeFit(stage.width, stage.height, islands.length)
    const camera = fitCameraToIslands(only, stage, fit)
    expect(camera.x).toBeCloseTo(islands[0]?.point.x ?? 0)
    expect(camera.y).toBeCloseTo(islands[0]?.point.y ?? 0)
    expect(camera.zoom).toBeGreaterThan(1.5)
    const subset = islands.slice(0, 3)
    const several = fitCameraToIslands(subset, stage, fit)
    const bounds = {
      minX: Math.min(...subset.map(item => item.point.x - item.width / 2)),
      maxX: Math.max(...subset.map(item => item.point.x + item.width / 2)),
    }
    expect(several.x).toBeCloseTo((bounds.minX + bounds.maxX) / 2)
    expect(several.zoom).toBeLessThan(camera.zoom)
  })

  it('clamps extreme zoom and camera centers and frames islands proportionally', () => {
    expect(clampCamera({ ...camera, zoom: 99, x: 99999, y: -99999 })).toMatchObject({
      zoom: 4,
      x: CANVAS_WIDTH + 160,
      y: -160,
    })
    const fit = computeFit(stage.width, stage.height, 10)
    const desktop = islandFocusZoom(stage, 250, fit)
    const phone = islandFocusZoom({ width: 390, height: 714 }, 250, computeFit(390, 714, 10))
    expect(desktop).toBeGreaterThan(1.5)
    expect(desktop).toBeLessThanOrEqual(3)
    expect(phone).toBeGreaterThan(desktop)
    expect(phone).toBeLessThanOrEqual(3.8)
  })
})

describe('land critter bounds', () => {
  it('keeps ground points inside the island and clamps escapees back onto it', () => {
    const island = layoutSeats(['a', 'b', null, null, null])[0]
    expect(island).toBeDefined()
    if (!island) return
    const rx = island.width * 0.36
    const ry = island.width * 0.25
    for (let seed = 0; seed < 24; seed++) {
      const point = islandGroundPoint(island, seed)
      const dx = (point.x - island.point.x) / rx
      const dy = (point.y - island.point.y) / ry
      expect(Math.hypot(dx, dy)).toBeLessThanOrEqual(1)
    }
    const clamped = clampToIslandEllipse(island, { x: island.point.x + island.width * 2, y: island.point.y })
    expect(clamped.x).toBeCloseTo(island.point.x + rx)
    expect(clamped.y).toBeCloseTo(island.point.y)
  })
})
