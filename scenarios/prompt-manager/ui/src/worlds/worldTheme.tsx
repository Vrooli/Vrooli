import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { landscape } from '@/world/hud/islands/landscape'
import { highContrast } from './world/playPreferences'

export type WorldTheme = 'meadow' | 'orbit' | 'honeywood'

/** Space worlds are permanently in their night appearance. */
export function worldSupportsDaylight(theme: WorldTheme): boolean {
  return theme !== 'orbit'
}

export function worldIsAlwaysDark(theme: WorldTheme): boolean {
  return !worldSupportsDaylight(theme)
}

interface WorldThemeContextValue {
  theme: WorldTheme
  saved: WorldTheme
  preview: WorldTheme | null
  setPreview: (theme: WorldTheme | null) => void
}

const WorldThemeContext = createContext<WorldThemeContextValue | null>(null)
const noopPreview = () => undefined

function resolveSaved(choice: string): WorldTheme {
  return choice === 'orbit' ? 'orbit' : choice === 'honeywood' ? 'honeywood' : 'meadow'
}

/**
 * Owns the active world theme and publishes it on <html data-world>. The token
 * sheet reads that attribute, so portals, dialogs, chats and RCL utilities all
 * switch together. Preview overrides the saved world until cleared.
 */
export function WorldThemeProvider({ children }: { children: ReactNode }) {
  const choice = landscape.useChoice()
  const contrast = highContrast.useChoice() === 'true'
  const saved = resolveSaved(choice)
  const [preview, setPreviewState] = useState<WorldTheme | null>(null)
  const theme = preview ?? saved

  useEffect(() => {
    document.documentElement.dataset.world = theme
  }, [theme])

  useEffect(() => {
    if (contrast) document.documentElement.dataset.contrast = 'high'
    else delete document.documentElement.dataset.contrast
  }, [contrast])

  const setPreview = useCallback((next: WorldTheme | null) => setPreviewState(next), [])
  const value = useMemo<WorldThemeContextValue>(
    () => ({ theme, saved, preview, setPreview }),
    [theme, saved, preview, setPreview],
  )
  return <WorldThemeContext.Provider value={value}>{children}</WorldThemeContext.Provider>
}

export function useWorldTheme(): WorldTheme {
  const context = useContext(WorldThemeContext)
  const choice = landscape.useChoice()
  return context?.theme ?? resolveSaved(choice)
}

export function useWorldThemeController(): WorldThemeContextValue {
  const context = useContext(WorldThemeContext)
  const choice = landscape.useChoice()
  const fallback = resolveSaved(choice)
  if (context) return context
  return { theme: fallback, saved: fallback, preview: null, setPreview: noopPreview }
}
