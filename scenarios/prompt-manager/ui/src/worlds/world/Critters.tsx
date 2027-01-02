import { useEffect, useLayoutEffect, useMemo, useRef } from 'react'
import {
  CANVAS_HEIGHT,
  CANVAS_WIDTH,
  clampToIslandEllipse,
  islandGroundPoint,
  islandRimPoint,
  seatPoint,
  type IslandSeat,
  type Point,
} from './geometry'
import { matchAskActor, type VitalityKind, type WorldAsk } from './vitality'
import type { WorldActor } from './types'
import { AlienSprite, BunnySprite, FoxSprite } from './sprites'

/**
 * Ambient life and attention creatures.
 *
 * Positions are advanced in one requestAnimationFrame loop and written
 * straight to the critter elements so React never re-renders the island tree
 * for a hop. Motion is decorative; status and labels come from the roster.
 */

const MAX_CRITTERS = 6

interface CritterSpec {
  id: string
  kind: 'fox' | 'alien'
  ask: WorldAsk
  island: IslandSeat
  actorId?: string
  seed: number
}

interface BunnyMotion {
  x: number
  y: number
  tx: number
  ty: number
  speed: number
  seed: number
  island: number
  nextAt: number
  lastX: number
}

interface CritterMotion {
  x: number
  y: number
  targetIsland: number
  seed: number
  kind: 'fox' | 'alien'
  dir: number
}

interface ChaseState {
  foxId: string | null
  bunnyIndex: number
  startedAt: number
  until: number
  cooldownUntil: number
  nextFox: number
}

function hashText(value: string) {
  let hash = 0
  for (let index = 0; index < value.length; index++) {
    hash = (Math.imul(hash, 31) + value.charCodeAt(index)) | 0
  }
  return Math.abs(hash)
}

function randomBetween(seed: number, min: number, max: number) {
  const value = Math.abs(Math.sin(seed * 12.9898 + 78.233) * 43758.5453) % 1
  return min + (max - min) * value
}

export interface CrittersProps {
  kind: VitalityKind
  islands: readonly IslandSeat[]
  seats: readonly (string | null)[]
  actors: readonly WorldActor[]
  asks: readonly WorldAsk[]
  bunnies: number
  paused: boolean
  gentle: boolean
  reduced: boolean
  celebrate: boolean
  answered: number
  onAsk: (ask: WorldAsk) => void
  onBunnyCaught: () => void
  onZap: (actorId: string) => void
  onOverflow: () => void
}

export function Critters({
  kind,
  islands,
  seats,
  actors,
  asks,
  bunnies,
  paused,
  gentle,
  reduced,
  answered,
  onAsk,
  onBunnyCaught,
  onZap,
  onOverflow,
}: CrittersProps) {
  const bunnyLayerRef = useRef<Array<HTMLDivElement | null>>([])
  const ambientNodes = useRef<Array<HTMLDivElement | null>>([])
  const ambientMotions = useRef<Array<{ x: number; y: number; seed: number; dir: number }>>([])
  const critterNodes = useRef(new Map<string, HTMLButtonElement>())
  const rayLayerRef = useRef<HTMLDivElement>(null)
  const poofLayerRef = useRef<HTMLDivElement>(null)

  const bunnyMotions = useRef<BunnyMotion[]>([])
  const critterMotions = useRef(new Map<string, CritterMotion>())
  const removedPositions = useRef<Point[]>([])
  const lastIslandKey = useRef('')
  const previousAnswered = useRef(answered)
  const chase = useRef<ChaseState>({
    foxId: null, bunnyIndex: -1, startedAt: 0, until: 0, cooldownUntil: 0, nextFox: 0,
  })
  const nextZapAt = useRef(0)
  const nextAlien = useRef(0)

  const islandsRef = useRef(islands)
  const seatsRef = useRef(seats)
  const specsRef = useRef<CritterSpec[]>([])
  const callbacks = useRef({ onAsk, onBunnyCaught, onZap, onOverflow })
  const config = useRef({ paused, gentle, reduced, kind })
  const bunniesRef = useRef(bunnies)

  islandsRef.current = islands
  seatsRef.current = seats
  callbacks.current = { onAsk, onBunnyCaught, onZap, onOverflow }
  config.current = { paused, gentle, reduced, kind }
  bunniesRef.current = bunnies

  const islandKey = useMemo(
    () => islands.map(island => `${island.island}:${Math.round(island.point.x)}:${Math.round(island.point.y)}:${Math.round(island.width)}`).join('|'),
    [islands],
  )

  const specs = useMemo<CritterSpec[]>(() => {
    if (kind === 'meadow' && !islands.length) return []
    const seatIndexById = new Map<string, number>()
    seats.forEach((id, index) => { if (id) seatIndexById.set(id, index) })
    return asks.slice(0, MAX_CRITTERS).flatMap((ask, index) => {
      const matched = matchAskActor(ask, actors)
      const seatIndex = matched ? seatIndexById.get(matched.id) : undefined
      const fallbackIsland = islands[hashText(ask.id) % Math.max(1, islands.length)]
      const matchedIsland = seatIndex !== undefined ? islands[Math.floor(seatIndex / 5)] : undefined
      const island = matchedIsland ?? fallbackIsland ?? islands[0]
      if (!island) return []
      const actorOnIsland = island.ids.find(id => Boolean(id)) ?? undefined
      return [{
        id: ask.id,
        kind: kind === 'orbit' ? 'alien' : 'fox',
        ask,
        island,
        actorId: matched?.id ?? actorOnIsland,
        seed: hashText(`${ask.id}:${index}`) % 997,
      }]
    })
  }, [asks, actors, islands, kind, seats])

  specsRef.current = specs
  const ambientCount = kind === 'orbit' && islands.length ? (islands.length === 1 ? 1 : 2) : 0
  const ambientCountRef = useRef(ambientCount)
  ambientCountRef.current = ambientCount
  const overflow = Math.max(0, asks.length - MAX_CRITTERS)

  const spawnPoof = (x: number, y: number, text: string) => {
    const layer = poofLayerRef.current
    if (!layer) return
    const element = document.createElement('span')
    element.className = 'pm-critter-poof'
    element.textContent = text
    element.style.left = `${x}px`
    element.style.top = `${y}px`
    layer.appendChild(element)
    window.setTimeout(() => element.remove(), 1250)
  }

  const spawnRay = (from: Point, to: Point) => {
    const layer = rayLayerRef.current
    if (!layer) return
    const dx = to.x - from.x
    const dy = to.y - from.y
    const element = document.createElement('span')
    element.className = 'pm-critter-ray'
    element.style.left = `${from.x}px`
    element.style.top = `${from.y}px`
    element.style.width = `${Math.hypot(dx, dy)}px`
    element.style.transform = `rotate(${Math.atan2(dy, dx)}rad)`
    layer.appendChild(element)
    window.setTimeout(() => element.remove(), 420)
  }

  const actorPoint = (actorId: string | undefined): Point | undefined => {
    if (!actorId) return undefined
    const index = seatsRef.current.indexOf(actorId)
    if (index < 0) return undefined
    const island = islandsRef.current.find(item => item.island === Math.floor(index / 5))
    if (!island) return undefined
    return seatPoint(island, index % 5)
  }

  const applyPositions = () => {
    bunnyMotions.current.forEach((motion, index) => {
      const node = bunnyLayerRef.current[index]
      if (!node) return
      node.style.transform = `translate3d(${motion.x.toFixed(1)}px, ${motion.y.toFixed(1)}px, 0) translate(-50%, -85%)`
      node.dataset.flip = motion.x < motion.lastX ? 'true' : 'false'
      motion.lastX = motion.x
    })
    for (const spec of specsRef.current) {
      const node = critterNodes.current.get(spec.id)
      const motion = critterMotions.current.get(spec.id)
      if (!node || !motion) continue
      node.style.transform = `translate3d(${motion.x.toFixed(1)}px, ${motion.y.toFixed(1)}px, 0) translate(-50%, -85%)`
      node.dataset.flip = motion.dir < 0 ? 'true' : 'false'
    }
    ambientMotions.current.forEach((motion, index) => {
      const node = ambientNodes.current[index]
      if (!node) return
      node.style.transform = `translate3d(${motion.x.toFixed(1)}px, ${motion.y.toFixed(1)}px, 0) translate(-50%, -85%)`
      node.dataset.flip = motion.dir < 0 ? 'true' : 'false'
    })
  }

  // Keep the simulation records aligned with the rendered bunnies and asks.
  useLayoutEffect(() => {
    const list = islandsRef.current
    if (lastIslandKey.current !== islandKey) {
      lastIslandKey.current = islandKey
      bunnyMotions.current = []
      ambientMotions.current = []
      critterMotions.current.clear()
      removedPositions.current = []
      chase.current = { foxId: null, bunnyIndex: -1, startedAt: 0, until: 0, cooldownUntil: 0, nextFox: 0 }
    }
    if (!list.length) {
      bunnyMotions.current = []
      ambientMotions.current = []
      critterMotions.current.clear()
      return
    }
    const count = kind === 'meadow' ? Math.max(0, bunnies) : 0
    if (bunnyMotions.current.length > count) bunnyMotions.current.length = count
    while (bunnyMotions.current.length < count) {
      const index = bunnyMotions.current.length
      const island = list[index % list.length] ?? list[0]
      const point = island ? islandGroundPoint(island, index * 7 + 3) : { x: CANVAS_WIDTH / 2, y: CANVAS_HEIGHT / 2 }
      bunnyMotions.current.push({
        x: point.x, y: point.y, tx: point.x, ty: point.y,
        speed: 16 + (index % 5) * 4, seed: index,
        island: island?.island ?? 0, nextAt: 0, lastX: point.x,
      })
    }
    const activeIds = new Set(specsRef.current.map(spec => spec.id))
    for (const [id, motion] of critterMotions.current) {
      if (activeIds.has(id)) continue
      removedPositions.current.push({ x: motion.x, y: motion.y })
      critterMotions.current.delete(id)
      if (chase.current.foxId === id) {
        chase.current.foxId = null
        chase.current.bunnyIndex = -1
      }
    }
    const ambientTarget = ambientCountRef.current
    if (ambientMotions.current.length > ambientTarget) ambientMotions.current.length = ambientTarget
    while (ambientMotions.current.length < ambientTarget) {
      const index = ambientMotions.current.length
      const island = list[index % list.length] ?? list[0]
      ambientMotions.current.push({
        x: island ? island.point.x + island.width * 0.35 : CANVAS_WIDTH / 2,
        y: island ? island.point.y - island.width * 0.35 : CANVAS_HEIGHT / 2,
        seed: index * 1.7 + 0.6,
        dir: 1,
      })
    }
    for (const spec of specsRef.current) {
      const existing = critterMotions.current.get(spec.id)
      if (existing) {
        existing.targetIsland = spec.island.island
        existing.kind = spec.kind
        continue
      }
      const point = spec.kind === 'alien'
        ? { x: spec.island.point.x + Math.cos(spec.seed) * spec.island.width * 0.34, y: spec.island.point.y - spec.island.width * 0.2 + Math.sin(spec.seed) * 12 }
        : islandGroundPoint(spec.island, spec.seed % 97, 0.24)
      critterMotions.current.set(spec.id, {
        x: point.x, y: point.y, targetIsland: spec.island.island, seed: spec.seed, kind: spec.kind, dir: 1,
      })
    }
    applyPositions()
  }, [islandKey, bunnies, specs, kind, ambientCount])

  // One animation loop advances ambient critters, chases, visits and packets.
  useEffect(() => {
    let frame = 0
    let last = performance.now()
    let simTime = 0
    let simulate = false

    const tick = (now: number) => {
      frame = requestAnimationFrame(tick)
      const dt = Math.min(0.05, Math.max(0, (now - last) / 1000))
      last = now
      const current = config.current
      if (current.paused || current.reduced || document.hidden) return
      if (!simulate) { simulate = true; nextZapAt.current = simTime + 3.5; chase.current.cooldownUntil = simTime + 4.5 }
      simTime += dt

      const list = islandsRef.current
      if (!list.length) return
      const gentleScale = current.gentle ? 0.55 : 1

      // Bunnies hop between island rims unless they are being chased.
      for (let index = 0; index < bunnyMotions.current.length; index++) {
        const motion = bunnyMotions.current[index]
        if (!motion) continue
        const beingChased = chase.current.bunnyIndex === index && chase.current.foxId !== null
        if (beingChased) continue
        const dx = motion.tx - motion.x
        const dy = motion.ty - motion.y
        const distance = Math.hypot(dx, dy)
        const homeIsland = list.find(island => island.island === motion.island) ?? list[0]
        if (distance < 4 || simTime > motion.nextAt) {
          if (homeIsland) {
            const target = islandGroundPoint(homeIsland, motion.seed * 3.1 + simTime * 0.7, 0.3)
            motion.tx = target.x
            motion.ty = target.y
          }
          motion.nextAt = simTime + 3 + randomBetween(motion.seed + simTime, 0, 4)
        } else {
          const step = Math.min(distance, motion.speed * gentleScale * dt)
          const next = { x: motion.x + (dx / distance) * step, y: motion.y + (dy / distance) * step }
          const bounded = homeIsland ? clampToIslandEllipse(homeIsland, next) : next
          motion.x = bounded.x
          motion.y = bounded.y
        }
      }

      const activeFoxes = specsRef.current.filter(spec => spec.kind === 'fox')
      const activeAliens = specsRef.current.filter(spec => spec.kind === 'alien')

      // Fox chase: one fox at a time, down to the bunny floor set by vitality.
      const state = chase.current
      if (!current.gentle && activeFoxes.length && bunnyMotions.current.length > 2 && state.foxId === null && simTime > state.cooldownUntil) {
        const fox = activeFoxes[state.nextFox % activeFoxes.length]
        const foxMotion = fox ? critterMotions.current.get(fox.id) : undefined
        if (fox && foxMotion) {
          let bunnyIndex = -1
          let nearestDistance = Infinity
          bunnyMotions.current.forEach((bunny, index) => {
            if (bunny.island !== foxMotion.targetIsland) return
            const distance = Math.hypot(bunny.x - foxMotion.x, bunny.y - foxMotion.y)
            if (distance < nearestDistance) {
              nearestDistance = distance
              bunnyIndex = index
            }
          })
          if (bunnyIndex >= 0 && nearestDistance < 430) {
            state.foxId = fox.id
            state.bunnyIndex = bunnyIndex
            state.startedAt = simTime
            state.until = simTime + 6.5
            state.nextFox = (state.nextFox + 1) % activeFoxes.length
          }
        }
      }
      if (state.foxId !== null) {
        const foxMotion = critterMotions.current.get(state.foxId)
        const bunny = bunnyMotions.current[state.bunnyIndex]
        if (!foxMotion || !bunny || current.gentle || simTime > state.until) {
          state.foxId = null
          state.bunnyIndex = -1
          state.cooldownUntil = simTime + 5
        } else {
          const dx = bunny.x - foxMotion.x
          const dy = bunny.y - foxMotion.y
          const distance = Math.hypot(dx, dy) || 1
          const ux = dx / distance
          const uy = dy / distance
          const foxSpec = activeFoxes.find(item => item.id === state.foxId)
          const fallbackIsland = foxSpec?.island ?? list[0]
          const foxIsland = list.find(island => island.island === foxMotion.targetIsland) ?? fallbackIsland
          const bunnyIsland = list.find(island => island.island === bunny.island) ?? foxIsland
          const foxStep = Math.min(distance, 90 * dt)
          const nextFox = foxIsland ? clampToIslandEllipse(foxIsland,
            { x: foxMotion.x + ux * foxStep, y: foxMotion.y + uy * foxStep }, 0.34, 0.24)
            : { x: foxMotion.x + ux * foxStep, y: foxMotion.y + uy * foxStep }
          foxMotion.x = nextFox.x
          foxMotion.y = nextFox.y
          foxMotion.dir = ux < 0 ? -1 : 1
          // The bunny skips away within its own island; foxes never swim.
          const evade = 46 * dt
          const nextBunny = bunnyIsland ? clampToIslandEllipse(bunnyIsland,
            { x: bunny.x + ux * evade, y: bunny.y + uy * evade }, 0.36, 0.25)
            : { x: bunny.x + ux * evade, y: bunny.y + uy * evade }
          bunny.x = nextBunny.x
          bunny.y = nextBunny.y
          bunny.tx = bunny.x
          bunny.ty = bunny.y
          if (distance < 26) {
            spawnPoof(bunny.x, bunny.y - 10, '!')
            callbacks.current.onBunnyCaught()
            state.foxId = null
            state.bunnyIndex = -1
            state.cooldownUntil = simTime + 14
          }
        }
      }

      // Foxes wander around their island when not chasing.
      for (const spec of activeFoxes) {
        if (state.foxId === spec.id) continue
        const motion = critterMotions.current.get(spec.id)
        const island = list.find(item => item.island === motion?.targetIsland) ?? spec.island
        if (!motion) continue
        const angle = simTime * 0.35 + motion.seed
        const targetX = island.point.x + Math.cos(angle) * island.width * 0.3
        const targetY = island.point.y + Math.sin(angle) * island.width * 0.2
        const ease = Math.min(1, dt * (current.gentle ? 1.2 : 2.4))
        const previousX = motion.x
        const next = clampToIslandEllipse(island,
          { x: motion.x + (targetX - motion.x) * ease, y: motion.y + (targetY - motion.y) * ease }, 0.34, 0.24)
        motion.x = next.x
        motion.y = next.y
        if (Math.abs(motion.x - previousX) > 0.05) motion.dir = motion.x < previousX ? -1 : 1
      }

      // Space visitors hover, then occasionally send a harmless cosmetic zap.
      for (const spec of activeAliens) {
        const motion = critterMotions.current.get(spec.id)
        const island = list.find(item => item.island === motion?.targetIsland) ?? spec.island
        if (!motion) continue
        const previousX = motion.x
        const angle = simTime * 0.5 + motion.seed
        motion.x = island.point.x + Math.cos(angle) * island.width * 0.36
        motion.y = island.point.y - island.width * 0.2 + Math.sin(angle * 1.3) * 14
        if (Math.abs(motion.x - previousX) > 0.05) motion.dir = motion.x < previousX ? -1 : 1
      }
      for (let index = 0; index < ambientMotions.current.length; index++) {
        const motion = ambientMotions.current[index]
        if (!motion) continue
        const island = list[index % list.length] ?? list[0]
        if (!island) continue
        const angle = simTime * 0.32 + motion.seed
        const previousX = motion.x
        motion.x = island.point.x + Math.cos(angle) * island.width * 0.52
        motion.y = island.point.y + Math.sin(angle) * island.width * 0.36 - island.width * 0.22
        if (Math.abs(motion.x - previousX) > 0.05) motion.dir = motion.x < previousX ? -1 : 1
      }
      if (!current.gentle && activeAliens.length && simTime > nextZapAt.current) {
        const spec = activeAliens[nextAlien.current % activeAliens.length]
        const motion = spec ? critterMotions.current.get(spec.id) : undefined
        const target = actorPoint(spec?.actorId)
        if (spec && motion && target) {
          spawnRay({ x: motion.x, y: motion.y - 4 }, { x: target.x, y: target.y - 14 })
          callbacks.current.onZap(spec.actorId ?? '')
          spawnPoof(target.x, target.y - 38, '−5')
          animateHit(spec.actorId)
          nextAlien.current = (nextAlien.current + 1) % activeAliens.length
        }
        nextZapAt.current = simTime + 7 + randomBetween(simTime, 0, 4)
      }

      applyPositions()
    }

    frame = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(frame)
  }, [])

  // Celebration and thank-you poofs when replies are observed.
  useEffect(() => {
    const removed = removedPositions.current
    removedPositions.current = []
    for (const point of removed) spawnPoof(point.x, point.y, '✓')
    if (answered > previousAnswered.current) {
      const delta = answered - previousAnswered.current
      previousAnswered.current = answered
      const list = islandsRef.current
      if (list.length) {
        for (let index = 0; index < Math.min(delta, 4); index++) {
          const island = list[(index + hashText(String(answered))) % list.length] ?? list[0]
          if (!island) continue
          const point = islandRimPoint(island, index * 11 + 5, 0.46)
          spawnPoof(point.x, point.y - 16, kind === 'meadow' ? '+2 bunnies' : 'Shield +30')
        }
      }
    } else {
      previousAnswered.current = answered
    }
  }, [specs, answered, kind])

  const bunnyList = islands.length && kind === 'meadow' ? Array.from({ length: Math.max(0, bunnies) }, (_, index) => index) : []

  return (
    <div className="pm-critters" data-kind={kind} data-paused={paused || undefined} data-gentle={gentle || undefined}>
      {bunnyList.map(index => (
        <div
          key={`bunny-${index}`}
          ref={node => { bunnyLayerRef.current[index] = node }}
          className="pm-critter pm-bunny"
          aria-hidden="true"
        >
          <div className="pm-critter-art"><BunnySprite /></div>
        </div>
      ))}
      {Array.from({ length: ambientCount }, (_, index) => (
        <div
          key={`ambient-alien-${index}`}
          ref={node => { ambientNodes.current[index] = node }}
          className="pm-critter pm-ambient-alien"
          data-kind="alien"
          aria-hidden="true"
        >
          <div className="pm-critter-art"><AlienSprite /></div>
        </div>
      ))}
      {specs.map(spec => {
        const label = spec.ask.sender || spec.ask.source || 'An agent'
        const prompt = spec.ask.question || spec.ask.title || 'Waiting for a reply'
        return (
          <button
            key={spec.id}
            type="button"
            ref={node => {
              if (node) critterNodes.current.set(spec.id, node)
              else critterNodes.current.delete(spec.id)
            }}
            className="pm-critter pm-fox"
            data-kind={spec.kind}
            aria-label={`Attention from ${label}: ${prompt}`}
            title={`${label} · ${prompt}`}
            onClick={() => callbacks.current.onAsk(spec.ask)}
          >
            <div className="pm-critter-art">
              {spec.kind === 'alien' ? <AlienSprite /> : <FoxSprite />}
            </div>
            <span className="pm-critter-badge" aria-hidden="true">!</span>
          </button>
        )
      })}
      {overflow > 0 && (
        <button type="button" className="pm-critter-more" onClick={() => callbacks.current.onOverflow()}>
          +{overflow} more {overflow === 1 ? 'request' : 'requests'}
        </button>
      )}
      <div ref={rayLayerRef} className="pm-critter-rays" aria-hidden="true" />
      <div ref={poofLayerRef} className="pm-critter-poofs" aria-hidden="true" />
    </div>
  )
}

function animateHit(actorId: string | undefined) {
  if (!actorId) return
  const seats = document.querySelectorAll<HTMLElement>('.pm-island-seat[data-agent-id]')
  for (const seat of seats) {
    if (seat.dataset.agentId !== actorId) continue
    const portrait = seat.querySelector<HTMLElement>('.pm-island-portrait')
    if (portrait && typeof portrait.animate === 'function') {
      portrait.animate([
        { transform: 'translate(0, 0)', filter: 'brightness(1)' },
        { transform: 'translate(-4px, -6px)', filter: 'brightness(1.7)' },
        { transform: 'translate(4px, 0)', filter: 'brightness(1)' },
        { transform: 'translate(-2px, 0)' },
        { transform: 'translate(0, 0)' },
      ], { duration: 420, easing: 'ease-out' })
    }
    return
  }
}
