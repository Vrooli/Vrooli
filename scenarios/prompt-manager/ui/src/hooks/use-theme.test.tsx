import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { ThemeProvider, useTheme } from './use-theme'
import { WorldThemeProvider } from '@/worlds/worldTheme'

function wrapper({ children }: { children: ReactNode }) {
  return <WorldThemeProvider><ThemeProvider>{children}</ThemeProvider></WorldThemeProvider>
}

afterEach(() => {
  vi.useRealTimers()
  localStorage.clear()
  document.documentElement.className = ''
})

describe('world-aware appearance', () => {
  it('forces space worlds dark even when the stored preference is light', () => {
    localStorage.setItem('theme', 'light')
    localStorage.setItem('prompt-manager.landscape', 'orbit')
    const { result } = renderHook(() => useTheme(), { wrapper })
    expect(result.current.appearanceLocked).toBe(true)
    expect(result.current.resolvedTheme).toBe('dark')
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(document.documentElement.classList.contains('light')).toBe(false)
  })

  it('uses sunset mode with a local fallback when no location is shared', () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date(2026, 5, 21, 22, 0, 0))
    localStorage.setItem('theme', 'sunset')
    localStorage.setItem('prompt-manager.landscape', 'meadow')
    const { result } = renderHook(() => useTheme(), { wrapper })
    expect(result.current.appearanceLocked).toBe(false)
    expect(result.current.sunsetWindow.source).toBe('local-clock')
    expect(result.current.sunsetWindow.isNight).toBe(true)
    expect(result.current.resolvedTheme).toBe('dark')
    act(() => result.current.setTheme('light'))
    expect(result.current.resolvedTheme).toBe('light')
  })
})
