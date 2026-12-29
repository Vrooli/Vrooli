import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { LocalAccount } from './LocalAccount'
import { ProfileContext, type LocalProfile } from './localProfile'

function settings(scope: string, kind: LocalProfile['kind'] = 'operator') {
  return <ProfileContext.Provider value={{ profile:{ scope, kind, storage:localStorage, expiresAt:0 }, refresh:vi.fn() }}>
    <LocalAccount />
  </ProfileContext.Provider>
}

const connected = () => Response.json({ status:'connected', expires_at:new Date(Date.now()+60000).toISOString(),
  summary:{plan_tier:'Studio', subscription_state:'SUBSCRIPTION_STATE_PAST_DUE', balance_credits:'110',
    display_credits_label:'credits', display_credits_multiplier:0.1} })

afterEach(() => {
  vi.unstubAllGlobals()
})

it('never asks for a plan for a shared device and drops the old plan on operator switch', async () => {
  const fetch = vi.fn().mockResolvedValueOnce(connected()).mockResolvedValueOnce(new Response(null,{status:404}))
  vi.stubGlobal('fetch',fetch)
  const page = render(settings('shared','device'))
  expect(fetch).not.toHaveBeenCalled()
  page.rerender(settings('a'))
  await screen.findByText('11 credits')
  expect(screen.getByText('past due')).toBeVisible()
  page.rerender(settings('b'))
  expect(screen.queryByText('Studio')).toBeNull()
  await screen.findByText(/isn’t enabled here/)
  expect(screen.queryByText('Sign in to Vrooli')).toBeNull()
})

it('requires confirmation and retries an uncertain disconnect without beginning another sign-in', async () => {
  const fetch = vi.fn().mockResolvedValueOnce(connected()).mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce(Response.json({status:'disconnected'}))
  vi.stubGlobal('fetch',fetch)
  render(settings('a'))
  fireEvent.click(await screen.findByText('Disconnect'))
  expect(fetch).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByText('Confirm disconnect'))
  await screen.findByRole('alert')
  expect(screen.queryByText('Studio')).toBeNull()
  fireEvent.click(screen.getByText('Retry disconnect'))
  await screen.findByText('Sign in to Vrooli')
  expect(fetch.mock.calls.map(([,init]) => init.body)).toEqual(
    ['resume','disconnect','disconnect'].map(action => JSON.stringify({workspace:'prompt-manager',action})))
})

it.each(['revoked','denied','expired'])('offers a fresh sign-in after %s without automatically starting one',async status => {
  const fetch = vi.fn().mockResolvedValueOnce(Response.json({status}))
  vi.stubGlobal('fetch',fetch)
  render(settings('a'))
  await screen.findByText('Sign in to Vrooli')
  expect(fetch).toHaveBeenCalledTimes(1)
})

it('says so when the account supports Vrooli', async () => {
  const fetch = vi.fn().mockResolvedValueOnce(Response.json({
    status: 'connected', expires_at: new Date(Date.now() + 60000).toISOString(),
    summary: {
      plan_tier: 'free', subscription_state: 'SUBSCRIPTION_STATE_INACTIVE', balance_credits: '0',
      display_credits_label: 'credits', display_credits_multiplier: 0.1, supporter: true,
    },
  }))
  vi.stubGlobal('fetch', fetch)
  render(settings('receipt'))
  expect(await screen.findByText('You support Vrooli')).toBeVisible()
})

function report() {
  const link = screen.getByText('Download report').closest('a')
  const href = link?.getAttribute('href') ?? ''
  expect(href).toMatch(/^data:application\/json;charset=utf-8,/)
  const contents = decodeURIComponent(href.slice(href.indexOf(',') + 1))
  expect(link?.previousElementSibling?.textContent).toBe(contents)
  return JSON.parse(contents) as unknown
}

it('exports only the reviewed state, including an uncertain disconnect, without a second lookup', async () => {
  const fetch = vi.fn().mockResolvedValueOnce(connected()).mockRejectedValueOnce(new Error('sensitive request detail'))
  vi.stubGlobal('fetch',fetch)
  const page = render(settings('operator-secret'))
  await screen.findByText('11 credits')
  const expected = { schema:'prompt-manager.support/v1', area:'account', status:'connected', profile:'operator', shortcuts:'browser' }
  expect(report()).toEqual(expected)
  expect(fetch).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByText('Disconnect'))
  fireEvent.click(screen.getByText('Confirm disconnect'))
  await screen.findByRole('alert')
  expect(report()).toEqual({ ...expected, status:'disconnect_unconfirmed' })
  expect(fetch).toHaveBeenCalledTimes(2)
  page.rerender(settings('shared','device'))
  expect(report()).toEqual({ ...expected, area:'profile', profile:'device', status:'device_only' })
  page.rerender(<ProfileContext.Provider value={{ error:true, refresh:vi.fn() }}><LocalAccount /></ProfileContext.Provider>)
  expect(report()).toEqual({ ...expected, area:'profile', profile:'unverified', status:'unavailable', shortcuts:'unknown' })
  expect(fetch).toHaveBeenCalledTimes(2)
})
