import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Code, ConnectError } from '@connectrpc/connect'
import type { QueryClient } from '@tanstack/react-query'
import { createLiveQueryWatch } from '../../client/live-query-watch.js'

type Cursor = { cursor: string }
type Deferred<T> = { promise: Promise<T>; resolve: (value: T) => void; reject: (error: unknown) => void }

const KEY = ['computers', 'list'] as const
const stopFns: Array<() => void> = []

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

const pending = (): Promise<Cursor> => new Promise<Cursor>(() => {})

function fakeClient() {
  const cancelQueries = vi.fn(async () => undefined)
  const invalidateQueries = vi.fn(async () => undefined)
  const resetQueries = vi.fn(async () => undefined)
  return {
    client: { cancelQueries, invalidateQueries, resetQueries } as unknown as Pick<
      QueryClient,
      'cancelQueries' | 'invalidateQueries' | 'resetQueries'
    >,
    cancelQueries,
    invalidateQueries,
    resetQueries,
  }
}

function subscribe(
  watch: ReturnType<typeof createLiveQueryWatch>,
  client: Parameters<typeof watch>[0],
  options: Parameters<typeof watch>[1],
): () => void {
  const stop = watch(client, options)
  stopFns.push(stop)
  return stop
}

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  for (const stop of stopFns) stop()
  stopFns.length = 0
  vi.restoreAllMocks()
  vi.useRealTimers()
})

describe('createLiveQueryWatch', () => {
  it('shares one watch across visible consumers and stops only after the last leaves', async () => {
    const { client, cancelQueries, invalidateQueries } = fakeClient()
    const response = deferred<Cursor>()
    const request = vi.fn().mockImplementationOnce(() => response.promise).mockImplementation(pending)
    const watch = createLiveQueryWatch(KEY)

    const first = subscribe(watch, client, { request, generation: 1 })
    const second = subscribe(watch, client, { request, generation: 1 })

    expect(request).toHaveBeenCalledTimes(1)
    expect(request.mock.calls[0][0]).toBeNull()
    const signal = request.mock.calls[0][1] as AbortSignal
    expect(signal.aborted).toBe(false)

    response.resolve({ cursor: 'c1' })
    await settle()
    expect(cancelQueries).toHaveBeenCalledWith({ queryKey: KEY, exact: true })
    expect(invalidateQueries).toHaveBeenCalledWith(
      { queryKey: KEY, exact: true },
      { throwOnError: true },
    )

    first()
    expect(signal.aborted).toBe(false)
    expect(request).toHaveBeenCalledTimes(2)
    const secondSignal = request.mock.calls[1][1] as AbortSignal

    second()
    expect(secondSignal.aborted).toBe(true)
  })

  it('pauses when hidden consumers detach and resumes on reattach', async () => {
    const { client, invalidateQueries } = fakeClient()
    const first = deferred<Cursor>()
    const request = vi.fn()
      .mockImplementationOnce(() => first.promise)
      .mockImplementation(pending)
    const watch = createLiveQueryWatch(KEY)

    const detach = subscribe(watch, client, { request, generation: 1 })
    expect(request).toHaveBeenCalledTimes(1)
    const detachedSignal = request.mock.calls[0][1] as AbortSignal

    detach()
    expect(detachedSignal.aborted).toBe(true)
    expect(invalidateQueries).not.toHaveBeenCalled()

    const reattach = subscribe(watch, client, { request, generation: 1 })
    expect(request).toHaveBeenCalledTimes(2)
    expect(request.mock.calls[1][0]).toBeNull()
    expect((request.mock.calls[1][1] as AbortSignal).aborted).toBe(false)
    reattach()
  })

  it('cancels in-flight reads before refreshing and aborts them on cleanup', async () => {
    const { client, cancelQueries, invalidateQueries } = fakeClient()
    const response = deferred<Cursor>()
    const refresh = deferred<void>()
    const order: string[] = []
    cancelQueries.mockImplementation(async () => {
      order.push('cancel')
    })
    invalidateQueries.mockImplementation(async () => {
      order.push('invalidate')
      await refresh.promise
    })
    const request = vi.fn().mockImplementationOnce(() => response.promise).mockImplementation(pending)
    const watch = createLiveQueryWatch(KEY)

    const stop = subscribe(watch, client, { request, generation: 1 })
    response.resolve({ cursor: 'c1' })
    await settle()
    expect(order).toEqual(['cancel', 'invalidate'])
    expect(invalidateQueries.mock.calls[0][1]).toEqual({ throwOnError: true })

    const cancels = cancelQueries.mock.calls.length
    stop()
    expect(cancelQueries.mock.calls.length).toBe(cancels + 1)

    refresh.reject(new Error('late abort'))
    await settle()
    expect(request).toHaveBeenCalledTimes(1)
  })

  it('replaces a generation immediately and ignores stale cleanup and late callbacks', async () => {
    const { client } = fakeClient()
    const oldResponse = deferred<Cursor>()
    const oldRequest = vi.fn().mockImplementationOnce(() => oldResponse.promise).mockImplementation(pending)
    const newRequest = vi.fn().mockImplementation(pending)
    const oldDenied = vi.fn()
    const newDenied = vi.fn()
    const watch = createLiveQueryWatch(KEY)

    const firstGen = {}
    const secondGen = {}
    const oldStop = subscribe(watch, client, {
      request: oldRequest,
      generation: firstGen,
      onDenied: oldDenied,
    })
    const oldSignal = oldRequest.mock.calls[0][1] as AbortSignal
    expect(oldSignal.aborted).toBe(false)

    subscribe(watch, client, {
      request: newRequest,
      generation: secondGen,
      onDenied: newDenied,
    })
    expect(oldSignal.aborted).toBe(true)
    expect(newRequest).toHaveBeenCalledTimes(1)
    const newSignal = newRequest.mock.calls[0][1] as AbortSignal

    // This cleanup belongs to the replaced generation.
    oldStop()
    expect(newSignal.aborted).toBe(false)

    // A late old completion cannot fire callbacks or affect the new watch.
    oldResponse.reject(new ConnectError('denied', Code.PermissionDenied))
    await settle()
    expect(oldDenied).not.toHaveBeenCalled()
    expect(newDenied).not.toHaveBeenCalled()
    expect(client.resetQueries).not.toHaveBeenCalled()
    expect(newRequest).toHaveBeenCalledTimes(1)
  })

  it('keeps the cursor on refresh failure and retries the same change', async () => {
    const { client, invalidateQueries } = fakeClient()
    invalidateQueries
      .mockRejectedValueOnce(new Error('refresh failed'))
      .mockResolvedValue(undefined)
    const request = vi.fn()
      .mockResolvedValueOnce({ cursor: 'c1' })
      .mockResolvedValueOnce({ cursor: 'c1' })
      .mockImplementation(pending)
    const watch = createLiveQueryWatch(KEY)

    subscribe(watch, client, { request, generation: 1 })
    await settle()
    expect(invalidateQueries).toHaveBeenCalledTimes(1)

    await vi.advanceTimersByTimeAsync(1000)
    await settle()
    expect(request.mock.calls[1][0]).toBeNull()
    expect(request.mock.calls[2][0]).toBe('c1')
    expect(invalidateQueries).toHaveBeenCalledTimes(2)
  })

  it.each([Code.PermissionDenied, Code.Unauthenticated])('clears the exact result once on access error %s', async (code) => {
    const { client, resetQueries } = fakeClient()
    const request = vi.fn().mockRejectedValue(new ConnectError('access changed', code))
    const watch = createLiveQueryWatch(KEY)
    subscribe(watch, client, { request })
    subscribe(watch, client, { request })
    await settle()
    expect(resetQueries).toHaveBeenCalledWith({ queryKey: KEY, exact: true })
    await vi.advanceTimersByTimeAsync(30_000)
    expect(resetQueries).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenCalledTimes(1)
  })

  it('rechecks once on return without retrying a missing feed', async () => {
    const watch = createLiveQueryWatch(KEY)
    const { client, invalidateQueries } = fakeClient()
    const request = vi.fn().mockRejectedValue(new ConnectError('old server', Code.Unimplemented))
    const options = { request, refreshIfUnavailable: true }
    const release = subscribe(watch, client, options)
    await settle()
    expect(invalidateQueries).not.toHaveBeenCalled()
    release()
    subscribe(watch, client, options)
    subscribe(watch, client, options)
    expect(request).toHaveBeenCalledOnce()
    expect(invalidateQueries).toHaveBeenCalledOnce()
  })

  it('latches denial for the generation across unmount and reacquire', async () => {
    const { client } = fakeClient()
    const request = vi.fn()
      .mockRejectedValueOnce(new ConnectError('no access', Code.PermissionDenied))
      .mockImplementation(pending)
    const onDenied = vi.fn()
    const watch = createLiveQueryWatch(KEY)

    const stop = subscribe(watch, client, { request, generation: 1, onDenied })
    await settle()
    expect(onDenied).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenCalledTimes(1)

    stop()
    const onDeniedAgain = vi.fn()
    const remount = subscribe(watch, client, {
      request,
      generation: 1,
      onDenied: onDeniedAgain,
    })
    await settle()
    expect(request).toHaveBeenCalledTimes(1)
    expect(onDeniedAgain).not.toHaveBeenCalled()

    const nextRequest = vi.fn().mockImplementation(pending)
    subscribe(watch, client, { request: nextRequest, generation: 2 })
    expect(nextRequest).toHaveBeenCalledTimes(1)
    remount()
  })

  it.each([
    ['Unimplemented', Code.Unimplemented],
    ['NotFound', Code.NotFound],
  ])('treats %s as unsupported and latches it for the generation', async (_label, code) => {
    const { client } = fakeClient()
    const request = vi.fn()
      .mockRejectedValueOnce(new ConnectError('legacy controller', code))
      .mockImplementation(pending)
    const onUnsupported = vi.fn()
    const watch = createLiveQueryWatch(KEY)

    const stop = subscribe(watch, client, { request, generation: 1, onUnsupported })
    await settle()
    expect(onUnsupported).toHaveBeenCalledTimes(1)
    expect(client.resetQueries).not.toHaveBeenCalled()
    expect(request).toHaveBeenCalledTimes(1)

    stop()
    const onUnsupportedAgain = vi.fn()
    subscribe(watch, client, { request, generation: 1, onUnsupported: onUnsupportedAgain })
    await settle()
    expect(request).toHaveBeenCalledTimes(1)
    expect(onUnsupportedAgain).not.toHaveBeenCalled()

    const nextRequest = vi.fn().mockImplementation(pending)
    subscribe(watch, client, { request: nextRequest, generation: 2 })
    expect(nextRequest).toHaveBeenCalledTimes(1)
  })

  it('delivers current state per subscription and cleans up detached subscribers', async () => {
    const { client } = fakeClient()
    const firstResponse = deferred<Cursor>()
    const secondResponse = deferred<Cursor>()
    const request = vi.fn()
      .mockImplementationOnce(() => firstResponse.promise)
      .mockImplementationOnce(() => secondResponse.promise)
      .mockImplementation(pending)
    const watch = createLiveQueryWatch(KEY)
    const firstStates: string[] = []
    const lateStates: string[] = []

    const stopFirst = subscribe(watch, client, {
      request,
      generation: 1,
      onState: (state) => firstStates.push(state),
    })
    expect(firstStates).toEqual(['connecting'])

    firstResponse.resolve({ cursor: 'c1' })
    await settle()
    expect(firstStates).toEqual(['connecting', 'live'])

    const stopLate = subscribe(watch, client, {
      request,
      generation: 1,
      onState: (state) => lateStates.push(state),
    })
    expect(request).toHaveBeenCalledTimes(2)
    expect(lateStates).toEqual(['live'])

    stopFirst()
    secondResponse.reject(new ConnectError('down', Code.Unavailable))
    await settle()
    expect(firstStates).toEqual(['connecting', 'live'])
    expect(lateStates).toEqual(['live', 'offline'])

    stopLate()
    const resumed = vi.fn()
    const stopResumed = subscribe(watch, client, {
      request,
      generation: 1,
      onState: resumed,
    })
    expect(resumed).toHaveBeenCalledTimes(1)
    expect(resumed).toHaveBeenCalledWith('connecting')
    expect(request).toHaveBeenCalledTimes(3)
    stopResumed()
  })

  it('keeps subscription state isolated across generation replacement', async () => {
    const { client } = fakeClient()
    const oldResponse = deferred<Cursor>()
    const newResponse = deferred<Cursor>()
    const oldRequest = vi.fn().mockImplementationOnce(() => oldResponse.promise).mockImplementation(pending)
    const newRequest = vi.fn().mockImplementationOnce(() => newResponse.promise).mockImplementation(pending)
    const watch = createLiveQueryWatch(KEY)
    const oldStates: string[] = []
    const newStates: string[] = []

    const stopOld = subscribe(watch, client, {
      request: oldRequest,
      generation: 1,
      onState: (state) => oldStates.push(state),
    })
    subscribe(watch, client, {
      request: newRequest,
      generation: 2,
      onState: (state) => newStates.push(state),
    })
    expect(oldStates).toEqual(['connecting'])
    expect(newStates).toEqual(['connecting'])

    oldResponse.reject(new ConnectError('denied', Code.PermissionDenied))
    await settle()
    expect(oldStates).toEqual(['connecting'])
    expect(newStates).toEqual(['connecting'])
    expect(client.resetQueries).not.toHaveBeenCalled()

    stopOld()
    newResponse.resolve({ cursor: 'c2' })
    await settle()
    expect(newStates).toEqual(['connecting', 'live'])
    expect(newRequest).toHaveBeenCalledTimes(2)
  })

  it('delivers a latched denied status to late subscribers without restarting the watch', async () => {
    const { client, invalidateQueries } = fakeClient()
    const request = vi.fn().mockRejectedValue(new ConnectError('no access', Code.PermissionDenied))
    const watch = createLiveQueryWatch(KEY)
    const early: string[] = []

    const stopEarly = subscribe(watch, client, {
      request,
      generation: 1,
      onState: (state) => early.push(state),
      refreshIfUnavailable: true,
    })
    await settle()
    expect(early).toEqual(['connecting', 'denied'])
    stopEarly()

    const late = vi.fn()
    subscribe(watch, client, {
      request,
      generation: 1,
      onState: late,
      refreshIfUnavailable: true,
    })
    expect(late).toHaveBeenCalledTimes(1)
    expect(late).toHaveBeenCalledWith('denied')
    expect(request).toHaveBeenCalledTimes(1)
    expect(invalidateQueries).toHaveBeenCalledOnce()
  })
})
