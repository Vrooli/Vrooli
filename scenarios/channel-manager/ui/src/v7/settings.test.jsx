import {renderWithProviders} from "../test-utils";
import { afterEach, expect, it, vi } from 'vitest'
import {
  cleanup,
  fireEvent,
  renderHook,
  screen,
  act,
  waitFor,
} from '@testing-library/react'
import { Preferences, defaults } from './preferences'
import { Alerts } from './alerts'
import { ConnectionDetail } from './connections'
import { useBilling } from './funding'
import { request } from './request'

vi.mock('./request', () => ({ request: vi.fn() }))
afterEach(() => {
  cleanup()
  sessionStorage.clear()
  vi.resetAllMocks()
  vi.unstubAllGlobals()
})

const s = {
  accounts: [{ p: 'X', h: '@public' }],
  posts: [],
  logs: [],
  name: 'Launch',
}
const props = () => ({
  prefs: defaults(),
  s,
  save: vi.fn(),
  flash: vi.fn(),
  navigation: () => null,
  previous: 'Today',
  jump: vi.fn(),
})

it('renders every settings destination with an empty workspace and searchable navigation', async () => {
  vi.stubGlobal('scrollTo', vi.fn())
  request.mockResolvedValue({ preferences: [] })
  const args = props()
  const { rerender } = renderWithProviders(<Preferences {...args} section="home" />)
  fireEvent.change(screen.getByLabelText('Search settings'), {
    target: { value: 'receipt' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Plan & credits' }))
  expect(args.jump).toHaveBeenCalledWith('billing')
  for (const section of [
    'billing',
    'appearance',
    'privacy',
    'publishing',
    'profile',
    'integrations',
    'notifications',
  ]) {
    rerender(<Preferences {...args} section={section} />)
    expect(screen.getByRole('heading', { level: 1 })).toBeTruthy()
  }
  await waitFor(() =>
    expect(
      screen.getByRole('switch', { name: 'Post approvals' }).disabled,
    ).toBe(false),
  )
})

it('keeps the saved delivery rule after a rejected update and retries only that category', async () => {
  const rule = {
    category: 'review',
    enabled: false,
    min_urgency: 'high',
    channel_override: 'push',
  }
  request
    .mockResolvedValueOnce({ preferences: [rule] })
    .mockResolvedValueOnce({ url: '' })
    .mockRejectedValueOnce(Error('Recipient offline'))
    .mockResolvedValueOnce({})
  renderWithProviders(<Alerts {...props()} />)
  const toggle = screen.getByRole('switch', { name: 'Post approvals' })
  await waitFor(() => expect(toggle.disabled).toBe(false))
  fireEvent.click(toggle)
  await screen.findByText('Recipient offline')
  expect(toggle.getAttribute('aria-checked')).toBe('false')
  fireEvent.click(screen.getByText('Retry'))
  await waitFor(() => expect(toggle.getAttribute('aria-checked')).toBe('true'))
  expect(JSON.parse(request.mock.calls.at(-1)[1].body)).toEqual({
    ...rule,
    enabled: true,
  })
})

it('hides billing on account change, ignores a late owner response, and keeps balances out of storage', async () => {
  let resolve
  request.mockImplementationOnce(
    () =>
      new Promise((done) => {
        resolve = done
      }),
  )
  const member = {
    linked: true,
    accounts: [{ id: 'b', role: 'member', display_name: 'Member' }],
    usage: { business_account_id: 'b', wallet: { available: 2500 } },
    multiplier: 0.001,
  }
  request.mockResolvedValueOnce(member)
  const { result } = renderHook(useBilling)
  act(() => result.current.select('a'))
  act(() => result.current.select('b'))
  expect(result.current.info.amount).toBe('—')
  await waitFor(() => expect(result.current.info.amount).toBe('2.5'))
  await act(async () =>
    resolve({
      ...member,
      accounts: [{ id: 'a', role: 'owner' }],
      usage: { business_account_id: 'a', wallet: { available: 90000 } },
    }),
  )
  expect(result.current.info.who).toBe('Member')
  expect(JSON.stringify(sessionStorage)).not.toContain('2500')
  act(() => result.current.select(null))
  expect(result.current.info.amount).toBe('Signed out')
})

it('requires a successful health check before enabling and disconnects dependent mail without changing drafts', async () => {
  request.mockResolvedValue({ ready: false })
  const args = props()
  const { rerender } = renderWithProviders(
    <ConnectionDetail {...args} name="Secrets Manager" />,
  )
  await screen.findByText(/Service unavailable/)
  expect(
    screen.getByRole('button', { name: 'Connect Secrets Manager' }).disabled,
  ).toBe(true)
  const apps = {
    ...args.prefs.apps,
    'Secrets Manager': true,
    'Vrooli Mail': true,
  }
  rerender(
    <ConnectionDetail
      {...args}
      prefs={{ ...args.prefs, apps }}
      name="Secrets Manager"
    />,
  )
  fireEvent.click(
    screen.getByRole('button', { name: 'Disconnect Secrets Manager' }),
  )
  fireEvent.click(screen.getByRole('button', { name: 'Confirm disconnect' }))
  expect(args.save.mock.calls[0][0]).toEqual({ apps: args.prefs.apps })
})

it('changes the operator profile without writing the avatar or public handle into workspace preferences', () => {
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false }
  vi.stubGlobal('scrollTo', vi.fn())
  const args = props()
  renderWithProviders(<Preferences {...args} section="profile" />)
  fireEvent.click(screen.getByText('Edit profile'))
  fireEvent.change(screen.getByLabelText('Display name'), {
    target: { value: 'Casey Smith' },
  })
  fireEvent.change(screen.getByLabelText('Local time zone'), {
    target: { value: 'Asia/Tokyo' },
  })
  fireEvent.click(screen.getByText('Save profile'))
  expect(args.save.mock.calls[0][0]).toEqual({
    name: 'Casey Smith',
    zone: 'Asia/Tokyo',
    colour: 0,
  })
  expect(screen.getByText('@public')).toBeTruthy()
})
