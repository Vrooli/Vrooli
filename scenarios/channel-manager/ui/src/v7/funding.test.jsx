import { renderWithProviders } from '../test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { Funding, useBilling } from './funding'
import { request } from './request'

vi.mock('./request', () => ({ request: vi.fn() }))
beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
  }
})
afterEach(() => {
  cleanup()
  sessionStorage.clear()
  vi.resetAllMocks()
})
const owner = { id: 'owner', role: 'owner', display_name: 'Studio' }
const member = { id: 'reader', role: 'member', display_name: 'Marketing' }
const accounts = {
  linked: true,
  accounts: [owner, member],
  portal: 'https://billing.example/account',
}
const summary = {
  ...accounts,
  label: 'credits',
  multiplier: 0.001,
  default_payer: true,
  usage: {
    business_account_id: 'owner',
    billing_period: '2026-12',
    tier: 'Team',
    wallet: {
      available: 4000,
      livemode: true,
      history: [
        { feature_id: 'device-control.run-review', calls: 1, credits: 1000 },
      ],
    },
    usage: { ai_credits: 1000 },
    reserved: { ai_credits: 500 },
    remaining: { ai_credits: 2500 },
    limits: { ai_credits: 4000 },
  },
}
const quote = {
  fingerprint: 'x',
  facts: {
    action: 'click',
    issue: 'missing_element',
    step: 2,
    steps: 6,
    elapsed_ms: 1400,
    locale: 'en',
  },
  output_tokens: 384,
  sources: [
    { source: 'local', max_cost_micros: 0 },
    { source: 'vrooli-credits', max_cost_micros: 50000 },
  ],
}
const result = {
  source: 'vrooli-credits',
  operation_id: 'run-id',
  model: 'Test model',
  checks: ['Check the selector'],
  hypothesis: 'Missing element',
  cost_micros: 3000,
  credits_charged: 100,
}
const jump = vi.fn()
function Screen({ enabled = true }) {
  return (
    <Funding
      billing={useBilling()}
      prefs={{ apps: { 'Device Control': enabled } }}
      jump={jump}
    />
  )
}
const click = (text) => fireEvent.click(screen.getByText(text))
const enter = (label, value) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
function startReview() {
  click('Try a cost preview')
  click('Vrooli credits')
}
function preview() {
  enter('Failed execution ID', 'execution')
  enter('Issue', 'missing_element')
  click('Preview facts and cost')
}
async function open(data = summary) {
  sessionStorage.setItem(
    'channel-manager.payer',
    data.usage.business_account_id,
  )
  request.mockResolvedValueOnce(data)
  const view = renderWithProviders(<Screen />)
  await screen.findByText('Shared balance')
  return view
}

it('links a device, rechecks membership and can cancel without saving credentials', async () => {
  request
    .mockRejectedValueOnce(Error('Unavailable'))
    .mockResolvedValueOnce({ linked: false })
  renderWithProviders(<Screen />)
  click('Sign in with Vrooli')
  await screen.findByText('Balance unavailable')
  click('Retry')
  await screen.findByText('Get sign-in code')
  const code = { code: 'CODE', url: 'https://issuer.example/auth/device' }
  request.mockResolvedValueOnce(code).mockResolvedValueOnce({ cancelled: true })
  click('Get sign-in code')
  await screen.findByText('CODE')
  click('Cancel')
  await screen.findByText('Get sign-in code')
  request.mockRejectedValueOnce(Error('Session changed'))
  click('Get sign-in code')
  await screen.findByText('Session changed')
  request
    .mockResolvedValueOnce(code)
    .mockResolvedValueOnce({ pending: true })
    .mockResolvedValueOnce({ linked: true })
    .mockResolvedValueOnce({ ...accounts, accounts: [] })
  click('Get sign-in code')
  await screen.findByText('CODE')
  click('Check approval')
  await screen.findByText(/Waiting for approval/)
  click('Check approval')
  await screen.findByText('No business accounts available')
  expect(JSON.stringify(sessionStorage)).not.toContain('CODE')
  request.mockResolvedValueOnce(accounts).mockResolvedValueOnce(summary)
  click('Refresh')
  await screen.findByText('Studio')
  click('Studio')
  await screen.findByText('Shared balance')
  expect(screen.getByText('Add credits').href).toBe(
    accounts.portal + '/credits',
  )
  click('Team')
  click('Done')
  click('Usage by service')
  expect(screen.getByText('device-control.run-review')).toBeTruthy()
  click('Done')
  click('Sign out')
  click('Stay connected')
  click('Sign out')
  click('Sign out of billing')
  expect(sessionStorage.getItem('channel-manager.payer')).toBeNull()
})

it('checks receipt scope, reserved usage and hides owner controls after switching to member', async () => {
  await open()
  click('Find a usage receipt')
  enter('Device Control reservation ID', 'hold-1')
  request
    .mockResolvedValueOnce({ receipt: { business_account_id: 'reader' } })
    .mockResolvedValueOnce({
      receipt: {
        business_account_id: 'owner',
        reservation_id: 'hold-1',
        provider: 'Provider',
        model: 'Assistant',
        status: 'settled',
        browser_actions: 4,
        credits_charged: 20,
      },
    })
  click('Find receipt')
  await screen.findByText('This receipt could not be verified.')
  click('Find receipt')
  await screen.findByText('settled')
  fireEvent.click(screen.getByLabelText('Close'))
  request
    .mockResolvedValueOnce(accounts)
    .mockResolvedValueOnce({
      ...summary,
      usage: {
        ...summary.usage,
        business_account_id: 'reader',
        limits: { ai_credits: -1 },
        wallet: null,
      },
    })
  click('Switch account')
  await screen.findByText('Marketing')
  click('Marketing')
  await screen.findByText('Unlimited')
  expect(screen.queryByText('Manage billing')).toBeNull()
  startReview()
  expect(screen.getByText(/only charge the linked owner/)).toBeTruthy()
})

it('blocks unavailable service or missing account and supports changing execution before a local run', async () => {
  const view = renderWithProviders(<Screen enabled={false} />)
  startReview()
  click('Manage integrations')
  expect(jump).toHaveBeenCalledWith('integrations')
  view.rerender(<Screen enabled />)
  expect(screen.getByText(/Choose a verified business account/)).toBeTruthy()
  click('Scripted')
  click('Done')
  click('Try a cost preview')
  click('Local AI')
  request
    .mockResolvedValueOnce({ ...quote, sources: [] })
    .mockResolvedValueOnce(quote)
    .mockResolvedValueOnce({ ...result, source: 'local' })
  preview()
  await screen.findByText(/This source is unavailable/)
  click('Change execution')
  preview()
  await screen.findByText('Run local review')
  click('Run local review')
  await screen.findByText('Check the selector')
  const body = JSON.parse(request.mock.calls.at(-1)[1].body)
  expect(body.source).toBe('local')
  expect(body.expected_payer).toBeUndefined()
  click('Done')
})

it('recovers an interrupted paid review using the same operation ID without approving a second request', async () => {
  const mounted = await open()
  startReview()
  request
    .mockResolvedValueOnce(quote)
    .mockRejectedValueOnce(Error('Unknown outcome'))
  preview()
  await screen.findByText(/Approve one request/)
  expect(request).toHaveBeenCalledTimes(2)
  click(/Approve one request/)
  await screen.findByText('Unknown outcome')
  const sent = JSON.parse(request.mock.calls.at(-1)[1].body)
  expect(sent).toMatchObject({
    source: 'vrooli-credits',
    action: 'run',
    approved: true,
    expected_payer: 'owner',
    max_cost_micros: 50000,
  })
  mounted.unmount()
  await open()
  click('Try a cost preview')
  expect(screen.queryByText(/Approve one request/)).toBeNull()
  request.mockResolvedValueOnce({ ...result, operation_id: sent.operation_id })
  click('Check receipt')
  await screen.findByText('Check the selector')
  expect(JSON.parse(request.mock.calls.at(-1)[1].body)).toEqual({
    ...sent,
    action: 'receipt',
    approved: false,
  })
  request.mockResolvedValueOnce(summary)
  click('Done')
  await screen.findByText('Shared balance')
  click('Try a cost preview')
  expect(screen.getByText('Last operation')).toBeTruthy()
})

it('clears a rejected approval and displays unconfirmed revocation and missing usage', async () => {
  await open()
  startReview()
  request
    .mockResolvedValueOnce(quote)
    .mockRejectedValueOnce(Object.assign(Error('Denied'), { status: 403 }))
  preview()
  await screen.findByText(/Approve one request/)
  click(/Approve one request/)
  await screen.findByText('Denied')
  request
    .mockResolvedValueOnce(quote)
    .mockResolvedValueOnce({
      ...result,
      cost_micros: null,
      consent_warning: true,
    })
  preview()
  await screen.findByText(/Approve one request/)
  click(/Approve one request/)
  await screen.findByText('Unreported')
  expect(screen.getByText(/withdrawal could not/)).toBeTruthy()
})

it('blocks empty spending capacity and rejects a changed membership response', async () => {
  await open({
    ...summary,
    usage: { ...summary.usage, remaining: { ai_credits: 0 } },
  })
  startReview()
  expect(screen.getByText(/Check the available balance/)).toBeTruthy()
  fireEvent.click(screen.getByLabelText('Close'))
  request.mockResolvedValueOnce({ ...summary, accounts: [member] })
  fireEvent(document, new Event('visibilitychange'))
  await waitFor(() =>
    expect(screen.getByText('Balance unavailable')).toBeTruthy(),
  )
  expect(screen.queryByText('Shared balance')).toBeNull()
})
