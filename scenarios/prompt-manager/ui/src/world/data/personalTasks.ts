import type { LocalProfile } from '@/components/account/localProfile'

export interface PersonalTask {
  id: string
  title: string
  done: boolean
  createdAt: string
  /** Where the task came from, for example a conversation or an agent card. */
  origin?: string
  /** A local in-app destination the task points back to. */
  href?: string
  agentId?: string
  /** A blocked task is still open; blocker says why. */
  blocked?: boolean
  blocker?: string
  /** Evidence or result recorded when completing the task. */
  outcome?: string
  /** Set when the operator accepts a completed result. */
  acceptedAt?: string
  updatedAt?: string
}

function cleanText(value: unknown, limit: number): string | undefined {
  return typeof value === 'string' && value.trim() ? value.trim().slice(0, limit) : undefined
}

function cleanTimestamp(value: unknown): string | undefined {
  return typeof value === 'string' && Number.isFinite(Date.parse(value)) ? value : undefined
}

const KEY = 'personal-tasks-v1'
const CHANGE_EVENT = 'prompt-manager:personal-tasks'

function normalize(value: unknown): PersonalTask | null {
  if (!value || typeof value !== 'object') return null
  const item = value as Partial<PersonalTask>
  if (typeof item.id !== 'string' || typeof item.title !== 'string' || typeof item.createdAt !== 'string') return null
  if (!item.title.trim()) return null
  const done = Boolean(item.done)
  const acceptedAt = done ? cleanTimestamp(item.acceptedAt) : undefined
  const blocker = !done ? cleanText(item.blocker, 300) : undefined
  return {
    id: item.id,
    title: item.title.slice(0, 200),
    done,
    createdAt: item.createdAt,
    ...(typeof item.origin === 'string' && item.origin.trim() ? { origin: item.origin.trim().slice(0, 80) } : {}),
    ...(typeof item.href === 'string' && /^\/(?!\/)/.test(item.href) ? { href: item.href.slice(0, 512) } : {}),
    ...(typeof item.agentId === 'string' ? { agentId: item.agentId.slice(0, 256) } : {}),
    ...(!done && item.blocked ? { blocked: true } : {}),
    ...(blocker ? { blocker } : {}),
    ...(done && cleanText(item.outcome, 500) ? { outcome: cleanText(item.outcome, 500) } : {}),
    ...(acceptedAt ? { acceptedAt } : {}),
    ...(cleanTimestamp(item.updatedAt) ? { updatedAt: cleanTimestamp(item.updatedAt) } : {}),
  }
}

export function readPersonalTasks(profile: LocalProfile): PersonalTask[] {
  try {
    const raw = profile.storage.getItem(KEY)
    if (!raw) return []
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed.map(normalize).filter((item): item is PersonalTask => Boolean(item))
  } catch {
    return []
  }
}

export function writePersonalTasks(profile: LocalProfile, tasks: PersonalTask[]) {
  profile.storage.setItem(KEY, JSON.stringify(tasks))
  try { window.dispatchEvent(new Event(CHANGE_EVENT)) } catch { /* Storage-only environments have no window. */ }
}

export function makePersonalTask(input: {
  title: string
  origin?: string
  href?: string
  agentId?: string
}): PersonalTask {
  return {
    id: typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID()
      : `task-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    title: input.title.trim().slice(0, 200),
    done: false,
    createdAt: new Date().toISOString(),
    ...(input.origin ? { origin: input.origin.slice(0, 80) } : {}),
    ...(input.href ? { href: input.href.slice(0, 512) } : {}),
    ...(input.agentId ? { agentId: input.agentId.slice(0, 256) } : {}),
  }
}

/** Add a task to the current profile's personal inbox. */
export function addPersonalTask(profile: LocalProfile, input: {
  title: string
  origin?: string
  href?: string
  agentId?: string
}): PersonalTask {
  const title = input.title.trim()
  if (!title) throw new Error('A task needs a title.')
  if (profile.temporary) throw new Error('Browser storage is unavailable on this profile.')
  const task = makePersonalTask({ ...input, title })
  writePersonalTasks(profile, [...readPersonalTasks(profile), task])
  return task
}

export function personalTasksChangeEvent() {
  return CHANGE_EVENT
}
