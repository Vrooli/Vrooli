import { focusManager, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
import { useSupport } from './useSupport'

const GRANT = 'prompt-manager.supporter-grant.v1'

function wrapper({ children }: { children: ReactNode }) {
  return <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>
}

const answer = (supporter: boolean, signedIn = true) => Response.json({ supporter, through: supporter ? 'support' : '', signedIn })

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  focusManager.setFocused(undefined)
  localStorage.removeItem(GRANT)
})

it('sees a payment and a refund recorded by another app when the page regains focus', async () => {
  let paid = true
  const fetch = vi.fn().mockImplementation(() => Promise.resolve(answer(paid)))
  vi.stubGlobal('fetch', fetch)
  const { result } = renderHook(useSupport, { wrapper })
  await waitFor(() => expect(result.current.supporter).toBe(true))
  for (const value of [false, true]) {
    paid = value
    act(() => {
      focusManager.setFocused(false)
      focusManager.setFocused(true)
    })
    await waitFor(() => expect(result.current.supporter).toBe(value))
  }
})

it('honors a confirmed refund even when an old browser grant cannot be removed', async () => {
  localStorage.setItem(GRANT, 'true')
  vi.spyOn(localStorage, 'removeItem').mockImplementation(() => { throw new Error('read only') })
  vi.stubGlobal('fetch', vi.fn().mockImplementation(() => Promise.resolve(answer(false))))
  const { result } = renderHook(useSupport, { wrapper })
  await act(async () => { await expect(result.current.check()).resolves.toMatchObject({ supporter: false, through: '' }) })
  expect(localStorage.getItem(GRANT)).toBe('true')
})

it('reads the shared record from its own API', async () => {
  const fetch = vi.fn().mockResolvedValue(answer(true))
  vi.stubGlobal('fetch', fetch)
  const { result } = renderHook(useSupport, { wrapper })
  await waitFor(() => expect(result.current.supporter).toBe(true))
  expect(fetch.mock.calls.map(([url, init]) => [String(url).endsWith('/account/support'), init.method])).toEqual([[true, 'GET']])
})

it('does not turn an ambiguous response into proof of support', async () => {
  vi.stubGlobal('fetch', vi.fn().mockImplementation(() => Promise.resolve(Response.json({ supporter: true, signedIn: true, through: '' }))))
  const { result } = renderHook(useSupport, { wrapper })
  await expect(result.current.check()).rejects.toThrow('Support status unavailable')
  expect(result.current.supporter).toBe(false)
})

it('drops an old browser grant once the website has answered', async () => {
  localStorage.setItem(GRANT, 'true')
  const fetch = vi.fn().mockResolvedValue(answer(false))
  vi.stubGlobal('fetch', fetch)
  const { result } = renderHook(useSupport, { wrapper })
  await waitFor(() => expect(localStorage.getItem(GRANT)).toBeNull())
  expect(result.current.supporter).toBe(false)
  expect(fetch.mock.calls.map(([, init]) => init.method)).toEqual(['POST'])
})

it.each([['signed out', (_method: string) => answer(false, false)], ['offline', (method: string) => method === 'POST' ? new Response(null, { status: 503 }) : answer(false)]])(
  'keeps what an old browser grant opened while the website cannot be asked: %s', async (_, response) => {
    localStorage.setItem(GRANT, 'true')
    const fetch = vi.fn().mockImplementation((_url: string, init: RequestInit) => Promise.resolve(response(String(init.method))))
    vi.stubGlobal('fetch', fetch)
    const { result } = renderHook(useSupport, { wrapper })
    await waitFor(() => expect(result.current.supporter).toBe(true))
    expect(localStorage.getItem(GRANT)).toBe('true')
  })
