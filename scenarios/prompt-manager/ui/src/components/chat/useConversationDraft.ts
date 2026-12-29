import { useLocalProfile } from '../account/localProfile'
import { useLayoutEffect, useState } from 'react'

// Drafts follow a membership and run within this tab, including reloads.
// Only explicit edits write. A delayed send must not erase a newer draft.
export function useConversationDraft(identity?: string, runId?: string) {
  const { profile } = useLocalProfile()
  const key = identity ? 'prompt-manager.draft.' + JSON.stringify([profile?.scope, identity, runId ?? null]) : undefined
  const [draft, setDraft] = useState('')
  const [volatile, setVolatile] = useState(false)
  useLayoutEffect(() => {
    if (!key) return
    try {
      setDraft(sessionStorage.getItem(key) ?? '')
      setVolatile(false)
    } catch {
      setDraft('')
      setVolatile(true)
    }
  }, [key])

  function edit(value: string) {
    setDraft(value)
    if (!key) return
    try {
      if (value) sessionStorage.setItem(key, value)
      else sessionStorage.removeItem(key)
      setVolatile(false)
    } catch { setVolatile(true) }
  }
  function accepted(message: string) {
    setDraft(current => current.trim() === message ? '' : current)
    if (!key) return
    try {
      if (sessionStorage.getItem(key)?.trim() === message) sessionStorage.removeItem(key)
    } catch { setVolatile(true) }
  }
  return { draft, edit, accepted, volatile }
}
