import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { expect, it, vi } from 'vitest'
import { SupportDialog } from './SupportDialog'

const open = (signInUrl?: string) => render(
  <MemoryRouter>
    <SupportDialog supporter={false} signInUrl={signInUrl} onClose={vi.fn()} onCheck={vi.fn()} />
  </MemoryRouter>,
)

it('sends a signed-out person to the one sign-in of this computer', () => {
  open('http://computer.example/account')
  expect(screen.getByRole('link', { name: 'Sign this computer in' }).getAttribute('href')).toBe('http://computer.example/account')
})

it('offers no second sign-in once the computer is signed in', () => {
  open()
  expect(screen.queryByRole('link', { name: 'Sign this computer in' })).toBeNull()
})

it('updates the last check while the dialog stays open across a payment and a refund', async () => {
  const check = vi.fn().mockResolvedValue({ supporter: false, signedIn: true, through: '' })
  const dialog = (supporter: boolean) => (
    <MemoryRouter>
      <SupportDialog supporter={supporter} onClose={vi.fn()} onCheck={check} />
    </MemoryRouter>
  )
  const { rerender } = render(dialog(false))
  fireEvent.click(screen.getByRole('button', { name: 'Check again' }))
  expect(await screen.findByText(/has no support payment/)).toBeTruthy()
  rerender(dialog(true))
  expect(screen.getByRole('status').textContent).toMatch(/collection is open/)
  rerender(dialog(false))
  expect(screen.getByRole('status').textContent).toMatch(/no record of support/)
})
