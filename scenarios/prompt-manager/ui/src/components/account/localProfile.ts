import { createContext, useContext } from 'react'
import type { SessionStorage } from '../chat/conversationSession'

export interface LocalProfile {
  kind: 'device' | 'operator'
  scope: string
  expiresAt: number
  temporary?: boolean
  storage: SessionStorage
}

export interface ProfileState {
  profile?: LocalProfile
  error?: boolean
  failure?: 'session' | 'offline'
  refresh: () => void
}

export const ProfileContext = createContext<ProfileState>({ refresh: () => undefined })
export const useLocalProfile = () => useContext(ProfileContext)

export function scopedStorage(scope: string, store: () => SessionStorage = () => localStorage): SessionStorage {
  const prefix = 'prompt-manager.profile.' + scope + '.'
  return {
    getItem: key => store().getItem(prefix + key),
    setItem: (key, value) => store().setItem(prefix + key, value),
    removeItem: key => store().removeItem(prefix + key),
  }
}

// Keep restricted browsers usable without borrowing another profile's state.
export function profileStorage(scope: string): Pick<LocalProfile, 'storage' | 'temporary'> {
  try {
    const storage = scopedStorage(scope)
    storage.getItem('availability')
    return { storage }
  } catch {
    const data = new Map<string, string>()
    return {
      temporary: true,
      storage: {
        getItem: key => data.get(key) ?? null,
        setItem: (key, value) => { data.set(key, value) },
        removeItem: key => { data.delete(key) },
      },
    }
  }
}
