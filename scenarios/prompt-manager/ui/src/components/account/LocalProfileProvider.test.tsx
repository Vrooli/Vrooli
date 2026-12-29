import { Code, ConnectError } from '@connectrpc/connect'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { create } from '@bufbuild/protobuf'
import { GetLocalProfileResponseSchema, LocalProfileKind } from '@vrooli/proto-types/prompt-manager/v1/profile/profile_pb'
import { getLocalProfile } from '@/lib/api/profile'
import { LocalAccount } from './LocalAccount'
import { LocalProfileProvider } from './LocalProfileProvider'
import { useLocalProfile } from './localProfile'
import { useConversationDraft } from '../chat/useConversationDraft'

vi.mock('@/lib/api/profile', () => ({ getLocalProfile: vi.fn() }))
function profile(letter: string, expiry = 0n) {
  return create(GetLocalProfileResponseSchema, { kind: LocalProfileKind.OPERATOR, storageScope: letter.repeat(64), expiresAtUnix: expiry })
}
function Session() {
  const { profile } = useLocalProfile()
  return profile ? <Editor key={profile.scope} /> : null
}
function Editor() {
  const { profile } = useLocalProfile()
  const { draft, edit } = useConversationDraft('team', 'run')
  return <>
    <span>{profile?.storage.getItem('pointer') ?? 'New'}</span>
    <input value={draft} onChange={event => {
      profile?.storage.setItem('pointer', 'Saved')
      edit(event.target.value)
    }} />
  </>
}
function mount() {
  return render(<LocalProfileProvider><LocalAccount /><Session /></LocalProfileProvider>)
}
beforeEach(() => {
  localStorage.clear()
  sessionStorage.clear()
  vi.mocked(getLocalProfile).mockReset()
})

it('partitions the same run and draft when the verified operator changes, then restores the original', async () => {
  localStorage.setItem('pointer', 'unscoped')
  vi.mocked(getLocalProfile).mockResolvedValueOnce(profile('a')).mockResolvedValueOnce(profile('b')).mockResolvedValue(profile('a'))
  mount()
  fireEvent.change(await screen.findByRole('textbox'), { target: { value: 'private' } })
  await screen.findByText('Saved')
  const refresh = screen.getByText('Check profile')
  fireEvent.click(refresh)
  await screen.findByText('New')
  expect(screen.getByRole('textbox')).toHaveValue('')
  fireEvent.click(refresh)
  await screen.findByText('Saved')
  expect(screen.getByRole('textbox')).toHaveValue('private')
  expect(localStorage.getItem('pointer')).toBe('unscoped')
})

it('rejects expired and malformed profiles and recovers only on a successful check', async () => {
  vi.mocked(getLocalProfile).mockResolvedValueOnce(profile('a', 1n)).mockResolvedValueOnce(profile('x')).mockResolvedValue(profile('b'))
  mount()
  await screen.findByText('Profile unavailable')
  expect(screen.queryByRole('textbox')).toBeNull()
  fireEvent.click(screen.getByText('Check profile'))
  await waitFor(() => expect(getLocalProfile).toHaveBeenCalledTimes(2))
  expect(screen.queryByRole('textbox')).toBeNull()
  fireEvent.click(screen.getByText('Check profile'))
  await screen.findByText('Verified local operator')
})

it('discards a delayed response after a newer profile check', async () => {
  let finish!: (value: ReturnType<typeof profile>) => void
  vi.mocked(getLocalProfile).mockReturnValueOnce(new Promise(resolve => { finish = resolve })).mockResolvedValue(profile('b'))
  mount()
  fireEvent.click(screen.getByText('Check profile'))
  fireEvent.change(await screen.findByRole('textbox'), { target: { value: 'new' } })
  await act(async () => { finish(profile('a')); await Promise.resolve() })
  expect(screen.getByRole('textbox')).toHaveValue('new')
})

it('hides a verified conversation at expiry even while a background check hangs', async () => {
  vi.useFakeTimers()
  try {
    vi.setSystemTime(100000)
    vi.mocked(getLocalProfile).mockResolvedValueOnce(profile('a', 170n)).mockReturnValue(new Promise(() => {}))
    await act(async () => { mount(); await Promise.resolve() })
    expect(screen.getByRole('textbox')).toBeVisible()
    await act(async () => { await vi.advanceTimersByTimeAsync(60000) })
    expect(getLocalProfile).toHaveBeenCalledTimes(2)
    await act(async () => { await vi.advanceTimersByTimeAsync(10000) })
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.getByText('Profile unavailable')).toBeVisible()
  } finally {
    vi.useRealTimers()
  }
})

it('drops private views while a restored page waits for its current operator', async () => {
  vi.mocked(getLocalProfile).mockResolvedValueOnce(profile('a')).mockReturnValue(new Promise(() => {}))
  mount()
  await screen.findByRole('textbox')
  act(() => { window.dispatchEvent(new Event('pageshow')) })
  expect(screen.queryByRole('textbox')).toBeNull()
  expect(screen.getByText('Checking this device…')).toBeVisible()
})

it('recovers from an interrupted background check without exposing the previous operator', async () => {
  vi.useFakeTimers()
  try {
    vi.mocked(getLocalProfile).mockResolvedValueOnce(profile('a'))
      .mockRejectedValueOnce(new ConnectError('offline', Code.Unavailable))
      .mockResolvedValue(profile('b'))
    await act(async () => { mount(); await Promise.resolve() })
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'private' } })
    await act(async () => { await vi.advanceTimersByTimeAsync(60000) })
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.getByText(/retry automatically/)).toBeVisible()
    await act(async () => { await vi.advanceTimersByTimeAsync(2000) })
    expect(screen.getByRole('textbox')).toHaveValue('')
  } finally {
    vi.useRealTimers()
  }
})

it('directs a rejected session to local sign-in without falling back to device storage', async () => {
  vi.mocked(getLocalProfile).mockRejectedValue(new ConnectError('expired', Code.Unauthenticated))
  mount()
  await screen.findByText(/local Vrooli sign-in/)
  expect(screen.queryByRole('textbox')).toBeNull()
})


it('recovers automatically after an incompatible profile response', async () => {
  vi.useFakeTimers()
  try {
    vi.mocked(getLocalProfile).mockRejectedValueOnce(new ConnectError('not found', Code.Unimplemented))
      .mockResolvedValue(profile('a'))
    await act(async () => { mount(); await Promise.resolve() })
    expect(screen.getByText('Profile unavailable')).toBeVisible()
    expect(screen.queryByRole('textbox')).toBeNull()
    await act(async () => { await vi.advanceTimersByTimeAsync(2000) })
    expect(screen.getByText('Verified local operator')).toBeVisible()
    expect(screen.getByRole('textbox')).toBeVisible()
  } finally {
    vi.useRealTimers()
  }
})
