/**
 * Framework-neutral live-change watcher.
 *
 * The caller supplies the cursor request (through its generated Connect
 * client) and the refresh callback. This module owns sequencing, retry,
 * cancellation, busy deferral, and connection state only. It stores no
 * response payloads and keeps only the last applied cursor.
 */

import { Code, ConnectError } from '@connectrpc/connect'

export type LiveChangesState = 'connecting' | 'live' | 'offline' | 'denied'

export interface WatchLiveChangesOptions {
  /**
   * Request the next cursor from the typed Connect client. `after` is the last
   * applied cursor, or null before the first successful refresh. Must pass
   * `signal` to the client call and return its typed `{ cursor }` response.
   */
  request: (after: string | null, signal: AbortSignal) => Promise<{ cursor: string }>
  /** Re-read the application data. Called only when needed, never in parallel. */
  refresh: (signal: AbortSignal) => Promise<void>
  onState?: (state: LiveChangesState) => void
  /** True while user writes or foreground reads are in progress. */
  busy?: () => boolean
}

const BASE_RETRY_MS = 500
const MAX_RETRY_MS = 30_000
const BUSY_RETRY_MS = 100
const MIN_SAME_CURSOR_MS = 250
const MAX_SAME_CURSOR_MS = 5_000
// The server long-poll returns at 8s; a stalled fetch is abandoned after 16s.
const REQUEST_TIMEOUT_MS = 16_000

function backoffDelay(attempt: number): number {
  const ceiling = Math.min(MAX_RETRY_MS, BASE_RETRY_MS * 2 ** Math.min(Math.max(0, attempt - 1), 10))
  const half = ceiling / 2
  return Math.min(MAX_RETRY_MS, Math.max(1, Math.floor(half + Math.random() * half)))
}

const ABORTED = Symbol('aborted')

function abortable<T>(promise: Promise<T>, signal: AbortSignal): Promise<T | typeof ABORTED> {
  if (signal.aborted) return Promise.resolve(ABORTED)
  return new Promise<T | typeof ABORTED>((resolve, reject) => {
    const onAbort = (): void => resolve(ABORTED)
    signal.addEventListener('abort', onAbort, { once: true })
    promise.then(
      (value) => {
        signal.removeEventListener('abort', onAbort)
        resolve(value)
      },
      (error) => {
        signal.removeEventListener('abort', onAbort)
        reject(error)
      },
    )
  })
}

function readCursor(body: unknown): string | null {
  if (typeof body !== 'object' || body === null) return null
  const cursor = (body as { cursor?: unknown }).cursor
  return typeof cursor === 'string' && cursor.length > 0 ? cursor : null
}

function isDenied(error: unknown): boolean {
  if (!(error instanceof ConnectError)) return false
  return error.code === Code.Unauthenticated || error.code === Code.PermissionDenied
}

/**
 * Watch an opaque cursor RPC and refresh application data when it moves.
 *
 * Starts immediately. The first observation and any recovery after an error
 * refresh even when the cursor is unchanged, closing races with initial loads
 * and missed change notifications. Returns an idempotent stop function.
 */
export function watchLiveChanges(options: WatchLiveChangesOptions): () => void {
  const onlineTarget = typeof window !== 'undefined' ? window : undefined

  let stopped = false
  let activeRequest: AbortController | null = null
  let activeRefresh: AbortController | null = null
  let requestTimer: ReturnType<typeof setTimeout> | null = null
  let timer: ReturnType<typeof setTimeout> | null = null
  let wake: (() => void) | null = null

  let state: LiveChangesState | null = null
  let appliedCursor: string | null = null
  let needsRefresh = true
  let failureAttempt = 0
  let sameCursorAttempt = 0
  let requestRestart = false

  function emit(next: LiveChangesState): void {
    if (stopped || state === next) return
    state = next
    try {
      options.onState?.(next)
    } catch {
      // An observer failure must not stop the watcher.
    }
  }

  function isBusy(): boolean {
    try {
      return options.busy?.() === true
    } catch {
      return false
    }
  }

  function wait(ms: number): Promise<void> {
    if (stopped) return Promise.resolve()
    return new Promise((resolve) => {
      let settled = false
      const finish = (): void => {
        if (settled) return
        settled = true
        if (timer !== null) {
          clearTimeout(timer)
          timer = null
        }
        if (wake === finish) wake = null
        resolve()
      }
      timer = setTimeout(finish, ms)
      wake = finish
    })
  }

  function clearRequestTimer(): void {
    if (requestTimer !== null) {
      clearTimeout(requestTimer)
      requestTimer = null
    }
  }

  function handleConnectivityChange(): void {
    if (stopped) return
    if (wake) {
      failureAttempt = 0
      wake()
    }
    if (activeRequest) {
      requestRestart = true
      activeRequest.abort()
    }
  }

  // Losing WAN does not necessarily disconnect a local desktop backend, so
  // both directions trigger an immediate local recheck of a hanging request.
  onlineTarget?.addEventListener('online', handleConnectivityChange)
  onlineTarget?.addEventListener('offline', handleConnectivityChange)

  function stop(): void {
    if (stopped) return
    stopped = true
    onlineTarget?.removeEventListener('online', handleConnectivityChange)
    onlineTarget?.removeEventListener('offline', handleConnectivityChange)
    clearRequestTimer()
    const request = activeRequest
    const refresh = activeRefresh
    activeRequest = null
    activeRefresh = null
    request?.abort()
    refresh?.abort()
    if (wake) wake()
    else if (timer !== null) {
      clearTimeout(timer)
      timer = null
    }
  }

  function deny(): void {
    emit('denied')
    stop()
  }

  async function failTransient(): Promise<void> {
    if (stopped) return
    failureAttempt += 1
    needsRefresh = true
    sameCursorAttempt = 0
    emit('offline')
    await wait(backoffDelay(failureAttempt))
  }

  async function refreshUntilStable(): Promise<'ok' | 'retry' | 'stopped'> {
    while (!stopped) {
      while (isBusy() && !stopped) {
        await wait(BUSY_RETRY_MS)
      }
      if (stopped) return 'stopped'

      const refreshController = new AbortController()
      activeRefresh = refreshController
      try {
        const result = await abortable(options.refresh(refreshController.signal), refreshController.signal)
        if (result === ABORTED) {
          if (activeRefresh === refreshController) activeRefresh = null
          return stopped ? 'stopped' : 'retry'
        }
      } catch (error) {
        if (activeRefresh === refreshController) activeRefresh = null
        if (stopped) return 'stopped'
        if (isDenied(error)) {
          deny()
          return 'stopped'
        }
        return 'retry'
      }
      if (activeRefresh === refreshController) activeRefresh = null
      if (stopped) return 'stopped'
      // A foreground write overlapped the refresh. Re-run it once busy clears
      // rather than accepting data that may have raced with the write.
      if (isBusy()) continue
      return 'ok'
    }
    return 'stopped'
  }

  async function run(): Promise<void> {
    emit('connecting')

    while (!stopped) {
      if (isBusy()) {
        await wait(BUSY_RETRY_MS)
        continue
      }

      const controller = new AbortController()
      activeRequest = controller
      const startedAt = Date.now()
      let timedOut = false
      requestTimer = setTimeout(() => {
        requestTimer = null
        if (activeRequest !== controller) return
        timedOut = true
        controller.abort()
      }, REQUEST_TIMEOUT_MS)

      let result: { cursor: string } | typeof ABORTED
      try {
        result = await abortable(options.request(appliedCursor, controller.signal), controller.signal)
      } catch (error) {
        clearRequestTimer()
        if (activeRequest === controller) activeRequest = null
        if (stopped) return
        if (isDenied(error)) {
          deny()
          return
        }
        if (requestRestart) {
          requestRestart = false
          continue
        }
        await failTransient()
        continue
      }
      clearRequestTimer()
      if (activeRequest === controller) activeRequest = null
      if (stopped) return
      if (result === ABORTED) {
        if (requestRestart) {
          requestRestart = false
          continue
        }
        // A timed-out or externally aborted stalled call is retried with
        // backoff rather than spinning immediately.
        await failTransient()
        continue
      }
      if (requestRestart) {
        requestRestart = false
        continue
      }

      const cursor = readCursor(result)
      if (cursor === null) {
        await failTransient()
        continue
      }

      const shouldRefresh = needsRefresh || cursor !== appliedCursor
      if (shouldRefresh) {
        const outcome = await refreshUntilStable()
        if (outcome === 'stopped') return
        if (outcome === 'retry') {
          // Keep the previously applied cursor so the next request retries
          // the observed change after backoff.
          await failTransient()
          continue
        }

        appliedCursor = cursor
        needsRefresh = false
        failureAttempt = 0
        sameCursorAttempt = 0
        emit('live')
        continue
      }

      failureAttempt = 0
      emit('live')

      // A long poll normally waits for a change or its timeout. An immediate
      // unchanged response is damped with bounded backoff to avoid a hot loop.
      const elapsed = Date.now() - startedAt
      if (elapsed < MIN_SAME_CURSOR_MS) {
        sameCursorAttempt += 1
        const delay = Math.min(
          MAX_SAME_CURSOR_MS,
          MIN_SAME_CURSOR_MS * 2 ** Math.min(sameCursorAttempt - 1, 8),
        )
        await wait(delay)
      } else {
        sameCursorAttempt = 0
      }
    }
  }

  emit('connecting')
  void run().catch(() => {
    stop()
  })
  return stop
}
