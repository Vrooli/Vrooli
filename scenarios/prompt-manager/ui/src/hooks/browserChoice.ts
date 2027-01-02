import { useSyncExternalStore } from 'react'

// Non-sensitive display choices shared across tabs on this browser.
export function browserChoice<T extends string>(key: string, choices: readonly T[], fallback:T) {
  let temporary: T | undefined
  function read() {
    if (temporary !== undefined) return temporary
    try {
      const value = localStorage.getItem(key)
      return choices.find(item => item === value) ?? fallback
    } catch { return fallback }
  }
  function subscribe(notify: () => void) {
    const sync = (event: StorageEvent) => {
      if (event.key === null || event.key === key) {
        temporary = undefined
        notify()
      }
    }
    window.addEventListener(key, notify)
    window.addEventListener('storage', sync)
    return () => {
      window.removeEventListener(key, notify)
      window.removeEventListener('storage', sync)
    }
  }
  function set(value:T) {
    try {
      localStorage.setItem(key, value)
      temporary = undefined
    } catch { temporary = value }
    window.dispatchEvent(new Event(key))
    return temporary === undefined
  }
  function useChoice() {
    return useSyncExternalStore(subscribe, read, () => fallback)
  }
  return { useChoice, set }
}
