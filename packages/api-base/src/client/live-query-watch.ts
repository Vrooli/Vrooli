/**
 * Shared React Query invalidation watcher.
 *
 * One sequential live-change watch is kept per query client for each query
 * key created here, shared by every active consumer. Consumers own visibility:
 * subscribing is a visible consumer, and unsubscribing removes it. The watch
 * stops when the last consumer leaves and resumes when one returns.
 */

import { Code, ConnectError } from '@connectrpc/connect'
import type { QueryClient } from '@tanstack/react-query'
import {
  watchLiveChanges,
  type LiveChangesState,
  type WatchLiveChangesOptions,
} from './live-changes.js'

type WatchRequest = WatchLiveChangesOptions['request']
type LiveQueryClient = Pick<QueryClient, 'cancelQueries' | 'invalidateQueries' | 'resetQueries'>

export interface LiveQueryWatchOptions {
  request: WatchRequest
  /** Stable identity for the auth/operator generation. Changing it replaces the watch. */
  generation?: unknown
  /** On return to a visible view, re-read once if this generation has no feed. */
  refreshIfUnavailable?: boolean
  /** Current feed status for this subscription, delivered on subscribe and every change. */
  onState?: (state: LiveChangesState) => void
  /** Called after the previous result has been discarded and a new authorized read requested. */
  onDenied?: () => void
  onUnsupported?: () => void
}

interface Subscription {
  onState?: (state: LiveChangesState) => void
}

interface WatchState {
  generation: unknown
  status: LiveChangesState
  blocked: boolean
  subscribers: Set<Subscription>
  stop?: () => void
}

function deliver(subscription: Subscription, status: LiveChangesState): void {
  try {
    subscription.onState?.(status)
  } catch {
    // An observer failure must not stop the watch or other subscribers.
  }
}

/**
 * Share one sequential change feed across visible observers of an exact key.
 * Replacing the operator replaces the state object. Late callbacks and stale
 * cleanup functions have no access to the replacement.
 */
export function createLiveQueryWatch(queryKey: readonly unknown[]) {
  const filter = { queryKey: Array.from(queryKey), exact: true }
  const watches = new WeakMap<LiveQueryClient, WatchState>()

  function publish(state: WatchState, status: LiveChangesState) {
    if (state.status === status) return
    state.status = status
    for (const subscription of [...state.subscribers]) {
      if (state.subscribers.has(subscription)) deliver(subscription, status)
    }
  }

  function start(client: LiveQueryClient, state: WatchState, options: LiveQueryWatchOptions) {
    let unsupported = false
    return watchLiveChanges({
      request: async (after, signal) => {
        try {
          return await options.request(after, signal)
        } catch (error) {
          // Only the watch endpoint decides feed support. An unrelated
          // NotFound while refreshing data must not retire the watch.
          if (!signal.aborted && error instanceof ConnectError) {
            unsupported = error.code === Code.Unimplemented || error.code === Code.NotFound
          }
          throw error
        }
      },
      refresh: async (signal) => {
        if (signal.aborted) return
        const cancel = () => { void client.cancelQueries(filter) }
        signal.addEventListener('abort', cancel, { once: true })
        try {
          // A response started before this cursor might overwrite the new list.
          await client.cancelQueries(filter)
          if (!signal.aborted) await client.invalidateQueries(filter, { throwOnError: true })
        } finally {
          signal.removeEventListener('abort', cancel)
        }
      },
      onState: (status) => {
        if (watches.get(client) !== state || state.blocked) return
        if (status === 'denied' || (status === 'offline' && unsupported)) {
          state.blocked = true
          publish(state, status)
          state.stop?.()
          state.stop = undefined
          if (status === 'denied') {
            // The feed and list can have different grants. Drop cached rows before
            // re-reading the list once through its own authorization path.
            void client.resetQueries(filter)
            options.onDenied?.()
          } else {
            options.onUnsupported?.()
          }
          return
        }
        publish(state, status)
      },
    })
  }

  return (client: LiveQueryClient, options: LiveQueryWatchOptions): (() => void) => {
    let state = watches.get(client)
    if (!state || !Object.is(state.generation, options.generation)) {
      state?.stop?.()
      state = {
        generation: options.generation,
        status: 'connecting',
        blocked: false,
        subscribers: new Set(),
      }
      watches.set(client, state)
    }

    const subscription: Subscription = { onState: options.onState }
    state.subscribers.add(subscription)
    if (state.subscribers.size === 1 && !state.blocked) {
      state.status = 'connecting'
      state.stop = start(client, state, options)
    }
    deliver(subscription, state.status)
    if (state.subscribers.size === 1 && state.blocked && options.refreshIfUnavailable) {
      void client.invalidateQueries(filter)
    }

    let active = true
    return () => {
      if (!active) return
      active = false
      if (watches.get(client) !== state || !state.subscribers.delete(subscription)) return
      if (state.subscribers.size > 0) return
      state.stop?.()
      state.stop = undefined
    }
  }
}
