import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { Activity } from 'lucide-react'
import { DashboardMetricCard } from './Dashboard'

beforeEach(() => {
  window.matchMedia = vi.fn().mockImplementation((media: string) => ({
    matches: false,
    media,
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: vi.fn(),
  }))
})

describe('DashboardMetricCard', () => {
  it('uses the released StatCard for values, units, descriptions and status tone', () => {
    render(<DashboardMetricCard title="System Health" value={82} unit="%" icon={Activity} color="success" detail="Latest scan" />)

    const card = screen.getByTestId('data-display.stat-card')
    expect(card.getAttribute('data-rcl-stat-card')).toBe('true')
    expect(card.getAttribute('data-tone')).toBe('success')
    expect(screen.getByText('82')).toBeTruthy()
    expect(screen.getByText('%')).toBeTruthy()
    expect(screen.getByText('Latest scan')).toBeTruthy()
  })

  it('preserves a warning explanation through a keyboard-accessible tooltip', () => {
    render(<DashboardMetricCard title="Vulnerabilities" value={null} icon={Activity} hasWarning warningMessage="Run a security scan." />)

    const card = screen.getByTestId('data-display.stat-card')
    expect(card.getAttribute('data-tone')).toBe('warning')
    expect(screen.getByText('—')).toBeTruthy()
    const trigger = screen.getByRole('button', { name: 'Warning information' })
    fireEvent.focus(trigger)
    expect(screen.getByText('Run a security scan.')).toBeTruthy()
    expect(trigger.getAttribute('aria-describedby')).toBeTruthy()
  })

  it('keeps a loading metric announced as a loading state', () => {
    render(<DashboardMetricCard title="System Health" value={null} icon={Activity} loading />)
    expect(screen.getByText('Loading System Health')).toBeTruthy()
  })
})
