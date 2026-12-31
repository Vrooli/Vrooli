import {
  beforeEach,
  afterAll,
  beforeAll,
  afterEach,
  it,
  vi,
  expect,
} from 'vitest'
import {
  act,
  cleanup,
  fireEvent,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { renderWithProviders } from '../test-utils'
import { defaults, Preferences } from './preferences'
import { Alerts, effectiveAlerts } from './alerts'
import { Integrations, MissingApp, ConnectionDetail } from './connections'
import { request } from './request'

vi.mock('./request', () => ({ request: vi.fn() }))
const base = () => ({
  active: true,
  idx: 0,
  previous: 'Profile',
  navigation: () => null,
  save: vi.fn(),
  patch: vi.fn(),
  jump: vi.fn(),
  visit: vi.fn(),
  leave: vi.fn(),
  flash: vi.fn(),
  open: vi.fn(),
  showProfile: vi.fn(),
  dismiss: vi.fn(),
  s: {
    name: 'Launch',
    accounts: [
      { p: 'LinkedIn', h: 'Team', mode: 'Ready' },
      { p: 'Instagram', h: '@art', mode: 'Ready' },
    ],
    logs: [['Schedule paused', 'Owner']],
    posts: [
      { id: 1, a: 0, name: 'Welcome', st: 'Review' },
      {
        id: 2,
        a: 1,
        name: 'Friday release',
        st: 'Scheduled',
        released: 'asset-01',
        d: '2027-01-01',
      },
    ],
  },
  prefs: { ...defaults(), deliverAlerts: true, zone: 'UTC' },
})
const button = (name) => screen.getByRole('button', { name })
const click = (name) => fireEvent.click(button(name))
const control = (name) => screen.getByRole('switch', { name })
const change = (label, value) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
const key = (key, target = window) => fireEvent.keyDown(target, { key })
const dialog = () => screen.getByRole('dialog')
const photo = (...files) =>
  fireEvent.change(screen.getByLabelText('Choose profile photo'), {
    target: { files },
  })

// JSDOM lacks native modal methods. Restore any environment-owned
// shims, including the shared canvas stub, after these fixtures run.
const originalDialog = Object.getOwnPropertyDescriptors(
  HTMLDialogElement.prototype,
)
const restorations = []
function replaceMethod(target, key, method) {
  const original = Object.getOwnPropertyDescriptor(target, key)
  Object.defineProperty(target, key, {
    configurable: true,
    writable: true,
    value: method,
  })
  restorations.push(() => Object.defineProperty(target, key, original))
}
beforeEach(() => {
  vi.stubGlobal('scrollTo', vi.fn())
})
beforeAll(() => {
  for (const [method, value] of [
    ['showModal', true],
    ['close', false],
  ]) {
    Object.defineProperty(HTMLDialogElement.prototype, method, {
      configurable: true,
      writable: true,
      value: function () {
        this.open = value
      },
    })
  }
})
afterEach(() => {
  cleanup()
  while (restorations.length) restorations.pop()()
  vi.unstubAllGlobals()
  request.mockReset()
  localStorage.clear()
})
afterAll(() => {
  for (const method of ['showModal', 'close']) {
    if (originalDialog[method])
      Object.defineProperty(
        HTMLDialogElement.prototype,
        method,
        originalDialog[method],
      )
    else delete HTMLDialogElement.prototype[method]
  }
})

it('navigates from search and clears it before leaving Settings', () => {
  const args = base()
  const { rerender } = renderWithProviders(
    <Preferences {...args} section="home" />,
  )
  const input = screen.getByLabelText('Search settings')
  Object.defineProperty(input, 'offsetWidth', { value: 200 })
  key('/')
  expect(document.activeElement).toBe(input)
  change('Search settings', 'unmatched')
  expect(screen.getByText('No matching settings')).toBeTruthy()
  fireEvent.click(screen.getByText('Clear search'))
  change('Search settings', 'agent manager')
  key('Enter', input)
  expect(args.jump).toHaveBeenCalledWith('integrations')
  change('Search settings', 'profile')
  click('Clear search')
  expect(document.activeElement).toBe(input)
  change('Search settings', 'profile')
  key('Escape')
  expect(input.value).toBe('')
  expect(args.leave).not.toHaveBeenCalled()
  click(/Social accounts/)
  expect(args.jump).toHaveBeenLastCalledWith('publishing')
  click('Appearance')
  expect(args.jump).toHaveBeenLastCalledWith('appearance')
  key('Escape')
  expect(args.leave).toHaveBeenCalledOnce()
  rerender(<Preferences {...args} section="appearance" />)
  click(/Local operator/)
  click('My profile')
  expect(args.jump).toHaveBeenLastCalledWith('profile')
  click('All settings')
  expect(args.jump).toHaveBeenLastCalledWith('home')
  click('Back to LinkedIn')
  expect(args.leave).toHaveBeenCalledTimes(2)
})

it('opens the profile editor from the overview and validates private changes before saving', () => {
  const args = base()
  const { rerender } = renderWithProviders(
    <Preferences {...args} section="home" />,
  )
  click('Edit profile')
  rerender(<Preferences {...args} section="profile" />)
  key('Escape')
  expect(args.leave).not.toHaveBeenCalled()
  change('Display name', '   ')
  expect(button('Save profile').disabled).toBe(true)
  key('Enter', screen.getByLabelText('Display name'))
  expect(args.save).not.toHaveBeenCalled()
  change('Display name', '  Erin Lee ')
  change('Local time zone', 'Asia/Tokyo')
  click('Green')
  click('Add photo')
  photo()
  photo(new File(['bad'], 'not-image.txt', { type: 'text/plain' }))
  expect(screen.getByRole('alert').textContent).toMatch(/3 MB/)
  click('Save profile')
  expect(args.save).toHaveBeenCalledWith(
    { name: 'Erin Lee', colour: 1, zone: 'Asia/Tokyo' },
    'Updated local profile',
  )
  click(/@art/)
  expect(args.showProfile).toHaveBeenCalledWith(1)
  click(/Business account/)
  expect(args.jump).toHaveBeenLastCalledWith('billing')
  click(/Planner uses this time zone/)
  click('Close')
  expect(screen.queryByRole('dialog')).toBeNull()
})

it('crops a valid image to a local avatar without saving the file to the workspace', async () => {
  const args = base()
  const drawImage = vi.fn()
  vi.stubGlobal(
    'Image',
    class {
      width = 320
      height = 240
      decode() {
        return Promise.resolve()
      }
    },
  )
  replaceMethod(HTMLCanvasElement.prototype, 'getContext', () => ({
    drawImage,
  }))
  replaceMethod(
    HTMLCanvasElement.prototype,
    'toDataURL',
    () => 'data:image/webp;base64,AA==',
  )
  renderWithProviders(<Preferences {...args} section="profile" />)
  click('Edit profile')
  photo(new File(['bytes'], 'pic.png', { type: 'image/png' }))
  await screen.findByText('Change photo')
  expect(drawImage).toHaveBeenCalledWith(
    expect.anything(),
    40,
    0,
    240,
    240,
    0,
    0,
    256,
    256,
  )
  click('Save profile')
  expect(localStorage.getItem('channel-manager.avatar')).toBe(
    'data:image/webp;base64,AA==',
  )
  expect(JSON.stringify(args.save.mock.calls)).not.toContain('data:image')
  click('Edit profile')
  click('Use initials')
  click('Save profile')
  expect(localStorage.getItem('channel-manager.avatar')).toBeNull()
})

it('keeps a profile open after storage or image decoding failures', async () => {
  localStorage.setItem('channel-manager.avatar', 'data:image/png;base64,AA==')
  const args = base()
  renderWithProviders(<Preferences {...args} section="profile" />)
  click('Edit profile')
  click('Use initials')
  replaceMethod(Storage.prototype, 'removeItem', () => {
    throw Error('disabled')
  })
  click('Save profile')
  expect(screen.getByRole('alert').textContent).toMatch(/local storage/)
  expect(args.save).not.toHaveBeenCalled()
  vi.stubGlobal(
    'Image',
    class {
      decode() {
        return Promise.reject(Error('bad'))
      }
    },
  )
  photo(new File(['bad'], 'photo.jpg', { type: 'image/jpeg' }))
  await screen.findByText(/Could not read this image/)
  vi.stubGlobal(
    'FileReader',
    class {
      readAsDataURL() {
        this.onerror()
      }
    },
  )
  photo(new File(['bad'], 'photo.jpg', { type: 'image/jpeg' }))
  await screen.findByText(/Could not read this file/)
})

it('provides an account setup route when no public profile or local storage exists', () => {
  const args = base()
  replaceMethod(Storage.prototype, 'getItem', () => {
    throw Error('disabled')
  })
  args.s.accounts = []
  renderWithProviders(<Preferences {...args} section="profile" />)
  click(/Add a channel/)
  expect(args.jump).toHaveBeenCalledWith('publishing')
  expect(button('Back to Channels')).toBeTruthy()
})

it('changes theme and motion independently', () => {
  const args = base()
  renderWithProviders(<Preferences {...args} section="appearance" />)
  expect(button('Light').getAttribute('aria-pressed')).toBe('true')
  click('Dark')
  click('System')
  fireEvent.click(control('Reduce motion'))
  expect(args.save.mock.calls).toEqual([
    [{ theme: 'Dark' }],
    [{ theme: 'System' }],
    [{ still: true }],
  ])
})

it('checks affected reminders before pausing and resuming and keeps spacing changes separate', () => {
  const args = base()
  const { rerender } = renderWithProviders(
    <Preferences {...args} section="publishing" />,
  )
  change('Minimum gap', '90')
  expect(args.save).toHaveBeenCalledWith({ gap: 90 }, expect.any(String))
  click(/Check reminders/)
  expect(args.visit).toHaveBeenCalledWith('Planner')
  click(/Agent permissions/)
  click('Add account')
  click(/@art/)
  expect(args.open.mock.calls).toEqual([['access'], ['add'], ['account', 1]])
  click('Pause schedule')
  expect(within(dialog()).getByText('Friday release')).toBeTruthy()
  expect(within(dialog()).queryByText('Welcome')).toBeNull()
  click('Close')
  expect(args.patch).not.toHaveBeenCalled()
  click('Pause schedule')
  click('Confirm pause')
  expect(args.patch).toHaveBeenCalledWith({ paused: true }, 'Schedule paused')
  rerender(
    <Preferences
      {...args}
      s={{ ...args.s, paused: true }}
      section="publishing"
    />,
  )
  click('Resume schedule')
  click('Confirm resume')
  expect(args.patch).toHaveBeenLastCalledWith(
    { paused: false },
    'Schedule resumed',
  )
})

it('connects privacy controls and limits recent changes to the newest five', () => {
  const args = base()
  args.s.logs = Array.from({ length: 6 }, (_, i) => ['Change ' + i, 'Time'])
  const { rerender } = renderWithProviders(
    <Preferences {...args} section="privacy" />,
  )
  expect(screen.getByText('Change 4')).toBeTruthy()
  expect(screen.queryByText('Change 5')).toBeNull()
  click(/Browser access/)
  click(/Connected services/)
  click(/Business account/)
  click('All activity')
  expect(args.open).toHaveBeenCalledWith('access')
  expect(args.jump.mock.calls).toEqual([['integrations'], ['billing']])
  expect(args.visit).toHaveBeenCalledWith('Activity')
  rerender(
    <Preferences {...args} s={{ ...args.s, logs: [] }} section="privacy" />,
  )
  expect(screen.getByText('Changes will appear here.')).toBeTruthy()
})

it('filters by integration status and opens the right recovery or settings route', () => {
  const args = base()
  args.prefs.apps['Agent Manager'] = true
  const { rerender } = renderWithProviders(<Integrations {...args} />)
  click('Enabled')
  click('Agent Manager')
  expect(args.open).toHaveBeenCalledWith('integrate', 'Agent Manager')
  click('Available')
  change('Filter integrations', 'Agent Manager')
  expect(screen.getByText('No matching apps')).toBeTruthy()
  click('Show all')
  click(/Social accounts/)
  click(/Notification Hub/)
  expect(args.jump.mock.calls).toEqual([['publishing'], ['notifications']])
  rerender(<MissingApp {...args} name="Content Desk" />)
  click('Review Content Desk')
  expect(args.open).toHaveBeenLastCalledWith('integrate', 'Content Desk')
})

it('requires a health check and consent and preserves unrelated integrations', async () => {
  const args = base()
  args.prefs.apps['Content Desk'] = true
  request
    .mockRejectedValueOnce(Error('offline'))
    .mockResolvedValueOnce({
      ready: true,
      url: 'https://studio.example/assets',
    })
  const { rerender } = renderWithProviders(
    <ConnectionDetail {...args} name="Asset Studio" />,
  )
  await screen.findByText(/Service unavailable/)
  expect(button('Connect Asset Studio').disabled).toBe(true)
  expect(screen.getByText(/1 scheduled posts/)).toBeTruthy()
  click('Test connection')
  await screen.findByText('Open Asset Studio')
  expect(screen.getByRole('link').href).toBe('https://studio.example/assets')
  click('Connect Asset Studio')
  click('Cancel')
  expect(args.save).not.toHaveBeenCalled()
  click('Connect Asset Studio')
  click('Confirm connection')
  const saved = args.save.mock.calls[0][0]
  expect(saved.apps).toEqual({ ...args.prefs.apps, 'Asset Studio': true })
  rerender(
    <ConnectionDetail
      {...args}
      prefs={{ ...args.prefs, ...saved }}
      name="Asset Studio"
    />,
  )
  expect(screen.getByText(/Asset Studio enabled/)).toBeTruthy()
  click('Done')
  expect(args.dismiss).toHaveBeenCalledOnce()
})

it('keeps mail disabled until secrets are available, and shows separate browser approval', async () => {
  const args = base()
  request.mockResolvedValue({ ready: true })
  const { rerender } = renderWithProviders(
    <ConnectionDetail {...args} name="Vrooli Mail" />,
  )
  await screen.findByText(/responded to a health check/)
  expect(button('Connect Vrooli Mail').disabled).toBe(true)
  rerender(<ConnectionDetail {...args} name="Device Control" />)
  await screen.findByText(/responded to a health check/)
  expect(screen.getByText(/paid browser usage/)).toBeTruthy()
  expect(screen.getByText(/never approves/)).toBeTruthy()
})

it('revokes mail together with Secrets Manager and waits for confirmation', async () => {
  const args = base()
  args.prefs.apps['Secrets Manager'] = true
  args.prefs.apps['Vrooli Mail'] = true
  request.mockResolvedValue({ ready: false })
  const { rerender } = renderWithProviders(
    <ConnectionDetail {...args} name="Secrets Manager" />,
  )
  await screen.findByText(/Service unavailable/)
  click('Disconnect Secrets Manager')
  expect(screen.getByText(/Vrooli Mail will disconnect/)).toBeTruthy()
  expect(args.save).not.toHaveBeenCalled()
  click('Confirm disconnect')
  const saved = args.save.mock.calls[0][0]
  expect(saved.apps).toEqual(defaults().apps)
  rerender(
    <ConnectionDetail
      {...args}
      name="Secrets Manager"
      prefs={{ ...args.prefs, ...saved }}
    />,
  )
  expect(screen.getByText(/Secrets Manager disconnected/)).toBeTruthy()
})

it('ignores a slow image decode after the operator replaces the selection', async () => {
  let finish
  const slow = new Promise((resolve) => {
    finish = resolve
  })
  const decode = vi.fn().mockReturnValueOnce(slow).mockResolvedValueOnce()
  vi.stubGlobal(
    'Image',
    class {
      width = 320
      height = 240
      decode = decode
    },
  )
  const drawImage = vi.fn()
  replaceMethod(HTMLCanvasElement.prototype, 'getContext', () => ({
    drawImage,
  }))
  replaceMethod(
    HTMLCanvasElement.prototype,
    'toDataURL',
    () => 'data:image/webp;base64,AA==',
  )
  renderWithProviders(<Preferences {...base()} section="profile" />)
  click('Edit profile')
  photo(new File(['first'], 'first.png', { type: 'image/png' }))
  await waitFor(() => expect(decode).toHaveBeenCalledOnce())
  photo(new File(['second'], 'second.png', { type: 'image/png' }))
  await screen.findByText('Change photo')
  await act(async () => finish())
  expect(drawImage).toHaveBeenCalledOnce()
  click('Save profile')
})

it('prefers category settings over inherited channel and urgency defaults', () => {
  const effective = effectiveAlerts([
    {
      category: '',
      enabled: false,
      min_urgency: 'high',
      channel_override: 'push',
    },
    { category: 'review', enabled: true },
  ])
  expect(effective.enabled).toEqual(['review'])
  expect(effective.minimum.review).toBe('low')
  expect(effective.minimum.replies).toBe('high')
  expect(effective.channels.replies).toBe('push')
  expect(effective.channels.review).toBe('')
})

const hubURL = 'https://hub.example/'
const category = 'Post approvals'
const waitForRules = () =>
  waitFor(() => expect(control(category).disabled).toBe(false))
const writes = () =>
  request.mock.calls
    .filter(([, opts]) => opts?.method === 'PUT')
    .map(([, opts]) => JSON.parse(opts.body))
it('previews delivery outcomes and saves only the relevant rule and channel override', async () => {
  const args = base()
  request
    .mockResolvedValueOnce({
      preferences: [
        {
          category: 'review',
          enabled: true,
          min_urgency: 'low',
          channel_override: 'push',
        },
      ],
    })
    .mockResolvedValueOnce({ url: hubURL })
    .mockResolvedValue({})
  const { rerender } = renderWithProviders(<Alerts {...args} />)
  expect(screen.getByText('Checking preferences…')).toBeTruthy()
  await waitForRules()
  expect(screen.getByText('Review “Welcome” for LinkedIn.')).toBeTruthy()
  expect(screen.getByText('Included in your alerts')).toBeTruthy()
  click('Previous example')
  expect(screen.getByText('Approaching your credit limit')).toBeTruthy()
  click('Next example')
  change('Post approvals minimum urgency', 'critical')
  await screen.findByText('Muted · Requires critical urgency')
  expect(writes()).toEqual([
    {
      category: 'review',
      enabled: true,
      min_urgency: 'critical',
      channel_override: 'push',
    },
  ])
  fireEvent.click(control(category))
  await screen.findByText('Muted · Category is off')
  expect(screen.getByLabelText('Post approvals minimum urgency').disabled).toBe(
    true,
  )
  expect(args.flash).toHaveBeenLastCalledWith('Post approvals · Off')
  fireEvent.click(control(category))
  await waitForRules()
  expect(args.flash).toHaveBeenLastCalledWith('Post approvals · On')
  click(/Devices & quiet hours/)
  expect(within(dialog()).getByRole('link').href).toBe(hubURL)
  click('Close')
  fireEvent.click(control('Workspace alerts'))
  expect(args.save).toHaveBeenLastCalledWith(
    { deliverAlerts: false },
    'Paused workspace alerts',
  )
  rerender(<Alerts {...args} prefs={{ ...args.prefs, deliverAlerts: false }} />)
  expect(screen.getByText('Preview · Workspace alerts paused')).toBeTruthy()
  fireEvent.click(control('Workspace alerts'))
  expect(args.save).toHaveBeenLastCalledWith(
    { deliverAlerts: true },
    'Enabled workspace alerts',
  )
  expect(writes()).toHaveLength(3)
})

it('blocks writes during a failed read and recovers with the saved rules', async () => {
  const args = base()
  request
    .mockRejectedValueOnce(Error('Offline'))
    .mockRejectedValueOnce(Error('No URL'))
    .mockResolvedValue({
      preferences: [{ category: 'review', enabled: false }],
    })
  renderWithProviders(<Alerts {...args} s={{ posts: [], accounts: [] }} />)
  await screen.findByText('Showing category defaults')
  expect(screen.getByText(/Review your latest draft/)).toBeTruthy()
  expect(control(category).disabled).toBe(true)
  click('Next example')
  click('Next example')
  expect(
    screen.getByText('Reconnect your account to resume posting.'),
  ).toBeTruthy()
  click('Retry')
  await waitForRules()
  expect(screen.queryByText('Offline')).toBeNull()
  expect(control(category).getAttribute('aria-checked')).toBe('false')
  expect(writes()).toEqual([])
})

it('retrying Hub discovery never replays a failed alert update', async () => {
  const args = base()
  request
    .mockResolvedValueOnce({ preferences: [] })
    .mockRejectedValueOnce(Error('No Hub'))
    .mockRejectedValueOnce(Error('Rule rejected'))
    .mockResolvedValueOnce({ url: hubURL })
  renderWithProviders(<Alerts {...args} />)
  await waitForRules()
  fireEvent.click(control(category))
  await screen.findByText('Rule rejected')
  expect(document.activeElement).toBe(button('Retry'))
  click('Notification Hub')
  fireEvent.click(within(dialog()).getByRole('button', { name: 'Retry' }))
  await screen.findByText('Open Notification Hub')
  expect(writes()).toHaveLength(1)
  expect(request.mock.calls.at(-1)[0]).toBe(
    '/settings/integration?name=Notification%20Hub',
  )
  click('Close')
  click('Dismiss')
  expect(control(category).disabled).toBe(false)
  expect(control(category).getAttribute('aria-checked')).toBe('true')
})

it('retries only the failed category after explicit consent', async () => {
  request
    .mockResolvedValueOnce({ preferences: [] })
    .mockResolvedValueOnce({ url: hubURL })
    .mockRejectedValueOnce(Error('Not saved'))
    .mockResolvedValueOnce({})
  renderWithProviders(<Alerts {...base()} />)
  await waitForRules()
  fireEvent.click(control('New conversations'))
  await screen.findByText('Not saved')
  expect(control('New conversations').getAttribute('aria-checked')).toBe(
    'false',
  )
  click('Retry')
  await waitForRules()
  expect(control('New conversations').getAttribute('aria-checked')).toBe('true')
  const expected = {
    category: 'replies',
    enabled: true,
    min_urgency: 'normal',
    channel_override: '',
  }
  expect(writes()).toEqual([expected, expected])
})
