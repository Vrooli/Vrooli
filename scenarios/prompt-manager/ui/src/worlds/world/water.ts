import { CANVAS_HEIGHT, CANVAS_WIDTH, ISLAND_ASPECT, type IslandSeat, type Point } from './geometry'

export type WaterCreatureKind = 'fish' | 'dolphin' | 'whale'

/** The cooler the visitor, the rarer it is. */
export const waterCreatureWeights: Readonly<Record<WaterCreatureKind, number>> = {
  fish: 0.72,
  dolphin: 0.23,
  whale: 0.05,
}

export const waterCreatureRanges: Readonly<Record<WaterCreatureKind, { first: number; every: [number, number]; swim: [number, number] }>> = {
  fish: { first: 900, every: [8000, 15000], swim: [8000, 12000] },
  dolphin: { first: 15000, every: [24000, 40000], swim: [7000, 10500] },
  whale: { first: 42000, every: [65000, 105000], swim: [15000, 23000] },
}

export function pickWaterKind(unit: number): WaterCreatureKind {
  const value = Number.isFinite(unit) ? Math.min(0.999999, Math.max(0, unit)) : 0
  if (value < waterCreatureWeights.fish) return 'fish'
  if (value < waterCreatureWeights.fish + waterCreatureWeights.dolphin) return 'dolphin'
  return 'whale'
}

function pseudo(seed: number) {
  const value = Math.sin(seed * 127.1 + 311.7) * 43758.5453
  return value - Math.floor(value)
}

export function isWaterPoint(point: Point, islands: readonly IslandSeat[], clearance = 1.16): boolean {
  if (point.x < 26 || point.x > CANVAS_WIDTH - 26 || point.y < 26 || point.y > CANVAS_HEIGHT - 26) return false
  for (const island of islands) {
    const rx = Math.max(1, island.width * 0.46)
    const ry = Math.max(1, (island.width / ISLAND_ASPECT) * 0.43)
    const dx = (point.x - island.point.x) / rx
    const dy = (point.y - island.point.y) / ry
    if (dx * dx + dy * dy < clearance * clearance) return false
  }
  return true
}

/** Deterministic open-water point for a seed, with safe edge fallbacks. */
export function freeWaterPoint(seed: number, islands: readonly IslandSeat[], clearance = 1.16): Point {
  for (let attempt = 0; attempt < 48; attempt++) {
    const point = {
      x: 36 + pseudo(seed * 7.1 + attempt * 3.7) * (CANVAS_WIDTH - 72),
      y: 36 + pseudo(seed * 11.3 + attempt * 5.9 + 2.1) * (CANVAS_HEIGHT - 72),
    }
    if (isWaterPoint(point, islands, clearance)) return point
  }
  const corners: Point[] = [
    { x: 34, y: 34 },
    { x: CANVAS_WIDTH - 34, y: 34 },
    { x: 34, y: CANVAS_HEIGHT - 34 },
    { x: CANVAS_WIDTH - 34, y: CANVAS_HEIGHT - 34 },
  ]
  const index = Math.abs(Math.floor(seed * 13)) % corners.length
  return corners[index] ?? { x: CANVAS_WIDTH / 2, y: 30 }
}

export function waterCreatureDelay(kind: WaterCreatureKind, seed: number, gentle = false): number {
  const [min, max] = waterCreatureRanges[kind].every
  const base = min + pseudo(seed) * (max - min)
  return Math.round(base * (gentle ? 1.8 : 1))
}

export function waterCreatureSwimTime(kind: WaterCreatureKind, seed: number, gentle = false): number {
  const [min, max] = waterCreatureRanges[kind].swim
  return Math.round((min + pseudo(seed + 0.37) * (max - min)) * (gentle ? 1.35 : 1))
}
