import { useEffect, useRef, useState, type CSSProperties } from 'react'
import type { IslandSeat, Point } from './geometry'
import {
  freeWaterPoint,
  waterCreatureDelay,
  waterCreatureRanges,
  waterCreatureSwimTime,
  type WaterCreatureKind,
} from './water'
import { DolphinSprite, FishSprite, WhaleSprite } from './waterSprites'

interface WaterCreature {
  id: string
  kind: WaterCreatureKind
  from: Point
  to: Point
  duration: number
  delay: number
  scale: number
}

function pseudo(seed: number) {
  const value = Math.sin(seed * 91.7 + 13.1) * 43758.5453
  return value - Math.floor(value)
}

export interface WaterLifeProps {
  islands: readonly IslandSeat[]
  backdrop: 'meadow' | 'orbit' | 'honeywood'
  paused: boolean
  reduced: boolean
  gentle: boolean
  night: boolean
}

export function WaterLife({ islands, backdrop, paused, reduced, gentle, night }: WaterLifeProps) {
  const [creatures, setCreatures] = useState<WaterCreature[]>([])
  const pausedRef = useRef(paused)
  const islandKey = islands.map(island => `${island.island}:${Math.round(island.point.x)}:${Math.round(island.point.y)}:${Math.round(island.width)}`).join('|')
  pausedRef.current = paused

  useEffect(() => {
    if (backdrop === 'orbit' || reduced || !islands.length) {
      setCreatures([])
      return
    }
    let cancelled = false
    const timers = new Set<number>()
    let seed = 1
    let id = 0
    const later = (callback: () => void, delay: number) => {
      const timer = window.setTimeout(() => {
        timers.delete(timer)
        if (!cancelled) callback()
      }, delay)
      timers.add(timer)
    }
    const scheduleRemoval = (group: WaterCreature[]) => {
      const longest = group.reduce((max, item) => Math.max(max, item.delay + item.duration), 0)
      const ids = new Set(group.map(item => item.id))
      later(() => setCreatures(list => list.filter(item => !ids.has(item.id))), longest + 120)
    }
    const spawn = (kind: WaterCreatureKind) => {
      const baseSeed = seed++
      const from = freeWaterPoint(baseSeed, islands)
      let to = freeWaterPoint(baseSeed + 19.3, islands)
      for (let attempt = 0; attempt < 8 && Math.hypot(to.x - from.x, to.y - from.y) < 180; attempt++) {
        to = freeWaterPoint(baseSeed + 37 + attempt * 11.7, islands)
      }
      const duration = waterCreatureSwimTime(kind, baseSeed, gentle)
      const count = kind === 'fish' ? 3 : 1
      const group: WaterCreature[] = Array.from({ length: count }, (_, index) => {
        const offset = kind === 'fish' ? (index - 1) * 17 : 0
        const lift = kind === 'fish' ? (index - 1) * 6 : 0
        const idValue = `${kind}-${baseSeed}-${id++}`
        return {
          id: idValue,
          kind,
          from: { x: from.x - offset, y: from.y - lift },
          to: { x: to.x - offset, y: to.y - lift },
          duration,
          delay: kind === 'fish' ? index * 380 : 0,
          scale: kind === 'whale' ? 1.25 : kind === 'dolphin' ? 1 : 0.8 + pseudo(baseSeed + index) * 0.22,
        }
      })
      setCreatures(list => [...list.filter(item => list.length < 9 || item.kind !== kind), ...group])
      scheduleRemoval(group)
    }
    const loop = (kind: WaterCreatureKind, initialDelay: number) => {
      const scheduleNext = (delay: number) => {
        later(() => {
          if (cancelled) return
          if (!pausedRef.current) spawn(kind)
          scheduleNext(waterCreatureDelay(kind, seed++, gentle))
        }, delay)
      }
      scheduleNext(initialDelay)
    }
    // Start with a first fish soon; cooler visitors arrive rarer.
    loop('fish', waterCreatureRanges.fish.first)
    loop('dolphin', waterCreatureRanges.dolphin.first)
    loop('whale', waterCreatureRanges.whale.first)
    return () => {
      cancelled = true
      for (const timer of timers) window.clearTimeout(timer)
    }
  }, [backdrop, reduced, islands, islandKey, gentle])

  if (backdrop === 'orbit' || reduced || !islands.length) return null

  return (
    <div className="pm-water-life" data-paused={paused || undefined} data-night={night || undefined}
      data-gentle={gentle || undefined} aria-hidden="true">
      {creatures.map(creature => (
        <span key={creature.id}
          className={`pm-water-creature pm-water-${creature.kind}`}
          data-facing={creature.to.x < creature.from.x ? 'left' : 'right'}
          style={{
            '--water-x1': `${creature.from.x.toFixed(1)}px`,
            '--water-y1': `${creature.from.y.toFixed(1)}px`,
            '--water-x2': `${creature.to.x.toFixed(1)}px`,
            '--water-y2': `${creature.to.y.toFixed(1)}px`,
            '--water-duration': `${creature.duration}ms`,
            '--water-delay': `${creature.delay}ms`,
            '--water-scale': creature.scale,
          } as CSSProperties}>
          <span className="pm-water-art">
            {creature.kind === 'fish' ? <FishSprite /> : creature.kind === 'dolphin' ? <DolphinSprite /> : <WhaleSprite />}
          </span>
        </span>
      ))}
    </div>
  )
}
