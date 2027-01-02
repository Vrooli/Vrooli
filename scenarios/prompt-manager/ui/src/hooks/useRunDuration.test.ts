import { act, renderHook } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { useRunDuration } from './useRunDuration'

afterEach(() => { vi.useRealTimers() })

it('ticks once per second and stops when the run ends or unmounts', () => {
  vi.useFakeTimers()
  const run = { id: 'a', taskId: 'task', startedAt: new Date().toISOString(), status: 'running' }
  const { result, rerender, unmount } = renderHook(useRunDuration, { initialProps: run })
  expect(vi.getTimerCount()).toBe(1)
  act(() => { vi.advanceTimersByTime(2000) })
  expect(result.current).toBe('2s')
  rerender({ ...run, status: 'completed' })
  expect(result.current).toBeNull()
  expect(vi.getTimerCount()).toBe(0)
  rerender(run)
  unmount()
  expect(vi.getTimerCount()).toBe(0)
})
