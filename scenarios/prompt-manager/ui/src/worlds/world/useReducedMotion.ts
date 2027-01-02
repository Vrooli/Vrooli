import { useSyncExternalStore } from 'react'
import { reduceMotion } from './playPreferences'

/** Subscribe to a CSS media query without re-creating listeners per render. */
export function useMediaQuery(query: string, fallback = false) {
  return useSyncExternalStore(
    (notify) => {
      if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return () => undefined
      const media = window.matchMedia(query)
      const onChange = () => notify()
      media.addEventListener('change', onChange)
      return () => media.removeEventListener('change', onChange)
    },
    () => {
      if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return fallback
      return window.matchMedia(query).matches
    },
    () => fallback,
  )
}

export function usePrefersReducedMotion() {
  const system = useMediaQuery('(prefers-reduced-motion: reduce)')
  const local = reduceMotion.useChoice() === 'true'
  return system || local
}
