import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { WorldActor } from './types'
import type { WorldTheme } from '../worldTheme'

/**
 * Playful vitality for the living world.
 *
 * Requests waiting in Attention become foxes (meadow worlds) or visitors
 * (Starfall Station). Answers observed while the world is open restore
 * bunnies or shields. This is decorative only: it never implies work status,
 * never blocks free use and never calls the notification or billing owner.
 */

export interface WorldAsk {
  id: string
  sender?: string
  question?: string
  title?: string
  bigPicture?: string
  source?: string
  state?: string
}

export type VitalityKind = 'meadow' | 'orbit'

export interface VitalityState {
  bunnies: number
  answered: number
  shields: Record<string, number>
}

export const BUNNY_START = 6
export const BUNNY_MIN = 2
export const BUNNY_MAX = 12
export const BUNNY_RESTORE = 2
export const SHIELD_START = 100
export const SHIELD_FLOOR = 10
export const SHIELD_ZAP = 5
export const SHIELD_RESTORE = 30

const STORAGE_KEY = 'prompt-manager.world-vitality.v1'

export function kindForWorld(world: WorldTheme): VitalityKind {
  return world === 'orbit' ? 'orbit' : 'meadow'
}

export function defaultVitality(): VitalityState {
  return { bunnies: BUNNY_START, answered: 0, shields: {} }
}

function clampBunnies(count: number) {
  return Math.min(BUNNY_MAX, Math.max(BUNNY_MIN, Math.round(count)))
}

export function applyAnswer(state: VitalityState, kind: VitalityKind, actorIds: readonly string[], count = 1): VitalityState {
  if (count <= 0) return state
  if (kind === 'meadow') {
    return {
      ...state,
      bunnies: clampBunnies(state.bunnies + BUNNY_RESTORE * count),
      answered: state.answered + count,
    }
  }
  const shields = { ...state.shields }
  for (const id of actorIds) {
    shields[id] = Math.min(SHIELD_START, (shields[id] ?? SHIELD_START) + SHIELD_RESTORE * count)
  }
  return { ...state, shields, answered: state.answered + count }
}

export function applyBunnyCaught(state: VitalityState): VitalityState {
  if (state.bunnies <= BUNNY_MIN) return state
  return { ...state, bunnies: state.bunnies - 1 }
}

export function applyZap(state: VitalityState, actorId: string): { state: VitalityState; shield: number } {
  const current = state.shields[actorId] ?? SHIELD_START
  const shield = Math.max(SHIELD_FLOOR, current - SHIELD_ZAP)
  if (shield === current) return { state, shield }
  return { state: { ...state, shields: { ...state.shields, [actorId]: shield } }, shield }
}

function normalizeState(value: unknown): VitalityState | undefined {
  if (!value || typeof value !== 'object') return undefined
  const record = value as Record<string, unknown>
  const bunnies = typeof record.bunnies === 'number' && Number.isFinite(record.bunnies)
    ? clampBunnies(record.bunnies) : BUNNY_START
  const answered = typeof record.answered === 'number' && Number.isFinite(record.answered)
    ? Math.max(0, Math.round(record.answered)) : 0
  const shields: Record<string, number> = {}
  if (record.shields && typeof record.shields === 'object') {
    for (const [id, raw] of Object.entries(record.shields as Record<string, unknown>)) {
      if (typeof raw !== 'number' || !Number.isFinite(raw)) continue
      shields[id] = Math.min(SHIELD_START, Math.max(SHIELD_FLOOR, Math.round(raw)))
    }
  }
  return { bunnies, answered, shields }
}

type Vault = Partial<Record<VitalityKind, VitalityState>>

function readVault(): Vault {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return {}
    const parsed = JSON.parse(raw) as Record<string, unknown>
    return {
      meadow: normalizeState(parsed.meadow),
      orbit: normalizeState(parsed.orbit),
    }
  } catch {
    return {}
  }
}

function writeVault(vault: Vault) {
  try { localStorage.setItem(STORAGE_KEY, JSON.stringify(vault)) } catch { /* Session memory still works. */ }
}

function normalizeName(value: string) {
  return value.toLowerCase().replace(/[^a-z0-9]+/g, ' ').trim()
}

/** Match an Attention sender to the roster; unmatched senders stay global. */
export function matchAskActor<T extends Pick<WorldActor, 'id' | 'name' | 'teamName'>>(
  ask: Pick<WorldAsk, 'sender' | 'source'>,
  actors: readonly T[],
): T | undefined {
  const sender = normalizeName(ask.sender ?? ask.source ?? '')
  if (!sender) return undefined
  const exact = actors.find(actor => normalizeName(actor.name) === sender)
  if (exact) return exact
  const byName = actors.find(actor => {
    const name = normalizeName(actor.name)
    return name.length >= 2 && (sender.includes(name) || name.includes(sender))
  })
  if (byName) return byName
  return actors.find(actor => {
    const team = normalizeName(actor.teamName ?? '')
    return team.length >= 2 && (sender === team || sender.includes(team))
  })
}

export function useWorldVitality({
  asks,
  world,
  actors,
}: {
  asks: readonly WorldAsk[] | undefined
  world: WorldTheme
  actors: readonly WorldActor[]
}) {
  const kind = kindForWorld(world)
  const [vault, setVault] = useState<Vault>(() => readVault())
  const [celebrate, setCelebrate] = useState(false)
  const celebrateTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const known = useRef<{ kind: VitalityKind; ids: Set<string> } | null>(null)
  const actorIds = useMemo(() => actors.map(actor => actor.id), [actors])
  const actorKey = actorIds.join('\u0000')
  const state = vault[kind] ?? defaultVitality()

  useEffect(() => () => {
    if (celebrateTimer.current) clearTimeout(celebrateTimer.current)
  }, [])

  useEffect(() => {
    if (!asks) return
    const ids = new Set(asks.map(ask => ask.id))
    const previous = known.current
    if (!previous || previous.kind !== kind) {
      known.current = { kind, ids }
      return
    }
    const removed = [...previous.ids].filter(id => !ids.has(id))
    known.current = { kind, ids }
    if (!removed.length) return
    setVault(current => {
      const base = current[kind] ?? defaultVitality()
      const nextState = applyAnswer(base, kind, actorIds, removed.length)
      const next: Vault = { ...current, [kind]: nextState }
      writeVault(next)
      return next
    })
    setCelebrate(true)
    if (celebrateTimer.current) clearTimeout(celebrateTimer.current)
    celebrateTimer.current = setTimeout(() => setCelebrate(false), 4600)
  }, [asks, kind, actorIds, actorKey])

  const bunnyCaught = useCallback(() => {
    setVault(current => {
      const base = current[kind] ?? defaultVitality()
      const nextState = applyBunnyCaught(base)
      if (nextState === base) return current
      const next: Vault = { ...current, [kind]: nextState }
      writeVault(next)
      return next
    })
  }, [kind])

  const zap = useCallback((actorId: string) => {
    setVault(current => {
      const base = current[kind] ?? defaultVitality()
      const result = applyZap(base, actorId)
      if (result.state === base) return current
      const next: Vault = { ...current, [kind]: result.state }
      writeVault(next)
      return next
    })
  }, [kind])

  const getShield = useCallback((actorId: string) => state.shields[actorId] ?? SHIELD_START, [state.shields])
  const averageShield = useMemo(() => {
    if (!actorIds.length) return SHIELD_START
    const total = actorIds.reduce((sum, id) => sum + (state.shields[id] ?? SHIELD_START), 0)
    return Math.floor(total / actorIds.length)
  }, [actorIds, state.shields])

  return {
    kind,
    bunnies: state.bunnies,
    answered: state.answered,
    shields: state.shields,
    getShield,
    averageShield,
    celebrate,
    bunnyCaught,
    zap,
  }
}
