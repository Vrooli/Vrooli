import { act, renderHook } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { browserChoice } from './browserChoice'

const key = 'test-landscape'
afterEach(() => {
  vi.restoreAllMocks()
  localStorage.removeItem(key)
})

it('shares display choices across views and reacts to a storage reset in another tab', () => {
  const choice = browserChoice(key, ['meadow','orbit'] as const, 'meadow')
  localStorage.setItem(key,'invalid')
  const view = renderHook(choice.useChoice)
  expect(view.result.current).toBe('meadow')
  act(() => { expect(choice.set('orbit')).toBe(true) })
  expect(view.result.current).toBe('orbit')
  expect(renderHook(choice.useChoice).result.current).toBe('orbit')
  localStorage.removeItem(key)
  act(() => { window.dispatchEvent(new StorageEvent('storage',{ key:null })) })
  expect(view.result.current).toBe('meadow')
})

it('keeps a temporary choice when storage writes are denied', () => {
  const choice = browserChoice(key, ['on','off'] as const, 'on')
  const view = renderHook(choice.useChoice)
  vi.spyOn(localStorage,'setItem').mockImplementation(() => { throw new Error('disabled') })
  act(() => { expect(choice.set('off')).toBe(false) })
  expect(view.result.current).toBe('off')
  expect(renderHook(choice.useChoice).result.current).toBe('off')
})
