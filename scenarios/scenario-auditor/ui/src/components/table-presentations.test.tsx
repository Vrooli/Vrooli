import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AutomatedFix, AutomatedFixJobSnapshot } from '../types/api'

const state = vi.hoisted(() => ({
  queries: {} as Record<string, { data?: unknown; isLoading?: boolean }>,
  mutate: vi.fn(),
  invalidate: vi.fn(),
}))

vi.mock('@tanstack/react-query', () => ({
  useQuery: ({ queryKey }: { queryKey: readonly unknown[] }) => state.queries[String(queryKey[0] ?? '')] ?? { isLoading: false },
  useMutation: () => ({ mutate: state.mutate, isPending: false }),
  useQueryClient: () => ({ invalidateQueries: state.invalidate }),
}))

vi.mock('@vrooli/react-component-library/Card/1', () => ({
  Card: ({ children }: { children: React.ReactNode }) => <section>{children}</section>,
}))

vi.mock('@vrooli/react-component-library/StyleSheet/1', () => ({
  StyleSheet: () => null,
  useLibraryStyleSheet: () => undefined,
}))
vi.mock('recharts', () => Object.fromEntries([
  'Bar', 'BarChart', 'CartesianGrid', 'Legend', 'Line', 'LineChart', 'ResponsiveContainer', 'Tooltip', 'XAxis', 'YAxis',
].map((name) => [name, ({ children }: { children?: React.ReactNode }) => <div>{children}</div>])))

const runningJob: AutomatedFixJobSnapshot = {
  id: 'job-12345678',
  scenario: 'sample',
  status: 'running',
  strategy: 'critical_first',
  active_types: ['security'],
  active_severities: ['critical'],
  started_at: '2026-12-11T10:00:00Z',
  loops_completed: 1,
  issues_attempted: 2,
  max_fixes: 4,
  message: 'Working',
  automation_run_id: 'run-12345678',
  model: 'model-x',
}

const appliedFix: AutomatedFix = {
  id: 'fix-12345678',
  scenario_name: 'sample',
  violation_type: 'security',
  severity: 'high',
  issue_count: 2,
  status: 'applied',
}

const alert = {
  title: 'Slow API response',
  scenario: 'sample',
  severity: 'high',
  threshold: '200ms',
  created_at: '2026-12-11T10:00:00Z',
}

const { default: AutomatedFixPanel } = await import('./AutomatedFixPanel')
const { default: PerformanceMetrics } = await import('./PerformanceMetrics')

function setQueries(overrides: Record<string, { data?: unknown; isLoading?: boolean }> = {}) {
  state.queries = {
    fixConfig: { isLoading: false },
    fixHistory: { data: [], isLoading: false },
    automationJobs: { data: [], isLoading: false },
    scenarios: { data: [], isLoading: false },
    performanceMetrics: { data: undefined, isLoading: false },
    performanceAlerts: { data: { alerts: [], count: 0 }, isLoading: false },
    ...overrides,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  setQueries()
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

afterEach(cleanup)

describe('Scenario Auditor table presentations', () => {
  it('keeps active job headers, status and cancel behavior accessible', () => {
    setQueries({ automationJobs: { data: [runningJob], isLoading: false } })
    render(<AutomatedFixPanel />)

    const table = screen.getByRole('table', { name: 'Active Automation Jobs' })
    expect(within(table).getByRole('columnheader', { name: 'Job ID' })).toBeTruthy()
    expect(within(table).getByRole('columnheader', { name: 'Status' })).toBeTruthy()
    expect(within(table).getByRole('cell', { name: 'running' })).toBeTruthy()
    fireEvent.click(within(table).getByRole('button', { name: 'Cancel job-12345678' }))
    expect(state.mutate).toHaveBeenCalledWith(runningJob.id)
  })

  it('keeps fix history headers, status and rollback behavior accessible', () => {
    setQueries({ fixHistory: { data: [appliedFix], isLoading: false } })
    render(<AutomatedFixPanel />)

    const table = screen.getByRole('table', { name: 'Fix History' })
    expect(within(table).getByRole('columnheader', { name: 'Severity' })).toBeTruthy()
    expect(within(table).getByRole('columnheader', { name: 'Actions' })).toBeTruthy()
    expect(within(table).getByRole('cell', { name: 'high' })).toBeTruthy()
    fireEvent.click(within(table).getByRole('button', { name: 'Rollback fix-12345678' }))
    expect(state.mutate).toHaveBeenCalledWith(appliedFix.id)
  })

  it('keeps alert headers, severity and semantic table cells accessible', () => {
    setQueries({ performanceAlerts: { data: { alerts: [alert], count: 1 }, isLoading: false } })
    render(<PerformanceMetrics />)

    const table = screen.getByRole('table', { name: 'Performance Alerts' })
    expect(within(table).getByRole('columnheader', { name: 'Alert' })).toBeTruthy()
    expect(within(table).getByRole('columnheader', { name: 'Severity' })).toBeTruthy()
    expect(within(table).getByRole('cell', { name: /Slow API response/ })).toBeTruthy()
    expect(within(table).getByRole('cell', { name: 'high' })).toBeTruthy()
  })

  it('announces loading and empty states for all three presentations', () => {
    setQueries({
      automationJobs: { isLoading: true },
      fixHistory: { isLoading: true },
      performanceAlerts: { isLoading: true },
    })
    render(<AutomatedFixPanel />)
    expect(screen.getByText('Loading automation jobs…')).toBeTruthy()
    expect(screen.getByText('Loading fix history…')).toBeTruthy()
    expect(screen.getAllByRole('status').length).toBe(2)

    cleanup()
    render(<PerformanceMetrics />)
    expect(screen.getByText('Loading performance alerts…')).toBeTruthy()
    expect(screen.getAllByRole('status').length).toBe(1)

    cleanup()
    setQueries()
    render(<AutomatedFixPanel />)
    expect(screen.getByText('No automation jobs are currently running')).toBeTruthy()
    expect(screen.getByText('No fixes have been applied yet')).toBeTruthy()
    expect(screen.getAllByRole('status').length).toBe(2)

    cleanup()
    render(<PerformanceMetrics />)
    expect(screen.getByText('No performance alerts')).toBeTruthy()
    expect(screen.getAllByRole('status').length).toBe(1)
  })
})
