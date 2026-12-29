import type { SessionStorage } from '@/components/chat/conversationSession'

const KEY = 'library.skill-pins.v1'
const MAX_PINS = 500

/** Read bounded local skill pins. Malformed records are ignored. */
export function readSkillPins(storage: Pick<SessionStorage, 'getItem'>): string[] {
  try {
    const raw = storage.getItem(KEY)
    if (!raw) return []
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    const pins = parsed
      .filter((value): value is string => typeof value === 'string' && value.trim().length > 0)
      .map(value => value.trim().slice(0, 512))
    return [...new Set(pins)].slice(0, MAX_PINS)
  } catch {
    return []
  }
}

/** Persist local skill pins. Temporary or unavailable storage remains usable in memory. */
export function writeSkillPins(storage: Pick<SessionStorage, 'setItem'>, pins: readonly string[]) {
  const unique = [...new Set(pins.filter(pin => pin.trim()).map(pin => pin.trim().slice(0, 512)))].slice(0, MAX_PINS)
  storage.setItem(KEY, JSON.stringify(unique))
}
