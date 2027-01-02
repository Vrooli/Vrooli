import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type MouseEvent as ReactMouseEvent,
  type PointerEvent as ReactPointerEvent,
} from 'react'
import {
  Activity,
  BookOpen,
  Hexagon,
  ListChecks,
  MessagesSquare,
  Shield,
  Sparkles,
  Star,
  Users,
  Wand2,
} from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { AgentPortrait, PortraitIcon } from '@/components/chat/motion/AgentPortrait'
import { seatLabels } from '@/world/hud/islands/seats'
import { actorLabel } from '@/world/hud/observedWork'
import type { WorldActor } from './types'
import type { WorldCustomization } from './customization'
import type { WorldTheme } from '../worldTheme'
import type { LandscapeId } from '@/world/hud/islands/landscape'
import meadow from '@/assets/islands/meadow.webp'
import meadowGarden from '@/assets/islands/meadow-garden.webp'
import meadowLookout from '@/assets/islands/meadow-lookout.webp'
import meadowPond from '@/assets/islands/meadow-pond.webp'
import orbit from '@/assets/islands/orbit.webp'
import orbitObservatory from '@/assets/islands/orbit-observatory.webp'
import orbitRocket from '@/assets/islands/orbit-rocket.webp'

const meadowIslands = [meadow, meadowPond, meadowLookout, meadowGarden]
const orbitIslands = [orbit, orbitObservatory, orbitRocket]
import {
  CANVAS_HEIGHT,
  CANVAS_WIDTH,
  MAX_ZOOM,
  MIN_ZOOM,
  buildEdges,
  cameraScale,
  cameraTransform,
  clamp,
  clampCamera,
  computeFit,
  fitCameraToIslands,
  easeOutCubic,
  islandFocusZoom,
  islandGroundPoint,
  layoutSeats,
  nearestIsland,
  panCamera,
  screenToWorld,
  seatPoint,
  vecScreenToWorld,
  zoomCameraAt,
  type Camera,
  type Point,
  type Size,
} from './geometry'
import { Critters } from './Critters'
import { WaterLife } from './WaterLife'
import type { VitalityKind, WorldAsk } from './vitality'
import { ExplorerSprite } from './sprites'

export interface ArchipelagoHandle {
  fitAll: (animate?: boolean) => void
  focusIsland: (index: number, animate?: boolean) => void
  focusAgent: (id: string, animate?: boolean) => void
  zoomBy: (factor: number) => void
  rotateBy: (degrees: number) => void
  recenter: () => void
  greet: (id: string) => void
}

export interface ArchipelagoProps {
  seats: readonly (string | null)[]
  actors: readonly WorldActor[]
  visibleIds: ReadonlySet<string> | null
  theme: WorldTheme
  worldId: LandscapeId
  customization: WorldCustomization
  focusedId: string | null
  onFocus: (id: string | null) => void
  onChatActor?: (actor: WorldActor) => void
  asks: readonly WorldAsk[]
  vitalityKind: VitalityKind
  bunnies: number
  shields: Record<string, number>
  answered: number
  celebrate: boolean
  paused: boolean
  gentle: boolean
  reduced: boolean
  walkMode: boolean
  onWalkModeChange: (walk: boolean) => void
  onAsk: (ask: WorldAsk) => void
  onBunnyCaught: () => void
  onZap: (actorId: string) => void
  onAttentionOverflow: () => void
  hideIslandPlate?: boolean
  night?: boolean
  onSecret?: () => void
}

type GestureState =
  | { type: 'pan'; pointerId: number; startX: number; startY: number; startCamera: Camera; moved: boolean }
  | { type: 'pinch'; pinchDistance: number; pinchLocal: Point; pinchCamera: Camera; moved: boolean }

function lerp(from: number, to: number, t: number) {
  return from + (to - from) * t
}

function greetingFor(actor: WorldActor) {
  if (actor.ownerState) {
    return actor.ownerState === 'needs_review' || actor.ownerState === 'approval_pending'
      ? 'Could you take a look?'
      : 'Waiting for a hand.'
  }
  if (actor.state === 'failed') return 'That run hit a snag.'
  if (actor.state === 'working') return 'On it!'
  return 'Hi! What’s next?'
}

function moodFor(actor: WorldActor, celebrate: boolean) {
  if (celebrate) return 'celebrating'
  if (actor.ownerState) return 'waiting'
  if (actor.state === 'failed') return 'worried'
  if (actor.state === 'working') return 'working'
  return 'available'
}

function normalizeKey(key: string) {
  return key.toLowerCase()
}

function isTypingTarget(target: EventTarget | null) {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable
}

function dialogOpen() {
  return Boolean(document.querySelector('[role="dialog"]'))
}

export const Archipelago = forwardRef<ArchipelagoHandle, ArchipelagoProps>(function Archipelago({
  seats,
  actors,
  visibleIds,
  theme,
  worldId,
  customization,
  focusedId,
  onFocus,
  onChatActor,
  asks,
  vitalityKind,
  bunnies,
  shields,
  answered,
  celebrate,
  paused,
  gentle,
  reduced,
  walkMode,
  onWalkModeChange,
  onAsk,
  onBunnyCaught,
  onZap,
  onAttentionOverflow,
  hideIslandPlate = false,
  night = false,
  onSecret,
}, ref) {
  const navigate = useNavigate()
  const stageRef = useRef<HTMLDivElement>(null)
  const canvasRef = useRef<HTMLDivElement>(null)
  const minimapRef = useRef<HTMLDivElement>(null)
  const minimapViewRef = useRef<SVGRectElement>(null)
  const minimapWalkerRef = useRef<SVGCircleElement>(null)
  const walkerRef = useRef<HTMLDivElement>(null)
  const walkTargetRef = useRef<HTMLSpanElement>(null)

  const cameraRef = useRef<Camera>({ x: CANVAS_WIDTH / 2, y: CANVAS_HEIGHT / 2, zoom: 1, rotation: 0 })
  const fitRef = useRef(0.7)
  const stageSizeRef = useRef<Size>({ width: 1000, height: 700 })
  const animationRef = useRef<number | null>(null)
  const wheelTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const speechTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  const [activeIsland, setActiveIsland] = useState<number | null>(null)
  const [nearbyId, setNearbyId] = useState<string | null>(null)
  const [speech, setSpeech] = useState<{ agentId: string; text: string; key: number } | null>(null)
  const activeIslandRef = useRef<number | null>(null)
  const nearbyRef = useRef<string | null>(null)
  const walkerPos = useRef<Point>({ x: CANVAS_WIDTH / 2, y: CANVAS_HEIGHT / 2 })
  const walkerDir = useRef(1)
  const walkerTarget = useRef<Point | null>(null)
  const keysRef = useRef<Set<string>>(new Set())
  const pointers = useRef(new Map<number, Point>())
  const gesture = useRef<GestureState | null>(null)
  const minimapDrag = useRef(false)

  const islands = useMemo(() => layoutSeats(seats), [seats])
  const visibleIslands = useMemo(() => islands.filter(island =>
    island.ids.some(id => id && (!visibleIds || visibleIds.has(id)))), [islands, visibleIds])
  const edges = useMemo(
    () => buildEdges(visibleIslands.map(island => island.point), visibleIslands[0]?.width ?? 400),
    [visibleIslands],
  )
  const allEdges = useMemo(
    () => buildEdges(islands.map(island => island.point), islands[0]?.width ?? 400),
    [islands],
  )

  const actorById = useMemo(() => new Map(actors.map(actor => [actor.id, actor])), [actors])
  const islandInfo = useMemo(() => new Map(islands.map(island => {
    const members = island.ids
      .map(id => (id ? actorById.get(id) : undefined))
      .filter((actor): actor is WorldActor => Boolean(actor))
    const teams = [...new Set(members.map(member => member.teamName).filter((name): name is string => Boolean(name)))]
    const working = members.filter(member =>
      member.state === 'working' || Boolean(member.ownerState) || Boolean(member.runId)).length
    const teamLabel = teams.length === 1 ? (teams[0] ?? '') : null
    const label = teamLabel ?? `${members.length} ${members.length === 1 ? 'agent' : 'agents'}`
    return [island.island, { members, working, label, teamLabel }] as const
  })), [islands, actorById])

  const islandsRef = useRef(islands)
  const visibleIslandsRef = useRef(visibleIslands)
  const visibleIdsRef = useRef(visibleIds)
  const actorByIdRef = useRef(actorById)
  const seatsRef = useRef(seats)
  const focusedIdRef = useRef(focusedId)
  const reducedRef = useRef(reduced)
  const walkModeRef = useRef(walkMode)
  const onFocusRef = useRef(onFocus)
  const onChatActorRef = useRef(onChatActor)
  const onWalkModeChangeRef = useRef(onWalkModeChange)

  islandsRef.current = islands
  visibleIslandsRef.current = visibleIslands
  actorByIdRef.current = actorById
  seatsRef.current = seats
  focusedIdRef.current = focusedId
  visibleIdsRef.current = visibleIds
  reducedRef.current = reduced
  walkModeRef.current = walkMode
  onFocusRef.current = onFocus
  onChatActorRef.current = onChatActor
  onWalkModeChangeRef.current = onWalkModeChange

  const commitActive = useCallback((index: number | null) => {
    if (activeIslandRef.current === index) return
    activeIslandRef.current = index
    setActiveIsland(index)
  }, [])

  const updateWalker = useCallback((moving = false) => {
    const walker = walkerRef.current
    if (!walker) return
    const position = walkerPos.current
    walker.style.transform = `translate3d(${position.x.toFixed(1)}px, ${position.y.toFixed(1)}px, 0) translate(-50%, -92%)`
    walker.dataset.walking = moving ? 'true' : 'false'
    walker.dataset.flip = walkerDir.current < 0 ? 'true' : 'false'
    const target = walkTargetRef.current
    if (target) {
      const pending = walkerTarget.current
      target.style.display = pending ? 'block' : 'none'
      if (pending) {
        target.style.left = `${pending.x}px`
        target.style.top = `${pending.y}px`
      }
    }
    const dot = minimapWalkerRef.current
    if (dot) {
      dot.setAttribute('cx', String(position.x))
      dot.setAttribute('cy', String(position.y))
    }
  }, [])

  const applyCamera = useCallback(() => {
    const canvas = canvasRef.current
    if (!canvas) return
    const camera = cameraRef.current
    canvas.style.transform = cameraTransform(camera, fitRef.current)
    const view = minimapViewRef.current
    const stage = stageSizeRef.current
    if (view && stage.width && stage.height) {
      const scale = cameraScale(fitRef.current, camera)
      const width = stage.width / scale
      const height = stage.height / scale
      view.setAttribute('x', String(camera.x - width / 2))
      view.setAttribute('y', String(camera.y - height / 2))
      view.setAttribute('width', String(width))
      view.setAttribute('height', String(height))
      view.setAttribute('transform', `rotate(${(-camera.rotation * 180 / Math.PI).toFixed(2)} ${camera.x.toFixed(1)} ${camera.y.toFixed(1)})`)
    }
    const dot = minimapWalkerRef.current
    if (dot) {
      dot.setAttribute('cx', String(walkerPos.current.x))
      dot.setAttribute('cy', String(walkerPos.current.y))
    }
  }, [])

  const stopAnimation = useCallback(() => {
    if (animationRef.current !== null) {
      cancelAnimationFrame(animationRef.current)
      animationRef.current = null
    }
  }, [])

  const settleView = useCallback(() => {
    const camera = cameraRef.current
    let next: number | null = null
    if (camera.zoom > 1.12 && islandsRef.current.length) {
      const nearest = nearestIsland(islandsRef.current, camera)
      const island = nearest ? islandsRef.current.find(item => item.island === nearest.index) : undefined
      if (nearest && island && nearest.distance < island.width * 0.95) next = nearest.index
      else next = activeIslandRef.current
    }
    commitActive(next)
  }, [commitActive])

  const animateCamera = useCallback((target: Camera, duration = 420) => {
    stopAnimation()
    const end = clampCamera(target)
    if (duration <= 0 || reducedRef.current) {
      cameraRef.current = end
      applyCamera()
      settleView()
      return
    }
    const start = { ...cameraRef.current }
    const started = performance.now()
    const step = (now: number) => {
      const progress = easeOutCubic((now - started) / duration)
      cameraRef.current = {
        x: lerp(start.x, end.x, progress),
        y: lerp(start.y, end.y, progress),
        zoom: lerp(start.zoom, end.zoom, progress),
        rotation: lerp(start.rotation, end.rotation, progress),
      }
      applyCamera()
      if (progress < 1) {
        animationRef.current = requestAnimationFrame(step)
      } else {
        animationRef.current = null
        cameraRef.current = end
        applyCamera()
        settleView()
      }
    }
    animationRef.current = requestAnimationFrame(step)
  }, [applyCamera, settleView, stopAnimation])

  const focusIsland = useCallback((index: number, animate = true) => {
    const island = islandsRef.current.find(item => item.island === index)
    if (!island) return
    const zoom = islandFocusZoom(stageSizeRef.current, island.width, fitRef.current)
    commitActive(index)
    animateCamera({ ...cameraRef.current, x: island.point.x, y: island.point.y, zoom }, animate ? 460 : 0)
  }, [animateCamera, commitActive])

  const focusAgent = useCallback((id: string, animate = true, rotation = cameraRef.current.rotation) => {
    const index = seatsRef.current.indexOf(id)
    if (index < 0) return
    const island = islandsRef.current.find(item => item.island === Math.floor(index / 5)) ?? islandsRef.current[0]
    if (!island) return
    const point = seatPoint(island, index % 5)
    // Keep the island comfortably framed and draw attention to the seat.
    const focusPoint = {
      x: island.point.x + (point.x - island.point.x) * 0.35,
      y: island.point.y + (point.y - island.point.y) * 0.35,
    }
    const stage = stageSizeRef.current
    const compact = stage.width < 620
    const baseZoom = Math.max(islandFocusZoom(stage, island.width, fitRef.current), 1.1)
    const zoom = clamp(Math.max(baseZoom * 1.06, Math.min(cameraRef.current.zoom, 2.9)), 1.05, compact ? 3.8 : 3.1)
    // On phones the selected sheet covers the lower part of the stage, so keep
    // the island above it while an agent is selected.
    const offset = compact ? (stage.height * 0.17) / (fitRef.current * zoom) : 0
    commitActive(island.island)
    animateCamera({ ...cameraRef.current, x: focusPoint.x, y: focusPoint.y + offset, zoom, rotation }, animate ? 520 : 0)
  }, [animateCamera, commitActive])

  const fitAll = useCallback((animate = true) => {
    commitActive(null)
    const filtered = Boolean(visibleIdsRef.current)
    const shown = filtered ? visibleIslandsRef.current : islandsRef.current
    let target = { x: CANVAS_WIDTH / 2, y: CANVAS_HEIGHT / 2, zoom: 1, rotation: 0 }
    const only = filtered && shown.length === 1 ? shown[0] : undefined
    if (only) {
      target = {
        x: only.point.x,
        y: only.point.y,
        zoom: islandFocusZoom(stageSizeRef.current, only.width, fitRef.current),
        rotation: 0,
      }
    } else if (filtered && shown.length > 1) {
      target = fitCameraToIslands(shown, stageSizeRef.current, fitRef.current)
    }
    animateCamera({
      ...cameraRef.current,
      x: target.x,
      y: target.y,
      zoom: target.zoom,
      rotation: target.rotation,
    }, animate ? 420 : 0)
  }, [animateCamera, commitActive])

  const zoomBy = useCallback((factor: number) => {
    const camera = cameraRef.current
    const stage = stageSizeRef.current
    const next = zoomCameraAt(
      camera,
      camera.zoom * factor,
      { x: stage.width / 2, y: stage.height / 2 },
      stage,
      fitRef.current,
    )
    animateCamera(next, 180)
  }, [animateCamera])

  const rotateBy = useCallback((degrees: number) => {
    const camera = cameraRef.current
    animateCamera({ ...camera, rotation: camera.rotation + degrees * Math.PI / 180 }, 280)
  }, [animateCamera])

  const recenter = useCallback(() => {
    if (focusedIdRef.current) {
      focusAgent(focusedIdRef.current, true, 0)
      return
    }
    const index = activeIslandRef.current
    if (index !== null) {
      const island = islandsRef.current.find(item => item.island === index)
      if (island) {
        commitActive(index)
        animateCamera({
          ...cameraRef.current,
          x: island.point.x,
          y: island.point.y,
          zoom: islandFocusZoom(stageSizeRef.current, island.width, fitRef.current),
          rotation: 0,
        }, 420)
        return
      }
    }
    commitActive(null)
    animateCamera({
      ...cameraRef.current,
      x: CANVAS_WIDTH / 2,
      y: CANVAS_HEIGHT / 2,
      zoom: 1,
      rotation: 0,
    }, 420)
  }, [animateCamera, commitActive, focusAgent])

  const greet = useCallback((id: string) => {
    const actor = actorByIdRef.current.get(id)
    if (!actor) return
    setSpeech({ agentId: id, text: greetingFor(actor), key: Date.now() })
    if (speechTimerRef.current) clearTimeout(speechTimerRef.current)
    speechTimerRef.current = setTimeout(() => setSpeech(null), 2800)
  }, [])

  const handleTalk = useCallback((actor: WorldActor) => {
    onFocusRef.current(actor.id)
    greet(actor.id)
  }, [greet])

  useImperativeHandle(ref, () => ({
    fitAll,
    focusIsland,
    focusAgent: (id, animate) => focusAgent(id, animate),
    zoomBy,
    rotateBy,
    recenter,
    greet,
  }), [fitAll, focusIsland, focusAgent, zoomBy, rotateBy, recenter, greet])

  // Recompute the fitted scale when the stage or island count changes.
  useLayoutEffect(() => {
    const stage = stageRef.current
    if (!stage) return
    const measure = () => {
      const rect = stage.getBoundingClientRect()
      if (!rect.width || !rect.height) return
      stageSizeRef.current = { width: rect.width, height: rect.height }
      fitRef.current = computeFit(rect.width, rect.height, islandsRef.current.length)
      applyCamera()
      if (walkModeRef.current) updateWalker(false)
    }
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(measure)
    observer.observe(stage)
    return () => observer.disconnect()
  }, [islands.length, applyCamera, updateWalker])

  // Selecting an agent from the roster or a seat brings their island into view.
  const lastFocusedRef = useRef<string | null>(null)
  useEffect(() => {
    if (!focusedId) {
      lastFocusedRef.current = null
      return
    }
    if (lastFocusedRef.current === focusedId) return
    lastFocusedRef.current = focusedId
    if (walkModeRef.current) return
    focusAgent(focusedId)
  }, [focusedId, focusAgent])

  // When a roster search or filter changes the visible districts, frame just
  // those islands instead of leaving a single result tiny in the full grid.
  const filterShape = visibleIds ? visibleIslands.map(island => island.island).join(',') : 'all'
  const previousFilterShape = useRef(filterShape)
  useEffect(() => {
    if (previousFilterShape.current === filterShape) return
    previousFilterShape.current = filterShape
    if (visibleIslands.length === 0) return
    fitAll(true)
  }, [filterShape, visibleIslands.length, fitAll])

  // Wheel and trackpad zoom around the cursor.
  useEffect(() => {
    const stage = stageRef.current
    if (!stage) return
    const onWheel = (event: WheelEvent) => {
      event.preventDefault()
      stopAnimation()
      const rect = stage.getBoundingClientRect()
      const local = { x: event.clientX - rect.left, y: event.clientY - rect.top }
      const factor = Math.exp(-event.deltaY * 0.0014)
      cameraRef.current = zoomCameraAt(
        cameraRef.current,
        cameraRef.current.zoom * factor,
        local,
        stageSizeRef.current,
        fitRef.current,
      )
      applyCamera()
      if (wheelTimerRef.current) clearTimeout(wheelTimerRef.current)
      wheelTimerRef.current = setTimeout(() => {
        wheelTimerRef.current = null
        settleView()
      }, 180)
    }
    stage.addEventListener('wheel', onWheel, { passive: false })
    return () => stage.removeEventListener('wheel', onWheel)
  }, [applyCamera, settleView, stopAnimation])

  // Keyboard controls: pan/zoom when exploring, walk/talk in Walk mode.
  useEffect(() => {
    const clearKeys = () => keysRef.current.clear()
    const onKeyDown = (event: KeyboardEvent) => {
      if (isTypingTarget(event.target) || dialogOpen()) return
      const key = normalizeKey(event.key)
      if (walkModeRef.current) {
        if (['w', 'a', 's', 'd', 'arrowup', 'arrowdown', 'arrowleft', 'arrowright'].includes(key)) {
          event.preventDefault()
          keysRef.current.add(key)
          walkerTarget.current = null
          return
        }
        if (key === 'e' || key === 'enter') {
          const near = nearbyRef.current
          if (near) {
            const actor = actorByIdRef.current.get(near)
            if (actor) {
              event.preventDefault()
              onFocusRef.current(actor.id)
              greet(actor.id)
            }
          }
          return
        }
        if (key === 'escape') {
          event.preventDefault()
          keysRef.current.clear()
          walkerTarget.current = null
          onWalkModeChangeRef.current(false)
          return
        }
        return
      }
      const panDirections: Record<string, Point> = {
        arrowleft: { x: -1, y: 0 }, a: { x: -1, y: 0 },
        arrowright: { x: 1, y: 0 }, d: { x: 1, y: 0 },
        arrowup: { x: 0, y: -1 }, w: { x: 0, y: -1 },
        arrowdown: { x: 0, y: 1 }, s: { x: 0, y: 1 },
      }
      const direction = panDirections[key]
      if (direction) {
        event.preventDefault()
        stopAnimation()
        const camera = cameraRef.current
        const step = 82 / cameraScale(fitRef.current, camera)
        const move = vecScreenToWorld(direction.x * step, direction.y * step, camera.rotation)
        cameraRef.current = clampCamera({ ...camera, x: camera.x + move.x, y: camera.y + move.y })
        applyCamera()
        settleView()
        return
      }
      if (key === '+' || key === '=') {
        event.preventDefault()
        zoomBy(1.15)
        return
      }
      if (key === '-' || key === '_') {
        event.preventDefault()
        zoomBy(1 / 1.15)
        return
      }
      if (key === '0' || key === 'home') {
        event.preventDefault()
        fitAll()
        return
      }
      if (key === 'r') {
        event.preventDefault()
        rotateBy(45)
        return
      }
      if (key === 'escape' && focusedIdRef.current) {
        event.preventDefault()
        onFocusRef.current(null)
      }
    }
    const onKeyUp = (event: KeyboardEvent) => {
      keysRef.current.delete(normalizeKey(event.key))
    }
    window.addEventListener('keydown', onKeyDown)
    window.addEventListener('keyup', onKeyUp)
    window.addEventListener('blur', clearKeys)
    return () => {
      window.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('keyup', onKeyUp)
      window.removeEventListener('blur', clearKeys)
    }
  }, [applyCamera, fitAll, greet, rotateBy, settleView, stopAnimation, zoomBy])

  // Walk mode: move the explorer with keys or a ground tap, follow and greet.
  useEffect(() => {
    if (!walkMode) {
      keysRef.current.clear()
      walkerTarget.current = null
      nearbyRef.current = null
      setNearbyId(null)
      return
    }
    const list = islandsRef.current
    if (list.length) {
      const island = list.find(item => item.island === activeIslandRef.current) ?? list[0]
      if (island) {
        if (Math.hypot(walkerPos.current.x - island.point.x, walkerPos.current.y - island.point.y) > island.width * 2.5) {
          walkerPos.current = { x: island.point.x, y: island.point.y }
        }
        const walkingZoom = clamp(Math.max(1.4, islandFocusZoom(stageSizeRef.current, island.width, fitRef.current) * 0.68), 1.4, 2.6)
        animateCamera({
          ...cameraRef.current,
          x: walkerPos.current.x,
          y: walkerPos.current.y,
          zoom: Math.max(cameraRef.current.zoom, walkingZoom),
        }, 360)
      }
    }
    updateWalker(false)
    const keySet = keysRef.current
    let frame = 0
    let last = performance.now()
    let proximityClock = 0
    let wasMoving = false

    const findNearby = (point: Point) => {
      let bestId: string | null = null
      let bestDistance = Infinity
      const seatList = seatsRef.current
      const visible = visibleIdsRef.current
      for (let index = 0; index < seatList.length; index++) {
        const id = seatList[index]
        if (!id || (visible && !visible.has(id))) continue
        const island = list.find(item => item.island === Math.floor(index / 5))
        if (!island) continue
        const anchor = seatPoint(island, index % 5)
        const distance = Math.hypot(anchor.x - point.x, anchor.y - point.y)
        if (distance < bestDistance) {
          bestDistance = distance
          bestId = id
        }
      }
      return bestDistance <= 108 ? bestId : null
    }

    const tick = (now: number) => {
      frame = requestAnimationFrame(tick)
      const dt = Math.min(0.05, Math.max(0, (now - last) / 1000))
      last = now
      if (document.hidden) return
      const keys = keySet
      let dx = 0
      let dy = 0
      if (keys.has('w') || keys.has('arrowup')) dy -= 1
      if (keys.has('s') || keys.has('arrowdown')) dy += 1
      if (keys.has('a') || keys.has('arrowleft')) dx -= 1
      if (keys.has('d') || keys.has('arrowright')) dx += 1
      let moving = false
      const speed = 172
      if (dx !== 0 || dy !== 0) {
        const length = Math.hypot(dx, dy) || 1
        const direction = vecScreenToWorld(dx / length, dy / length, cameraRef.current.rotation)
        walkerPos.current = {
          x: clamp(walkerPos.current.x + direction.x * speed * dt, 22, CANVAS_WIDTH - 22),
          y: clamp(walkerPos.current.y + direction.y * speed * dt, 22, CANVAS_HEIGHT - 22),
        }
        if (Math.abs(direction.x) > 0.01) walkerDir.current = direction.x < 0 ? -1 : 1
        moving = true
      } else if (walkerTarget.current) {
        const tx = walkerTarget.current.x - walkerPos.current.x
        const ty = walkerTarget.current.y - walkerPos.current.y
        const distance = Math.hypot(tx, ty)
        if (distance < 6) {
          walkerTarget.current = null
        } else {
          const step = Math.min(distance, speed * dt)
          walkerPos.current = {
            x: clamp(walkerPos.current.x + (tx / distance) * step, 22, CANVAS_WIDTH - 22),
            y: clamp(walkerPos.current.y + (ty / distance) * step, 22, CANVAS_HEIGHT - 22),
          }
          if (Math.abs(tx) > 0.1) walkerDir.current = tx < 0 ? -1 : 1
          moving = true
        }
      }
      if (moving) {
        if (animationRef.current !== null) {
          cancelAnimationFrame(animationRef.current)
          animationRef.current = null
        }
        cameraRef.current = clampCamera({
          ...cameraRef.current,
          x: walkerPos.current.x,
          y: walkerPos.current.y,
        })
        applyCamera()
      }
      if (moving || wasMoving !== moving || walkerTarget.current === null) {
        updateWalker(moving)
      }
      wasMoving = moving
      proximityClock += dt
      if (proximityClock >= 0.08) {
        proximityClock = 0
        const near = findNearby(walkerPos.current)
        if (near !== nearbyRef.current) {
          nearbyRef.current = near
          setNearbyId(near)
        }
        if (list.length > 1) {
          const nearest = nearestIsland(list, walkerPos.current)
          const island = nearest ? list.find(item => item.island === nearest.index) : undefined
          if (nearest && island && nearest.distance < island.width * 0.95) commitActive(nearest.index)
        }
      }
    }
    frame = requestAnimationFrame(tick)
    return () => {
      cancelAnimationFrame(frame)
      keySet.clear()
      nearbyRef.current = null
      setNearbyId(null)
      if (animationRef.current !== null) {
        cancelAnimationFrame(animationRef.current)
        animationRef.current = null
      }
    }
  }, [walkMode, animateCamera, applyCamera, commitActive, updateWalker, reduced])

  useEffect(() => () => {
    stopAnimation()
    if (wheelTimerRef.current) clearTimeout(wheelTimerRef.current)
    if (speechTimerRef.current) clearTimeout(speechTimerRef.current)
  }, [stopAnimation])

  const localPoint = (event: { clientX: number; clientY: number }): Point => {
    const rect = stageRef.current?.getBoundingClientRect()
    if (!rect) return { x: 0, y: 0 }
    return { x: event.clientX - rect.left, y: event.clientY - rect.top }
  }

  const onPointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.pointerType === 'mouse' && event.button !== 0) return
    const target = event.target as HTMLElement | null
    if (target?.closest('button, a, input, select, textarea, .pm-world-focusbar, .pm-world-minimap, .pm-world-talk-prompt')) return
    pointers.current.set(event.pointerId, { x: event.clientX, y: event.clientY })
    try { event.currentTarget.setPointerCapture(event.pointerId) } catch { /* Older browsers ignore capture. */ }
    stopAnimation()
    if (pointers.current.size === 1) {
      gesture.current = {
        type: 'pan',
        pointerId: event.pointerId,
        startX: event.clientX,
        startY: event.clientY,
        startCamera: { ...cameraRef.current },
        moved: false,
      }
    } else if (pointers.current.size === 2) {
      const [a, b] = [...pointers.current.values()]
      if (!a || !b) return
      const rect = stageRef.current?.getBoundingClientRect()
      const midpoint = rect
        ? { x: (a.x + b.x) / 2 - rect.left, y: (a.y + b.y) / 2 - rect.top }
        : { x: stageSizeRef.current.width / 2, y: stageSizeRef.current.height / 2 }
      gesture.current = {
        type: 'pinch',
        pinchDistance: Math.max(1, Math.hypot(a.x - b.x, a.y - b.y)),
        pinchLocal: midpoint,
        pinchCamera: { ...cameraRef.current },
        moved: true,
      }
    }
  }

  const onPointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (pointers.current.has(event.pointerId)) {
      pointers.current.set(event.pointerId, { x: event.clientX, y: event.clientY })
    }
    const current = gesture.current
    if (!current) return
    if (current.type === 'pinch') {
      if (pointers.current.size < 2) return
      const [a, b] = [...pointers.current.values()]
      if (!a || !b) return
      const distance = Math.max(1, Math.hypot(a.x - b.x, a.y - b.y))
      const rect = stageRef.current?.getBoundingClientRect()
      if (!rect) return
      const midpoint = { x: (a.x + b.x) / 2 - rect.left, y: (a.y + b.y) / 2 - rect.top }
      const zoom = clamp(current.pinchCamera.zoom * (distance / current.pinchDistance), MIN_ZOOM, MAX_ZOOM)
      const zoomed = zoomCameraAt(current.pinchCamera, zoom, current.pinchLocal, stageSizeRef.current, fitRef.current)
      cameraRef.current = clampCamera(panCamera(
        zoomed,
        midpoint.x - current.pinchLocal.x,
        midpoint.y - current.pinchLocal.y,
        fitRef.current * zoomed.zoom,
      ))
      applyCamera()
      return
    }
    const dx = event.clientX - current.startX
    const dy = event.clientY - current.startY
    if (!current.moved && Math.hypot(dx, dy) > 4) current.moved = true
    if (!current.moved) return
    cameraRef.current = clampCamera(panCamera(
      current.startCamera,
      dx,
      dy,
      cameraScale(fitRef.current, current.startCamera),
    ))
    applyCamera()
  }

  const finishPointer = (event: ReactPointerEvent<HTMLDivElement>, cancelled: boolean) => {
    pointers.current.delete(event.pointerId)
    const current = gesture.current
    if (!current) return
    if (current.type === 'pan' && current.pointerId === event.pointerId) {
      if (!current.moved && !cancelled && walkModeRef.current) {
        const local = localPoint(event)
        const camera = cameraRef.current
        const world = screenToWorld(local, camera, cameraScale(fitRef.current, camera), stageSizeRef.current)
        walkerTarget.current = {
          x: clamp(world.x, 22, CANVAS_WIDTH - 22),
          y: clamp(world.y, 22, CANVAS_HEIGHT - 22),
        }
        keysRef.current.clear()
        updateWalker(false)
      }
      if (pointers.current.size === 0) {
        gesture.current = null
        settleView()
      }
      return
    }
    if (current.type === 'pinch') {
      if (pointers.current.size === 1) {
        const remaining = [...pointers.current.entries()][0]
        if (remaining) {
          const [pointerId, point] = remaining
          gesture.current = {
            type: 'pan',
            pointerId,
            startX: point.x,
            startY: point.y,
            startCamera: { ...cameraRef.current },
            moved: false,
          }
        }
      } else if (pointers.current.size === 0) {
        gesture.current = null
        settleView()
      }
    }
  }

  const focusFromMinimap = (event: ReactPointerEvent<HTMLDivElement>) => {
    const element = minimapRef.current
    if (!element) return null
    const rect = element.getBoundingClientRect()
    if (!rect.width || !rect.height) return null
    return {
      x: clamp(((event.clientX - rect.left) / rect.width) * CANVAS_WIDTH, 0, CANVAS_WIDTH),
      y: clamp(((event.clientY - rect.top) / rect.height) * CANVAS_HEIGHT, 0, CANVAS_HEIGHT),
    }
  }

  const onMinimapDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    event.stopPropagation()
    event.preventDefault()
    const point = focusFromMinimap(event)
    if (!point) return
    minimapDrag.current = true
    try { event.currentTarget.setPointerCapture(event.pointerId) } catch { /* Ignore capture failures. */ }
    stopAnimation()
    cameraRef.current = clampCamera({ ...cameraRef.current, x: point.x, y: point.y })
    applyCamera()
  }
  const onMinimapMove = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!minimapDrag.current) return
    event.stopPropagation()
    const point = focusFromMinimap(event)
    if (!point) return
    cameraRef.current = clampCamera({ ...cameraRef.current, x: point.x, y: point.y })
    applyCamera()
  }
  const onMinimapUp = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!minimapDrag.current) return
    event.stopPropagation()
    minimapDrag.current = false
    settleView()
  }

  const focusIslands = visibleIds ? visibleIslands : islands
  const focusValue = activeIsland !== null && focusIslands.some(island => island.island === activeIsland)
    ? String(activeIsland)
    : 'all'
  const visibleAgentsOnIslands = focusIslands.reduce((total, island) =>
    total + island.ids.filter(id => id && (!visibleIds || visibleIds.has(id)) && actorById.has(id)).length, 0)
  const stepIsland = (delta: number) => {
    if (!focusIslands.length) return
    if (activeIsland === null || !focusIslands.some(island => island.island === activeIsland)) {
      const first = focusIslands[delta > 0 ? 0 : focusIslands.length - 1]
      if (first) focusIsland(first.island)
      return
    }
    const position = focusIslands.findIndex(island => island.island === activeIsland)
    const next = focusIslands[(position + delta + focusIslands.length) % focusIslands.length]
    if (next) focusIsland(next.island)
  }

  const handleSeatClick = (event: ReactMouseEvent<HTMLButtonElement>, actor: WorldActor) => {
    if (event.detail > 1) return
    const active = actor.id === focusedIdRef.current
    if (active) {
      onFocusRef.current(null)
      return
    }
    onFocusRef.current(actor.id)
    greet(actor.id)
  }

  const handleSeatDoubleClick = (actor: WorldActor) => {
    onFocusRef.current(actor.id)
    onChatActorRef.current?.(actor)
  }

  const background = theme === 'orbit' ? 'orbit' : worldId === 'honeywood' ? 'honeywood' : 'meadow'
  const secretIsland = visibleIslands[0] ?? islands[0]
  const secretPoint = background === 'orbit'
    ? { x: CANVAS_WIDTH * 0.82, y: CANVAS_HEIGHT * 0.14 }
    : secretIsland
      ? islandGroundPoint(secretIsland, background === 'honeywood' ? 13 : 7, 0.4)
      : { x: CANVAS_WIDTH * 0.5, y: CANVAS_HEIGHT * 0.2 }
  const density = activeIsland !== null || visibleIslands.length <= 1 ? 'single' : 'multi'
  const nearbyActor = nearbyId ? actorById.get(nearbyId) : undefined

  return (
    <div
      ref={stageRef}
      className="pm-world-stage"
      data-world-backdrop={background}
      data-night={night || undefined}
      data-skin={customization.skin}
      data-walk={walkMode}
      data-paused={paused || undefined}
      data-gentle={gentle || undefined}
      data-reduced={reduced || undefined}
      data-celebrate={celebrate || undefined}
      tabIndex={0}
      role="application"
      aria-label="Connected agent islands"
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={event => finishPointer(event, false)}
      onPointerCancel={event => finishPointer(event, true)}
      onDoubleClick={event => {
        const target = event.target as HTMLElement | null
        if (target?.closest('button, a, .pm-world-focusbar, .pm-world-minimap, .pm-world-talk-prompt')) return
        fitAll()
      }}
    >
      <div className="pm-world-clouds" aria-hidden="true" />
      {night && background !== 'orbit' && (
        <div className="pm-world-night" aria-hidden="true">
          <span className="pm-world-moon" />
          <span className="pm-world-stars" />
        </div>
      )}
      <div
        ref={canvasRef}
        className="pm-archipelago-canvas"
        style={{ width: CANVAS_WIDTH, height: CANVAS_HEIGHT }}
      >
        <svg className="pm-bridges" viewBox={`0 0 ${CANVAS_WIDTH} ${CANVAS_HEIGHT}`} aria-hidden="true">
          {edges.map(edge => (
            <g key={edge.key}>
              <path d={edge.d} className="pm-bridge-shadow" />
              <path d={edge.d} className="pm-bridge-deck" />
              <path d={edge.d} className="pm-bridge-planks" />
            </g>
          ))}
        </svg>
        <WaterLife islands={islands} backdrop={background} paused={paused} reduced={reduced} gentle={gentle} night={night} />
        {visibleIslands.map(island => {
          const visibleIdsOnIsland = island.ids.filter(id =>
            id && (!visibleIds || visibleIds.has(id)) && actorById.has(id)) as string[]
          const names = island.ids.map(id => {
            const actor = id ? actorById.get(id) : undefined
            return actor?.name ?? ''
          })
          const labels = seatLabels(names)
          const selectedHere = island.ids.some(id => id === focusedId)
          const info = islandInfo.get(island.island)
          const mirrored = island.island % 2 === 1
          const scale = [1, 1.025, 0.985, 1.035, 1.015, 0.995][island.island % 6] ?? 1
          const style = {
            left: island.point.x,
            top: island.point.y,
            width: island.width,
            '--island-rotation': `${(island.island % 3 - 1) * 1.4}deg`,
            '--island-flip': mirrored ? -1 : 1,
            '--island-scale': scale,
          } as CSSProperties
          const islandDensity = density === 'single' && (activeIsland === null || activeIsland === island.island) ? 'single' : 'multi'
          const islandImage = theme === 'orbit'
            ? orbitIslands[island.island % orbitIslands.length] ?? orbit
            : meadowIslands[island.island % meadowIslands.length] ?? meadow
          const dimmed = activeIsland !== null && activeIsland !== island.island
          const showLandmarks = islandDensity === 'single' && !walkMode
          const landmarkLeft = (value: number) => `${mirrored ? 100 - value : value}%`
          const place = (key: string, meadowLabel: string, orbitLabel: string, icon: typeof BookOpen,
            to: string, x: number, y: number) => ({
            key,
            label: background === 'orbit' ? orbitLabel : meadowLabel,
            icon,
            to,
            left: landmarkLeft(x),
            top: `${y}%`,
          })
          const landmarks = [
            place('library', 'Library', 'Data archive', BookOpen, '/library', 15, 31),
            place('chats', 'Post office', 'Communications array', MessagesSquare, '/chats', 51, 6),
            place('tasks', 'Notice board', 'Mission control', ListChecks, '/tasks', 86, 30),
            place('teams', 'Town hall', 'Command center', Users, '/teams', 84, 69),
            place('activity', 'Observatory', 'Orbital scanner', Activity, '/activity', 50, 91),
            place('boutique', 'Boutique', 'Fabrication bay', Wand2, '/world?customize=1', 15, 68),
          ]
          return (
            <section
              key={island.island}
              className="pm-island-node"
              style={style}
              data-density={islandDensity}
              data-dimmed={dimmed || undefined}
              data-selected={selectedHere ? 'true' : undefined}
              data-mirrored={mirrored ? 'true' : undefined}
              data-variant={island.island % 6}
              aria-label={`Island ${island.island + 1}${info?.label ? `, ${info.label}` : ''}${visibleIdsOnIsland.length ? `, ${visibleIdsOnIsland.length} agents` : ''}`}
            >
              <button
                type="button"
                className="pm-island-art"
                aria-label={activeIsland === island.island && islands.length > 1
                  ? `Show all islands from island ${island.island + 1}`
                  : `Focus island ${island.island + 1}`}
                onClick={() => {
                  if (activeIsland === island.island && islands.length > 1) fitAll()
                  else focusIsland(island.island)
                }}
                onDoubleClick={event => event.stopPropagation()}
              >
                <img src={islandImage} alt="" draggable={false} className="pm-island-image" />
                {customization.objects.includes('lanterns') && (
                  <span className="pm-island-objects pm-island-lanterns" aria-hidden="true">
                    <i /><i /><i /><i />
                  </span>
                )}
                {customization.objects.includes('flowers') && (
                  <span className="pm-island-objects pm-island-flowers" aria-hidden="true">
                    <i /><i /><i /><i /><i />
                  </span>
                )}
                {customization.objects.includes('banners') && (
                  <span className="pm-island-objects pm-island-banners" aria-hidden="true"><i /></span>
                )}
              </button>
              {showLandmarks && (
                <div className="pm-island-landmarks">
                  {landmarks.map(place => (
                    <button
                      key={place.key}
                      type="button"
                      className="pm-island-landmark"
                      style={{ left: place.left, top: place.top }}
                      aria-label={`Open ${place.label} from island ${island.island + 1}`}
                      title={`Open ${place.label}`}
                      onClick={() => navigate(place.to)}
                    >
                      <place.icon size={13} aria-hidden="true" />
                      <span>{place.label}</span>
                    </button>
                  ))}
                </div>
              )}
              {islandDensity === 'single' && info && focusIslands.length <= 1 && !focusedId && !walkMode && !hideIslandPlate && (
                <div className="pm-island-plate" aria-hidden="true">
                  <strong>{info.teamLabel ?? `Island ${island.island + 1}`}</strong>
                  <small>
                    {visibleIds && visibleIdsOnIsland.length !== info.members.length
                      ? `${visibleIdsOnIsland.length} of ${info.members.length} agents`
                      : `${info.members.length} ${info.members.length === 1 ? 'agent' : 'agents'}`}
                    {' · '}{info.working} working
                  </small>
                </div>
              )}
              <div className="pm-island-seats">
                {island.ids.map((id, slot) => {
                  const actor = id ? actorById.get(id) : undefined
                  if (!actor || (visibleIds && !visibleIds.has(actor.id))) return null
                  const active = actor.id === focusedId
                  const mood = moodFor(actor, celebrate)
                  const speechForAgent = speech?.agentId === actor.id ? speech : null
                  const nearby = nearbyId === actor.id
                  const riveSeat = focusedId === actor.id && islandDensity === 'single' && !walkMode
                  const shieldValue = vitalityKind === 'orbit' ? (shields[actor.id] ?? 100) : undefined
                  const seatStyle = shieldValue !== undefined
                    ? ({ '--shield': `${shieldValue}` } as CSSProperties)
                    : undefined
                  return (
                    <button
                      key={actor.id}
                      type="button"
                      className="pm-island-seat"
                      data-agent-id={actor.id}
                      data-seat={slot}
                      data-state={actor.ownerState ? 'held' : actor.state}
                      data-mood={mood}
                      data-nearby={nearby || undefined}
                      data-speaking={speechForAgent ? 'true' : undefined}
                      data-dance={actor.state === 'working' && !actor.ownerState ? customization.dance : undefined}
                      style={seatStyle}
                      aria-pressed={active}
                      aria-label={`${actor.name}${actor.teamName ? ` · ${actor.teamName}` : ''} · ${actorLabel(actor)}${shieldValue !== undefined ? ` · shield ${shieldValue}%` : ''}`}
                      title={`${actor.name} · ${actorLabel(actor)}${shieldValue !== undefined ? ` · Shield ${shieldValue}%` : ''} · Double-click to chat`}
                      onClick={event => handleSeatClick(event, actor)}
                      onDoubleClick={() => handleSeatDoubleClick(actor)}
                    >
                      {speechForAgent && (
                        <span key={speechForAgent.key} className="pm-agent-speech" role="status">{speechForAgent.text}</span>
                      )}
                      {!speechForAgent && mood !== 'available' && (
                        <span className="pm-agent-emote" data-mood={mood} aria-hidden="true">
                          {mood === 'working'
                            ? <span className="pm-emote-dots"><i /><i /><i /></span>
                            : mood === 'waiting' ? '?'
                              : mood === 'worried' ? '!' : '✦'}
                        </span>
                      )}
                      <span className="pm-island-seat-label">
                        <i data-state={actor.ownerState ? 'held' : actor.state} />
                        <bdi>{labels[slot] || actor.name}</bdi>
                      </span>
                      <span className="pm-island-portrait">
                        {riveSeat
                          ? <AgentPortrait agentId={actor.id} working={actor.state === 'working' && !actor.ownerState} stale={false} />
                          : <PortraitIcon agentId={actor.id} />}
                      </span>
                      {shieldValue !== undefined && (
                        <span className="pm-agent-shield" data-low={shieldValue <= 25 || undefined} aria-hidden="true">
                          <Shield size={11} />{shieldValue}
                        </span>
                      )}
                    </button>
                  )
                })}
              </div>
              {islandDensity === 'multi' && (
                <span className="pm-island-number" aria-hidden="true">{island.island + 1}</span>
              )}
            </section>
          )
        })}
        <Critters
          kind={vitalityKind}
          islands={islands}
          seats={seats}
          actors={actors}
          asks={asks}
          bunnies={bunnies}
          paused={paused}
          gentle={gentle}
          reduced={reduced}
          celebrate={celebrate}
          answered={answered}
          onAsk={onAsk}
          onBunnyCaught={onBunnyCaught}
          onZap={onZap}
          onOverflow={onAttentionOverflow}
        />
        <button
          type="button"
          className="pm-world-secret"
          data-secret={background}
          style={{ left: secretPoint.x, top: secretPoint.y }}
          aria-label={`Hidden ${background} mini-game`}
          title="Something glimmers here…"
          onClick={event => { event.stopPropagation(); onSecret?.() }}
          onDoubleClick={event => event.stopPropagation()}
        >
          {background === 'orbit' ? <Star size={14} aria-hidden="true" />
            : background === 'honeywood' ? <Hexagon size={14} aria-hidden="true" />
              : <Sparkles size={14} aria-hidden="true" />}
        </button>
        {walkMode && (
          <>
            <span ref={walkTargetRef} className="pm-world-walk-target" aria-hidden="true" />
            <div ref={walkerRef} className="pm-world-walker" data-walking="false" aria-label="Your explorer">
              <div className="pm-world-walker-art"><ExplorerSprite /></div>
              <span className="pm-world-walker-label">You</span>
            </div>
          </>
        )}
      </div>
      {focusIslands.length > 1 && (
        <div className="pm-world-focusbar" aria-label="Island navigation">
          <button type="button" className="pm-focus-arrow" aria-label="Previous island" onClick={() => stepIsland(-1)}>‹</button>
          <select
            className="pm-focus-select"
            aria-label="View island"
            value={focusValue}
            onChange={event => {
              if (event.target.value === 'all') fitAll()
              else focusIsland(Number(event.target.value))
            }}
          >
            <option value="all">{visibleIds ? 'All matching' : 'All islands'} · {visibleAgentsOnIslands} {visibleAgentsOnIslands === 1 ? 'agent' : 'agents'}</option>
            {focusIslands.map(island => {
              const info = islandInfo.get(island.island)
              return (
                <option key={island.island} value={island.island}>
                  Island {island.island + 1}{info?.label ? ` · ${info.label}` : ''} · {info?.working ?? 0}/{info?.members.length ?? 0} working
                </option>
              )
            })}
          </select>
          <button type="button" className="pm-focus-arrow" aria-label="Next island" onClick={() => stepIsland(1)}>›</button>
        </div>
      )}
      {islands.length > 0 && (
        <div
          ref={minimapRef}
          className="pm-world-minimap"
          aria-hidden="true"
          onPointerDown={onMinimapDown}
          onPointerMove={onMinimapMove}
          onPointerUp={onMinimapUp}
          onPointerCancel={onMinimapUp}
          onDoubleClick={event => event.stopPropagation()}
        >
          <svg viewBox={`0 0 ${CANVAS_WIDTH} ${CANVAS_HEIGHT}`} preserveAspectRatio="none">
            {allEdges.map(edge => <path key={edge.key} d={edge.d} className="pm-minimap-bridge" />)}
            {islands.map(island => {
              const hidden = Boolean(visibleIds && !island.ids.some(id => id && visibleIds.has(id) && actorById.has(id)))
              return (
                <g key={island.island} data-hidden={hidden || undefined}>
                  <ellipse
                    cx={island.point.x}
                    cy={island.point.y}
                    rx={island.width * 0.42}
                    ry={island.width * 0.28}
                    className="pm-minimap-island"
                    data-selected={activeIsland === island.island || undefined}
                  />
                  <text x={island.point.x} y={island.point.y + 6} textAnchor="middle" className="pm-minimap-number">
                    {island.island + 1}
                  </text>
                </g>
              )
            })}
            <rect ref={minimapViewRef} className="pm-minimap-viewport" />
            {walkMode && <circle ref={minimapWalkerRef} r="13" className="pm-minimap-walker" />}
          </svg>
        </div>
      )}
      {walkMode && nearbyActor && !focusedId && (
        <div className="pm-world-talk-prompt" role="status">
          <span className="pm-world-talk-portrait"><PortraitIcon agentId={nearbyActor.id} /></span>
          <span className="pm-world-talk-copy">
            <strong>{nearbyActor.name}</strong>
            <small>{actorLabel(nearbyActor)}</small>
          </span>
          <button type="button" className="pm-worlds-button" onClick={() => handleTalk(nearbyActor)}>Talk</button>
          <kbd>E</kbd>
        </div>
      )}
    </div>
  )
})
