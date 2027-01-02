import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Code, ConnectError } from '@connectrpc/connect'
import { watchLiveChanges, type LiveChangesState, type WatchLiveChangesOptions } from '../../client/live-changes.js'

type Deferred<T> = { promise: Promise<T>; resolve: (value: T) => void; reject: (error: unknown) => void }
type Cursor = { cursor: string }

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void
  let reject!: (error: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

async function settle(): Promise<void> {
  for (let i = 0; i < 24; i += 1) await Promise.resolve()
}

const pendingRequest = (): Promise<Cursor> => new Promise<Cursor>(() => {})

let stops: Array<() => void> = []

function start(options: WatchLiveChangesOptions): () => void {
  const stop = watchLiveChanges(options)
  stops.push(stop)
  return stop
}

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  for (const stop of stops) stop()
  stops = []
  vi.restoreAllMocks()
  vi.useRealTimers()
})

describe('watchLiveChanges', () => {
  it('starts immediately, refreshes the first observation, then only on cursor change', async () => {
    const first = deferred<Cursor>()
    const second = deferred<Cursor>()
    const third = deferred<Cursor>()
    const request = vi.fn()
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise)
      .mockImplementationOnce(() => third.promise)
      .mockImplementation(pendingRequest)
    const refresh = vi.fn().mockResolvedValue(undefined)
    const states: LiveChangesState[] = []

    const stop = start({ request, refresh, onState: (state) => states.push(state) })
    expect(states).toEqual(['connecting'])
    expect(request).toHaveBeenCalledTimes(1)
    expect(request.mock.calls[0][0]).toBeNull()
    expect(request.mock.calls[0][1].aborted).toBe(false)
    expect(refresh).not.toHaveBeenCalled()

    first.resolve({ cursor: 'c1' })
    await settle()
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(refresh.mock.calls[0][0].aborted).toBe(false)
    expect(states).toEqual(['connecting', 'live'])
    expect(request).toHaveBeenCalledTimes(2)
    expect(request.mock.calls[1][0]).toBe('c1')

    second.resolve({ cursor: 'c1' })
    await settle()
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenCalledTimes(2)

    // An immediate unchanged response is damped before the next request.
    await vi.advanceTimersByTimeAsync(250)
    await settle()
    expect(request).toHaveBeenCalledTimes(3)
    expect(request.mock.calls[2][0]).toBe('c1')

    third.resolve({ cursor: 'c2' })
    await settle()
    expect(refresh).toHaveBeenCalledTimes(2)
    expect(request).toHaveBeenCalledTimes(4)
    expect(request.mock.calls[3][0]).toBe('c2')
    stop()
  })

  it('serializes refresh and cursor fetch without overlap', async () => {
    const requestResponse = deferred<Cursor>()
    const refreshDone = deferred<void>()
    const request = vi.fn()
      .mockImplementationOnce(() => requestResponse.promise)
      .mockImplementationOnce(pendingRequest)
    const refresh = vi.fn()
      .mockImplementationOnce(() => refreshDone.promise)
      .mockResolvedValue(undefined)

    const stop = start({ request, refresh })
    requestResponse.resolve({ cursor: 'c1' })
    await settle()
    expect(request).toHaveBeenCalledTimes(1)
    expect(refresh).toHaveBeenCalledTimes(1)

    refreshDone.resolve()
    await settle()
    expect(request).toHaveBeenCalledTimes(2)
    expect(request.mock.calls[1][0]).toBe('c1')
    stop()
  })

  it('aborts in-flight work on cleanup and ignores stale completions', async () => {
    const response = deferred<Cursor>()
    const request = vi.fn()
      .mockImplementationOnce(() => response.promise)
      .mockImplementation(pendingRequest)
    const refresh = vi.fn().mockResolvedValue(undefined)
    const states: LiveChangesState[] = []
    const stop = start({ request, refresh, onState: (state) => states.push(state) })

    expect(states).toEqual(['connecting'])
    stop()
    expect(request.mock.calls[0][1].aborted).toBe(true)
    response.resolve({ cursor: 'c1' })
    await vi.advanceTimersByTimeAsync(16_000)
    await settle()
    expect(refresh).not.toHaveBeenCalled()
    expect(states).toEqual(['connecting'])
  })

  it('aborts and ignores a refresh that finishes after cleanup', async () => {
    const response = deferred<Cursor>()
    const refreshDone = deferred<void>()
    const request = vi.fn()
      .mockImplementationOnce(() => response.promise)
      .mockImplementation(pendingRequest)
    const refresh = vi.fn().mockImplementationOnce(() => refreshDone.promise)
    const states: LiveChangesState[] = []
    const stop = start({ request, refresh, onState: (state) => states.push(state) })

    response.resolve({ cursor: 'c1' })
    await settle()
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(states).toEqual(['connecting'])
    const signal = refresh.mock.calls[0][0] as AbortSignal
    stop()
    expect(signal.aborted).toBe(true)
    refreshDone.resolve()
    await settle()
    expect(states).toEqual(['connecting'])
  })

  it('keeps the last applied cursor when refresh fails and retries from it', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const request = vi.fn()
      .mockResolvedValueOnce({ cursor: 'c1' })
      .mockResolvedValueOnce({ cursor: 'c2' })
      .mockResolvedValueOnce({ cursor: 'c2' })
      .mockImplementation(pendingRequest)
    const refresh = vi.fn()
      .mockResolvedValueOnce(undefined)
      .mockRejectedValueOnce(new Error('refresh unavailable'))
      .mockResolvedValue(undefined)
    const states: LiveChangesState[] = []

    const stop = start({ request, refresh, onState: (state) => states.push(state) })
    await settle()
    expect(request.mock.calls.map((call) => call[0])).toEqual([null, 'c1'])
    expect(refresh).toHaveBeenCalledTimes(2)
    expect(states.at(-1)).toBe('offline')

    await vi.advanceTimersByTimeAsync(250)
    await settle()
    expect(request).toHaveBeenCalledTimes(4)
    expect(request.mock.calls[2][0]).toBe('c1')
    expect(refresh).toHaveBeenCalledTimes(3)
    expect(states.at(-1)).toBe('live')
    stop()
  })

  it('refreshes on reconnect even when the cursor is unchanged', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const request = vi.fn()
      .mockResolvedValueOnce({ cursor: 'c1' })
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ cursor: 'c1' })
      .mockImplementation(pendingRequest)
    const refresh = vi.fn().mockResolvedValue(undefined)
    const states: LiveChangesState[] = []

    const stop = start({ request, refresh, onState: (state) => states.push(state) })
    await settle()
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(states).toEqual(['connecting', 'live', 'offline'])

    await vi.advanceTimersByTimeAsync(250)
    await settle()
    expect(request.mock.calls[2][0]).toBe('c1')
    expect(refresh).toHaveBeenCalledTimes(2)
    expect(states.at(-1)).toBe('live')
    stop()
  })

  it('defers requests while busy and waits to refresh until busy clears', async () => {
    let busy = true
    const request = vi.fn()
      .mockResolvedValueOnce({ cursor: 'c1' })
      .mockImplementation(pendingRequest)
    const refresh = vi.fn().mockResolvedValue(undefined)

    const stop = start({ request, refresh, busy: () => busy })
    expect(request).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1000)
    expect(request).not.toHaveBeenCalled()

    busy = false
    await vi.advanceTimersByTimeAsync(100)
    await settle()
    expect(request).toHaveBeenCalledTimes(2)
    expect(refresh).toHaveBeenCalledTimes(1)

    // Busy starting while a response is in flight delays refresh without
    // losing the observed change or issuing another cursor fetch.
    const response = deferred<Cursor>()
    request.mockReset()
    request.mockImplementationOnce(() => response.promise).mockImplementation(pendingRequest)
    refresh.mockClear()
    const second = start({ request, refresh, busy: () => busy })
    busy = false
    expect(request).toHaveBeenCalledTimes(1)
    busy = true
    response.resolve({ cursor: 'c2' })
    await settle()
    expect(refresh).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(500)
    expect(refresh).not.toHaveBeenCalled()
    expect(request).toHaveBeenCalledTimes(1)

    busy = false
    await vi.advanceTimersByTimeAsync(100)
    await settle()
    expect(refresh).toHaveBeenCalledTimes(1)
    second()
    stop()
  })

  it('re-runs refresh when a write overlaps it before accepting the cursor', async () => {
    let busy = false
    const request = vi.fn()
      .mockResolvedValueOnce({ cursor: 'c1' })
      .mockImplementation(pendingRequest)
    const firstRefresh = deferred<void>()
    const refresh = vi.fn()
      .mockImplementationOnce(() => firstRefresh.promise)
      .mockResolvedValue(undefined)
    const states: LiveChangesState[] = []

    const stop = start({ request, refresh, busy: () => busy, onState: (state) => states.push(state) })
    await settle()
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenCalledTimes(1)

    busy = true
    firstRefresh.resolve()
    await settle()
    expect(states).toEqual(['connecting'])
    expect(request).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(500)
    expect(refresh).toHaveBeenCalledTimes(1)

    busy = false
    await vi.advanceTimersByTimeAsync(100)
    await settle()
    expect(refresh).toHaveBeenCalledTimes(2)
    expect(states).toEqual(['connecting', 'live'])
    expect(request).toHaveBeenCalledTimes(2)
    expect(request.mock.calls[1][0]).toBe('c1')
    stop()
  })

  it('retries network failures with bounded backoff and jitter', async () => {
    const request = vi.fn().mockRejectedValue(new Error('offline'))
    const refresh = vi.fn().mockResolvedValue(undefined)
    const states: LiveChangesState[] = []
    vi.spyOn(Math, 'random').mockReturnValue(0)

    const stop = start({ request, refresh, onState: (state) => states.push(state) })
    await settle()
    expect(request).toHaveBeenCalledTimes(1)
    expect(states).toEqual(['connecting', 'offline'])
    expect(refresh).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(249)
    expect(request).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1)
    expect(request).toHaveBeenCalledTimes(2)
    expect(states).toEqual(['connecting', 'offline'])

    await vi.advanceTimersByTimeAsync(499)
    expect(request).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(1)
    expect(request).toHaveBeenCalledTimes(3)
    stop()
  })

  it('applies jitter to retry delays and caps them', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(1)
    const request = vi.fn().mockRejectedValue(new Error('offline'))
    const refresh = vi.fn().mockResolvedValue(undefined)
    const stop = start({ request, refresh })
    await settle()
    expect(request).toHaveBeenCalledTimes(1)

    for (const delay of [500, 1000, 2000, 4000, 8000, 16000]) {
      const before = request.mock.calls.length
      await vi.advanceTimersByTimeAsync(delay - 1)
      expect(request).toHaveBeenCalledTimes(before)
      await vi.advanceTimersByTimeAsync(1)
      expect(request).toHaveBeenCalledTimes(before + 1)
    }

    const capped = request.mock.calls.length
    await vi.advanceTimersByTimeAsync(29_999)
    expect(request).toHaveBeenCalledTimes(capped)
    await vi.advanceTimersByTimeAsync(1)
    expect(request).toHaveBeenCalledTimes(capped + 1)
    stop()
  })

  it('treats malformed typed responses as transient without a hot loop', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const request = vi.fn()
      .mockResolvedValueOnce({ cursor: '' })
      .mockResolvedValueOnce({} as Cursor)
      .mockResolvedValueOnce({ cursor: 'c1' })
      .mockImplementation(pendingRequest)
    const refresh = vi.fn().mockResolvedValue(undefined)
    const states: LiveChangesState[] = []

    const stop = start({ request, refresh, onState: (state) => states.push(state) })
    await settle()
    expect(request).toHaveBeenCalledTimes(1)
    expect(refresh).not.toHaveBeenCalled()
    expect(states.at(-1)).toBe('offline')

    await vi.advanceTimersByTimeAsync(250)
    await settle()
    expect(request).toHaveBeenCalledTimes(2)
    expect(refresh).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(500)
    await settle()
    expect(request).toHaveBeenCalledTimes(4)
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(states.at(-1)).toBe('live')
    stop()
  })

  it('damps an immediate unchanged cursor response exponentially', async () => {
    const request = vi.fn().mockImplementation(() => Promise.resolve({ cursor: 'c1' }))
    const refresh = vi.fn().mockResolvedValue(undefined)
    const stop = start({ request, refresh })

    await settle()
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenCalledTimes(2)

    await vi.advanceTimersByTimeAsync(249)
    expect(request).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(1)
    await settle()
    expect(request).toHaveBeenCalledTimes(3)

    await vi.advanceTimersByTimeAsync(499)
    expect(request).toHaveBeenCalledTimes(3)
    await vi.advanceTimersByTimeAsync(1)
    await settle()
    expect(request).toHaveBeenCalledTimes(4)
    expect(refresh).toHaveBeenCalledTimes(1)
    stop()
  })

  it('retries non-auth Connect errors and reaches live after recovery', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const request = vi.fn()
      .mockRejectedValueOnce(new ConnectError('unavailable', Code.Unavailable))
      .mockResolvedValueOnce({ cursor: 'c1' })
      .mockImplementation(pendingRequest)
    const refresh = vi.fn().mockResolvedValue(undefined)
    const states: LiveChangesState[] = []

    const stop = start({ request, refresh, onState: (state) => states.push(state) })
    await settle()
    expect(states).toEqual(['connecting', 'offline'])
    await vi.advanceTimersByTimeAsync(250)
    await settle()
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(states.at(-1)).toBe('live')
    stop()
  })

  it('retries promptly on online or offline events and wakes backoff', async () => {
    for (const event of ['online', 'offline']) {
      vi.spyOn(Math, 'random').mockReturnValue(1)
      const request = vi.fn()
        .mockRejectedValueOnce(new Error('offline'))
        .mockImplementationOnce(pendingRequest)
        .mockImplementation(pendingRequest)
      const refresh = vi.fn().mockResolvedValue(undefined)
      const states: LiveChangesState[] = []

      const stop = start({ request, refresh, onState: (state) => states.push(state) })
      await settle()
      expect(request).toHaveBeenCalledTimes(1)
      expect(states).toEqual(['connecting', 'offline'])
      await vi.advanceTimersByTimeAsync(100)
      expect(request).toHaveBeenCalledTimes(1)

      window.dispatchEvent(new Event(event))
      await settle()
      expect(request).toHaveBeenCalledTimes(2)
      expect(states).toEqual(['connecting', 'offline'])
      stop()
    }
  })

  it('interrupts a hanging request on online or offline to recheck locally', async () => {
    for (const event of ['online', 'offline']) {
      const request = vi.fn().mockImplementation(pendingRequest)
      const refresh = vi.fn().mockResolvedValue(undefined)
      const states: LiveChangesState[] = []

      const stop = start({ request, refresh, onState: (state) => states.push(state) })
      expect(request).toHaveBeenCalledTimes(1)
      expect(states).toEqual(['connecting'])

      window.dispatchEvent(new Event(event))
      await settle()
      expect(request.mock.calls[0][1].aborted).toBe(true)
      expect(request).toHaveBeenCalledTimes(2)
      expect(states).toEqual(['connecting'])
      stop()
    }
  })

  it('abandons a stalled request after the 16s deadline and retries with backoff', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const request = vi.fn()
      .mockImplementationOnce(pendingRequest)
      .mockResolvedValueOnce({ cursor: 'c1' })
      .mockImplementation(pendingRequest)
    const refresh = vi.fn().mockResolvedValue(undefined)
    const states: LiveChangesState[] = []

    const stop = start({ request, refresh, onState: (state) => states.push(state) })
    expect(request).toHaveBeenCalledTimes(1)
    expect(states).toEqual(['connecting'])

    await vi.advanceTimersByTimeAsync(15_999)
    expect(request).toHaveBeenCalledTimes(1)
    expect(states).toEqual(['connecting'])

    await vi.advanceTimersByTimeAsync(1)
    await settle()
    expect(request.mock.calls[0][1].aborted).toBe(true)
    expect(states).toEqual(['connecting', 'offline'])

    await vi.advanceTimersByTimeAsync(249)
    expect(request).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1)
    await settle()
    expect(request).toHaveBeenCalledTimes(3)
    expect(request.mock.calls[1][0]).toBeNull()
    expect(request.mock.calls[2][0]).toBe('c1')
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(states.at(-1)).toBe('live')
    stop()
  })

  it.each([Code.Unauthenticated, Code.PermissionDenied])(
    'stops permanently on Connect denied code %i until a new watch is mounted',
    async (code) => {
      const request = vi.fn()
        .mockRejectedValueOnce(new ConnectError('denied', code))
        .mockResolvedValueOnce({ cursor: 'c1' })
        .mockImplementation(pendingRequest)
      const refresh = vi.fn().mockResolvedValue(undefined)
      const states: LiveChangesState[] = []

      const stop = start({ request, refresh, onState: (state) => states.push(state) })
      await settle()
      expect(states).toEqual(['connecting', 'denied'])
      expect(refresh).not.toHaveBeenCalled()

      await vi.advanceTimersByTimeAsync(60_000)
      window.dispatchEvent(new Event('online'))
      window.dispatchEvent(new Event('offline'))
      await settle()
      expect(request).toHaveBeenCalledTimes(1)
      expect(states).toEqual(['connecting', 'denied'])

      const remountStates: LiveChangesState[] = []
      const remount = start({ request, refresh, onState: (state) => remountStates.push(state) })
      await settle()
      expect(request).toHaveBeenCalledTimes(3)
      expect(refresh).toHaveBeenCalledTimes(1)
      expect(remountStates).toEqual(['connecting', 'live'])
      remount()
      stop()
    },
  )

  it('stops on a denied Connect error from refresh', async () => {
    const request = vi.fn()
      .mockResolvedValueOnce({ cursor: 'c1' })
      .mockImplementation(pendingRequest)
    const refresh = vi.fn().mockRejectedValueOnce(new ConnectError('denied', Code.Unauthenticated))
    const states: LiveChangesState[] = []

    const stop = start({ request, refresh, onState: (state) => states.push(state) })
    await settle()
    expect(states).toEqual(['connecting', 'denied'])
    await vi.advanceTimersByTimeAsync(60_000)
    expect(request).toHaveBeenCalledTimes(1)
    stop()
  })

  it('does not log, store data, or refresh for payload-only changes', async () => {
    const log = vi.spyOn(console, 'log').mockImplementation(() => {})
    const info = vi.spyOn(console, 'info').mockImplementation(() => {})
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const error = vi.spyOn(console, 'error').mockImplementation(() => {})
    const debug = vi.spyOn(console, 'debug').mockImplementation(() => {})
    const storageBefore = localStorage.length
    const request = vi.fn()
      .mockResolvedValueOnce({ cursor: 'c1', secret: 'hidden-a', data: { items: [1] } })
      .mockResolvedValueOnce({ cursor: 'c1', secret: 'hidden-b', data: { items: [2] } })
      .mockImplementation(pendingRequest)
    const refresh = vi.fn().mockResolvedValue(undefined)

    const stop = start({ request, refresh })
    await settle()
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenCalledTimes(2)
    expect(log).not.toHaveBeenCalled()
    expect(info).not.toHaveBeenCalled()
    expect(warn).not.toHaveBeenCalled()
    expect(error).not.toHaveBeenCalled()
    expect(debug).not.toHaveBeenCalled()
    expect(localStorage.length).toBe(storageBefore)
    stop()
  })
})
