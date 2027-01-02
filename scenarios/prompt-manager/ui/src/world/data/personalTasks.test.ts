import { describe, expect, it } from 'vitest'
import type { LocalProfile } from '@/components/account/localProfile'
import { addPersonalTask, personalTasksChangeEvent, readPersonalTasks, writePersonalTasks } from './personalTasks'

function profileWithMap(map = new Map<string, string>()): LocalProfile {
  return {
    kind: 'device',
    scope: 'a'.repeat(64),
    expiresAt: 0,
    storage: {
      getItem: key => map.get(key) ?? null,
      setItem: (key, value) => { map.set(key, value) },
      removeItem: key => { map.delete(key) },
    },
  }
}

describe('personal tasks', () => {
  it('reads, adds and filters malformed local records', () => {
    const profile = profileWithMap()
    const task = addPersonalTask(profile, {
      title: '  Follow up with Pip  ',
      origin: 'Pip · Research',
      href: '/chats?agent=pip',
      agentId: 'pip',
    })
    expect(task.title).toBe('Follow up with Pip')
    expect(task.origin).toBe('Pip · Research')
    expect(task.href).toBe('/chats?agent=pip')
    expect(readPersonalTasks(profile)).toEqual([task])
  })

  it('rejects external-looking links and temporary profiles', () => {
    const map = new Map<string, string>()
    map.set('personal-tasks-v1', JSON.stringify([
      { id: 'ok', title: 'Keep me', done: false, createdAt: '2026-01-01T00:00:00Z', href: '/tasks' },
      { id: 'bad', title: 'Drop link', done: false, createdAt: '2026-01-01T00:00:00Z', href: 'https://example.com' },
      { id: 'missing', done: false },
    ]))
    const profile = profileWithMap(map)
    const tasks = readPersonalTasks(profile)
    expect(tasks.map(item => item.id)).toEqual(['ok', 'bad'])
    expect(tasks[1]?.href).toBeUndefined()
    const temporary: LocalProfile = { ...profile, temporary: true }
    expect(() => addPersonalTask(temporary, { title: 'No storage' })).toThrow(/storage/i)
  })

  it('keeps outcome and acceptance fields coherent and drops stale blockers', () => {
    const map = new Map<string, string>()
    map.set('personal-tasks-v1', JSON.stringify([
      {
        id: 'done', title: 'Ship note', done: true, createdAt: '2026-01-01T00:00:00Z',
        outcome: '  Sent the report  ', acceptedAt: '2026-01-02T00:00:00Z', blocked: true, blocker: 'stale',
      },
      {
        id: 'blocked', title: 'Waiting', done: false, createdAt: '2026-01-01T00:00:00Z',
        blocked: true, blocker: '  Needs review  ', acceptedAt: 'not-a-date',
      },
    ]))
    const tasks = readPersonalTasks(profileWithMap(map))
    expect(tasks[0]).toMatchObject({
      done: true, outcome: 'Sent the report', acceptedAt: '2026-01-02T00:00:00Z',
    })
    expect(tasks[0]?.blocked).toBeUndefined()
    expect(tasks[0]?.blocker).toBeUndefined()
    expect(tasks[1]).toMatchObject({ done: false, blocked: true, blocker: 'Needs review' })
    expect(tasks[1]?.acceptedAt).toBeUndefined()
  })

  it('notifies listeners and rejects empty titles', () => {
    const profile = profileWithMap()
    let changes = 0
    const listener = () => { changes++ }
    window.addEventListener(personalTasksChangeEvent(), listener)
    try {
      expect(() => addPersonalTask(profile, { title: '   ' })).toThrow(/title/i)
      writePersonalTasks(profile, [])
      expect(changes).toBe(1)
    } finally {
      window.removeEventListener(personalTasksChangeEvent(), listener)
    }
  })
})
