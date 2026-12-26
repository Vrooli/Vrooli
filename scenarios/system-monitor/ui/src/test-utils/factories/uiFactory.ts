import type { Alert, MetricHistory } from '../../types/ui'

export const createAlert = (overrides: Partial<Alert> = {}): Alert => ({
  id: 'alert-1',
  timestamp: '2026-01-01T00:00:00Z',
  severity: 'medium',
  category: 'system',
  message: 'alert message',
  resolved: false,
  ...overrides,
})

export const createMetricHistory = (overrides: Partial<MetricHistory> = {}): MetricHistory => ({
  windowSeconds: 60,
  sampleIntervalSeconds: 5,
  cpu: [],
  memory: [],
  swap: [],
  network: [],
  ...overrides,
})
