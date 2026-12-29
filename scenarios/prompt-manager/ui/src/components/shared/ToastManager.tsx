import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'

export type ToastTone = 'info' | 'success' | 'error' | 'warning'

export interface ToastAction {
  label: string
  onSelect: () => void
}

export interface ToastInput {
  id?: string
  title?: string
  message?: string
  tone?: ToastTone
  durationMs?: number
  dedupeKey?: string
  dismissible?: boolean
  action?: ToastAction
}

interface ToastRecord extends ToastInput {
  id: string
  tone: ToastTone
  durationMs: number
}

interface ToastActions {
  push: (input: ToastInput) => string
  dismiss: (id: string) => void
  update: (id: string, patch: Partial<ToastInput>) => void
  clear: () => void
}

const NoopActions: ToastActions = {
  push: () => '',
  dismiss: () => undefined,
  update: () => undefined,
  clear: () => undefined,
}

const ToastListContext = createContext<ToastRecord[]>([])
const ToastActionsContext = createContext<ToastActions>(NoopActions)
let sequence = 0
const makeId = () => `toast-${Date.now()}-${sequence++}`

export function ToastManagerProvider({
  children,
  defaultDurationMs = 5000,
  maxVisible = 4,
}: {
  children: ReactNode
  defaultDurationMs?: number
  initialToasts?: ToastInput[]
  maxVisible?: number
}) {
  const [toasts, setToasts] = useState<ToastRecord[]>([])
  const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>())
  const clearTimer = useCallback((id: string) => {
    const timer = timers.current.get(id)
    if (timer) clearTimeout(timer)
    timers.current.delete(id)
  }, [])
  const dismiss = useCallback((id: string) => {
    clearTimer(id)
    setToasts(current => current.filter(toast => toast.id !== id))
  }, [clearTimer])
  const schedule = useCallback((record: ToastRecord) => {
    clearTimer(record.id)
    if (record.durationMs <= 0) return
    timers.current.set(record.id, setTimeout(() => dismiss(record.id), record.durationMs))
  }, [clearTimer, dismiss])
  const push = useCallback((input: ToastInput) => {
    const id = input.id ?? makeId()
    const record: ToastRecord = {
      ...input,
      id,
      tone: input.tone ?? 'info',
      durationMs: input.durationMs === 0 ? 0 : Math.max(1200, Math.min(input.durationMs ?? defaultDurationMs, 30000)),
    }
    setToasts(current => {
      const existing = current.find(toast => toast.id === id || (input.dedupeKey && toast.dedupeKey === input.dedupeKey))
      if (existing) {
        clearTimer(existing.id)
        const merged = { ...existing, ...record, id: existing.id }
        schedule(merged)
        return current.map(toast => toast.id === existing.id ? merged : toast)
      }
      const next = [...current, record]
      while (next.length > Math.max(1, maxVisible)) {
        const evicted = next.shift()
        if (evicted) clearTimer(evicted.id)
      }
      schedule(record)
      return next
    })
    return id
  }, [clearTimer, defaultDurationMs, maxVisible, schedule])
  const update = useCallback((id: string, patch: Partial<ToastInput>) => {
    setToasts(current => current.map(toast => {
      if (toast.id !== id) return toast
      const merged = { ...toast, ...patch, id, tone: patch.tone ?? toast.tone, durationMs: patch.durationMs ?? toast.durationMs }
      schedule(merged)
      return merged
    }))
  }, [schedule])
  const clear = useCallback(() => {
    for (const timer of timers.current.values()) clearTimeout(timer)
    timers.current.clear()
    setToasts([])
  }, [])
  useEffect(() => () => {
    for (const timer of timers.current.values()) clearTimeout(timer)
    timers.current.clear()
  }, [])
  const actions = useMemo<ToastActions>(() => ({ push, dismiss, update, clear }), [push, dismiss, update, clear])
  return (
    <ToastActionsContext.Provider value={actions}>
      <ToastListContext.Provider value={toasts}>{children}</ToastListContext.Provider>
    </ToastActionsContext.Provider>
  )
}

export function useToastActions() {
  return useContext(ToastActionsContext)
}

export function Toast({ label = 'Notifications' }: { label?: string }) {
  const toasts = useContext(ToastListContext)
  const actions = useContext(ToastActionsContext)
  if (!toasts.length) return null
  return (
    <div className="pm-toast-host" role="region" aria-label={label} aria-live="polite">
      {toasts.map(toast => (
        <div key={toast.id} className="pm-toast" data-tone={toast.tone} role={toast.tone === 'error' ? 'alert' : 'status'}>
          <div className="pm-toast-copy">
            {toast.title && <strong>{toast.title}</strong>}
            {toast.message && <p>{toast.message}</p>}
          </div>
          {toast.action && (
            <button type="button" className="pm-toast-action" onClick={() => { toast.action?.onSelect(); actions.dismiss(toast.id) }}>
              {toast.action.label}
            </button>
          )}
          {toast.dismissible !== false && (
            <button type="button" className="pm-toast-dismiss" aria-label="Dismiss notification" onClick={() => actions.dismiss(toast.id)}>×</button>
          )}
        </div>
      ))}
    </div>
  )
}
