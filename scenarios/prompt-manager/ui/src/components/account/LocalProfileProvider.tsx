import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { getLocalProfile } from '@/lib/api/profile'
import { ProfileContext, profileStorage, type ProfileState } from './localProfile'

export function LocalProfileProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<Omit<ProfileState, 'refresh'>>({})
  const [revision, setRevision] = useState(0)
  const refresh = useCallback(() => {
    setState({})
    setRevision(value => value + 1)
  }, [])

  // A background check can outlive the verified session.
  const expiresAt = state.profile?.expiresAt
  useEffect(() => {
    if (!expiresAt) return
    let deadline: ReturnType<typeof setTimeout>
    const expire = () => {
      const remaining = expiresAt - Date.now()
      if (remaining <= 0) {
        setState(current => current.profile?.expiresAt === expiresAt ? { error: true } : current)
        return
      }
      deadline = setTimeout(expire, Math.min(remaining, 2147483647))
    }
    expire()
    return () => clearTimeout(deadline)
  }, [expiresAt])

  useEffect(() => {
    let controller: AbortController | undefined
    let timer: ReturnType<typeof setTimeout> | undefined
    const stop = () => {
      controller?.abort()
      clearTimeout(timer)
    }
    let retryDelay = 2000
    const check = () => {
      stop()
      if (document.hidden) {
        setState({})
        return
      }
      const request = new AbortController()
      controller = request
      void getLocalProfile(request.signal).then(response => {
        if (request.signal.aborted) return
        const { storageScope: scope, kind } = response
        const expiresAt = Number(response.expiresAtUnix) * 1000
        if (!/^[0-9a-f]{64}$/.test(scope) || !Number.isSafeInteger(expiresAt) ||
            (expiresAt !== 0 && expiresAt <= Date.now()) ||
            (kind !== 1 && kind !== 2)) {
          throw new Error('Invalid local profile')
        }
        const mode = kind === 1 ? 'device' : 'operator'
        setState(current => current.profile?.scope === scope && current.profile.expiresAt === expiresAt &&
          current.profile.kind === mode ? current : { profile: { scope, kind: mode, expiresAt, ...profileStorage(scope) } })
        retryDelay = 2000
        timer = setTimeout(check, expiresAt ? Math.min(60000, expiresAt - Date.now()) : 60000)
      }).catch((error: unknown) => {
        if (request.signal.aborted) return
        const code = error && typeof error === 'object' && 'code' in error
          ? Number((error as { code?: unknown }).code)
          : undefined
        if (code === 16 || code === 7) {
          setState({ error: true, failure: 'session' })
        } else if (error instanceof TypeError || code === 2 || code === 14 || code === 4 || code === 1) {
          setState({ error: true, failure: 'offline' })
          timer = setTimeout(check, retryDelay)
          retryDelay = Math.min(60000, retryDelay * 2)
        } else {
          // A backend rollout can temporarily return an unsupported response or
          // a malformed profile. Keep chats gated, but recheck as it recovers.
          setState({ error: true })
          timer = setTimeout(check, retryDelay)
          retryDelay = Math.min(60000, retryDelay * 2)
        }
      })
    }
    // A restored page may belong to a different operator. Drop private
    // views before the profile request can race a hosted account refresh.
    const restore = () => {
      setState({})
      check()
    }
    document.addEventListener('visibilitychange', check)
    window.addEventListener('online', check)
    window.addEventListener('pageshow', restore)
    check()
    return () => {
      stop()
      document.removeEventListener('visibilitychange', check)
      window.removeEventListener('online', check)
      window.removeEventListener('pageshow', restore)
    }
  }, [revision])
  return <ProfileContext.Provider value={{ ...state, refresh }}>{children}</ProfileContext.Provider>
}
