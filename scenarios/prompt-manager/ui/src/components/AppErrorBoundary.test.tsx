import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { copyToClipboard } from '@/lib/clipboard'
import { AppErrorBoundary, withErrorBoundary } from './AppErrorBoundary'

vi.mock('@/lib/clipboard', () => ({ copyToClipboard: vi.fn().mockResolvedValue(undefined) }))

function Broken({ fail }: { fail: boolean }) {
  if (fail) throw new Error('editor failed')
  return <p>Editor recovered</p>
}

beforeEach(() => { vi.spyOn(console, 'error').mockImplementation(() => undefined) })
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

describe('Prompt Manager error recovery', () => {
  it('renders children when no error occurs', () => {
    render(<AppErrorBoundary><Broken fail={false} /></AppErrorBoundary>)
    expect(screen.getByText('Editor recovered')).toBeInTheDocument()
  })

  it('shows the caught error details and recovery actions', () => {
    render(<AppErrorBoundary><Broken fail /></AppErrorBoundary>)
    expect(screen.getByRole('alert')).toHaveTextContent('Oops! Something went wrong')
    expect(screen.getByText(/Error details/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Copy Error Report' })).toBeInTheDocument()
  })

  it('passes the error and reset callback to a custom fallback', () => {
    const Fallback = ({ error, resetError }: { error: Error; resetError: () => void }) => (
      <button onClick={resetError}>Recover {error.message}</button>
    )
    let fail = true
    function Conditional() { return <Broken fail={fail} /> }
    render(<AppErrorBoundary fallback={Fallback}><Conditional /></AppErrorBoundary>)
    expect(screen.getByRole('button', { name: 'Recover editor failed' })).toBeInTheDocument()
    fail = false
    fireEvent.click(screen.getByRole('button', { name: 'Recover editor failed' }))
    expect(screen.getByText('Editor recovered')).toBeInTheDocument()
  })

  it('copies a diagnostic report with component and browser context', async () => {
    render(<AppErrorBoundary><Broken fail /></AppErrorBoundary>)
    fireEvent.click(screen.getByRole('button', { name: 'Copy Error Report' }))
    await vi.waitFor(() => expect(copyToClipboard).toHaveBeenCalledOnce())
    const report = JSON.parse(vi.mocked(copyToClipboard).mock.calls[0]?.[0] ?? '{}')
    expect(report.error.message).toBe('editor failed')
    expect(report.componentStack).toContain('Broken')
    expect(report.url).toBe(window.location.href)
    expect(report.userAgent).toBe(navigator.userAgent)
    expect(await screen.findByRole('button', { name: 'Copied!' })).toBeInTheDocument()
  })

  it('wraps components through the higher-order helper', () => {
    const Wrapped = withErrorBoundary(({ value }: { value: string }) => <p>{value}</p>)
    render(<Wrapped value="Wrapped child" />)
    expect(screen.getByText('Wrapped child')).toBeInTheDocument()
    expect(Wrapped.displayName).toBe('withErrorBoundary()')
  })
})
