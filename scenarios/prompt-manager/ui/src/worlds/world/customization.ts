import { useSyncExternalStore } from 'react'

export type SkinId = 'natural' | 'sunbeam' | 'rose' | 'midnight'
export type DanceId = 'none' | 'bounce' | 'wave' | 'twirl'
export type ObjectId = 'lanterns' | 'flowers' | 'banners'

export interface WorldCustomization {
  skin: SkinId
  dance: DanceId
  objects: ObjectId[]
}

export const skins: ReadonlyArray<{ id: SkinId; name: string; description: string; included: boolean; swatch: string }> = [
  { id: 'natural', name: 'Natural', description: 'The world’s original colors', included: true, swatch: '#8ed1c2' },
  { id: 'sunbeam', name: 'Sunbeam', description: 'Warm golden light', included: true, swatch: '#ffcc56' },
  { id: 'rose', name: 'Rosewood', description: 'Soft blossom accents', included: true, swatch: '#f2a7b8' },
  { id: 'midnight', name: 'Midnight', description: 'Cool twilight tones', included: false, swatch: '#4c5687' },
]

export const dances: ReadonlyArray<{ id: DanceId; name: string; description: string; included: boolean }> = [
  { id: 'none', name: 'Calm', description: 'No extra movement', included: true },
  { id: 'bounce', name: 'Little bounce', description: 'A subtle working bounce', included: true },
  { id: 'wave', name: 'Wave', description: 'Gentle side-to-side sway', included: true },
  { id: 'twirl', name: 'Celebration twirl', description: 'A small spin for completed work', included: false },
]

export const objects: ReadonlyArray<{ id: ObjectId; name: string; description: string; included: boolean }> = [
  { id: 'lanterns', name: 'Lanterns', description: 'Warm lights along the paths', included: true },
  { id: 'flowers', name: 'Wildflowers', description: 'Small blossoms near the trees', included: true },
  { id: 'banners', name: 'Banners', description: 'Team flags by the buildings', included: true },
]

const KEY = 'prompt-manager.world-customization.v1'
const DEFAULT: WorldCustomization = { skin: 'natural', dance: 'none', objects: ['lanterns'] }

function isSkin(value: unknown): value is SkinId {
  return typeof value === 'string' && skins.some(item => item.id === value)
}
function isDance(value: unknown): value is DanceId {
  return typeof value === 'string' && dances.some(item => item.id === value)
}
function isObject(value: unknown): value is ObjectId {
  return typeof value === 'string' && objects.some(item => item.id === value)
}

function normalize(value: unknown): WorldCustomization {
  if (!value || typeof value !== 'object') return DEFAULT
  const record = value as Record<string, unknown>
  return {
    skin: isSkin(record.skin) ? record.skin : DEFAULT.skin,
    dance: isDance(record.dance) ? record.dance : DEFAULT.dance,
    objects: Array.isArray(record.objects) ? record.objects.filter(isObject) : DEFAULT.objects,
  }
}

let memory: WorldCustomization | undefined
let cached: WorldCustomization | undefined

function read(): WorldCustomization {
  if (memory) return memory
  try {
    const raw = localStorage.getItem(KEY)
    const next = normalize(raw ? JSON.parse(raw) : null)
    if (!cached || cached.skin !== next.skin || cached.dance !== next.dance || cached.objects.join(',') !== next.objects.join(',')) {
      cached = next
    }
    return cached
  } catch {
    if (!cached) cached = DEFAULT
    return cached
  }
}

const listeners = new Set<() => void>()
function notify() {
  for (const listener of listeners) listener()
}
function subscribe(listener: () => void) {
  listeners.add(listener)
  const sync = (event: StorageEvent) => {
    if (event.key === null || event.key === KEY) {
      memory = undefined
      cached = undefined
      listener()
    }
  }
  window.addEventListener('storage', sync)
  return () => {
    listeners.delete(listener)
    window.removeEventListener('storage', sync)
  }
}

export function useWorldCustomization() {
  const customization = useSyncExternalStore(subscribe, read, () => DEFAULT)
  const update = (patch: Partial<WorldCustomization>) => {
    const next = normalize({ ...read(), ...patch })
    memory = next
    cached = next
    try {
      localStorage.setItem(KEY, JSON.stringify(next))
    } catch { /* Keep temporary choices while this tab is open. */ }
    notify()
  }
  const reset = () => update(DEFAULT)
  return { customization, update, reset }
}
