/* eslint-disable react-refresh/only-export-components */
import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { Theme } from '@/types'
import { useWorldTheme, worldIsAlwaysDark } from '@/worlds/worldTheme'
import {
  clearSunsetLocation,
  getSunWindow,
  readSunsetLocation,
  writeSunsetLocation,
  type SunWindow,
  type SunsetLocation,
} from '@/worlds/world/sun'

export type SunsetStatus = 'idle' | 'locating' | 'ready' | 'denied' | 'unavailable'

interface ThemeContextType {
  theme: Theme
  resolvedTheme: 'light' | 'dark'
  setTheme: (theme: Theme) => void
  toggleTheme: () => void
  appearanceLocked: boolean
  sunsetLocation: SunsetLocation | null
  sunsetStatus: SunsetStatus
  sunsetWindow: SunWindow
  requestSunsetLocation: () => Promise<boolean>
  forgetSunsetLocation: () => void
}

const ThemeContext = createContext<ThemeContextType | undefined>(undefined)
const validThemes: Theme[] = ['light', 'dark', 'sunset', 'system']
const systemQuery = '(prefers-color-scheme: dark)'

function systemPrefersDark(): boolean {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia(systemQuery).matches
    : false
}

export function ThemeProvider({ children }: { children: React.ReactNode }) {
  const world = useWorldTheme()
  const appearanceLocked = worldIsAlwaysDark(world)
  const [theme, setThemeState] = useState<Theme>(() => {
    if (typeof window !== 'undefined') {
      const stored = localStorage.getItem('theme') as Theme
      if (validThemes.includes(stored)) return stored
    }
    return 'system'
  })
  const [systemDark, setSystemDark] = useState(systemPrefersDark)
  const [now, setNow] = useState(() => Date.now())
  const [sunsetLocation, setSunsetLocation] = useState<SunsetLocation | null>(() => readSunsetLocation())
  const [sunsetStatus, setSunsetStatus] = useState<SunsetStatus>(() =>
    readSunsetLocation() ? 'ready' : 'idle')

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return
    const media = window.matchMedia(systemQuery)
    const handleChange = (event: MediaQueryListEvent) => setSystemDark(event.matches)
    setSystemDark(media.matches)
    media.addEventListener('change', handleChange)
    return () => media.removeEventListener('change', handleChange)
  }, [])

  useEffect(() => {
    if (theme !== 'sunset') return
    const timer = window.setInterval(() => setNow(Date.now()), 60_000)
    const refresh = () => { if (document.visibilityState === 'visible') setNow(Date.now()) }
    document.addEventListener('visibilitychange', refresh)
    window.addEventListener('focus', refresh)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', refresh)
      window.removeEventListener('focus', refresh)
    }
  }, [theme])

  const sunsetWindow = useMemo(() => getSunWindow(new Date(now), sunsetLocation), [now, sunsetLocation])
  const resolvedTheme: 'light' | 'dark' = appearanceLocked
    ? 'dark'
    : theme === 'light' ? 'light'
      : theme === 'dark' ? 'dark'
        : theme === 'sunset' ? (sunsetWindow.isNight ? 'dark' : 'light')
          : systemDark ? 'dark' : 'light'

  useEffect(() => {
    const root = window.document.documentElement
    root.classList.remove('light', 'dark')
    root.classList.add(resolvedTheme)
    root.style.colorScheme = resolvedTheme
    try { localStorage.setItem('theme', theme) } catch { /* Storage can be unavailable. */ }
  }, [resolvedTheme, theme])

  const setTheme = useCallback((next: Theme) => {
    if (!validThemes.includes(next)) return
    setThemeState(next)
  }, [])

  const toggleTheme = useCallback(() => {
    if (appearanceLocked) return
    setThemeState(previous => {
      const index = validThemes.indexOf(previous)
      return validThemes[(index + 1) % validThemes.length] ?? 'system'
    })
  }, [appearanceLocked])

  const requestSunsetLocation = useCallback(async () => {
    const geolocation = (globalThis as { navigator?: { geolocation?: Geolocation } }).navigator?.geolocation
    if (!geolocation) {
      setSunsetStatus('unavailable')
      return false
    }
    setSunsetStatus('locating')
    return await new Promise<boolean>(resolve => {
      let settled = false
      const finish = (value: boolean) => {
        if (settled) return
        settled = true
        resolve(value)
      }
      try {
        geolocation.getCurrentPosition(position => {
          const location = {
            latitude: position.coords.latitude,
            longitude: position.coords.longitude,
          }
          writeSunsetLocation(location)
          setSunsetLocation(location)
          setSunsetStatus('ready')
          setNow(Date.now())
          finish(true)
        }, error => {
          setSunsetStatus(error.code === 1 ? 'denied' : 'unavailable')
          finish(false)
        }, { enableHighAccuracy: false, timeout: 10_000, maximumAge: 900_000 })
      } catch {
        setSunsetStatus('unavailable')
        finish(false)
      }
    })
  }, [])

  const forgetSunsetLocation = useCallback(() => {
    clearSunsetLocation()
    setSunsetLocation(null)
    setSunsetStatus('idle')
    setNow(Date.now())
  }, [])

  const value = useMemo<ThemeContextType>(() => ({
    theme,
    resolvedTheme,
    setTheme,
    toggleTheme,
    appearanceLocked,
    sunsetLocation,
    sunsetStatus,
    sunsetWindow,
    requestSunsetLocation,
    forgetSunsetLocation,
  }), [theme, resolvedTheme, setTheme, toggleTheme, appearanceLocked, sunsetLocation, sunsetStatus, sunsetWindow,
    requestSunsetLocation, forgetSunsetLocation])

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}

export function useTheme() {
  const context = useContext(ThemeContext)
  if (context === undefined) {
    throw new Error('useTheme must be used within a ThemeProvider')
  }
  return context
}

/** Resolve to the actual light/dark surface, including sunset and space rules. */
export function useResolvedTheme(): 'light' | 'dark' {
  return useTheme().resolvedTheme
}
