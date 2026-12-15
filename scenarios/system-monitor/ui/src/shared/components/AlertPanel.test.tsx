import { fireEvent, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders as render } from '../../test-utils/renderWithProviders';
import type { AlertFeed } from '../../features/monitoring/serverAlerts';
import type { Alert } from '../../types';
import { AlertPanel } from './AlertPanel';

const readyFeed = (ruleIssues: AlertFeed['ruleIssues'] = []): AlertFeed => ({
  status: 'ready',
  evaluatedAt: new Date().toISOString(),
  evaluationIntervalSeconds: 20,
  ruleIssues,
});

describe('AlertPanel feed states', () => {
  it('keeps exact activation time available while using a compact age in the alert scan', () => {
    const timestamp = new Date(Date.now() - 90_000).toISOString();
    render(<AlertPanel alerts={[{
      id: 'cpu', timestamp, severity: 'warning', category: 'cpu_usage', message: 'CPU high', resolved: false,
    }]} feed={readyFeed()} />);

    const time = document.querySelector('.alert-item__time time');
    expect(time).toHaveTextContent('1m ago');
    expect(time).toHaveAttribute('dateTime', timestamp);
    expect(time).toHaveAttribute('aria-label', `Active since ${new Date(timestamp).toLocaleString()} (1m ago)`);
    expect(screen.getByText('WARNING').closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', 'warning');
    expect(screen.getByRole('group', { name: '1 active alert' })).toHaveAttribute('data-tone', 'danger');
  });

  it.each([
    ['low', 'success'],
    ['medium', 'warning'],
    ['warning', 'warning'],
    ['high', 'danger'],
    ['critical', 'danger'],
  ] as const)('maps %s to the released semantic badge tone', (severity, tone) => {
    render(<AlertPanel alerts={[{
      id: 'severity', timestamp: new Date().toISOString(), severity, category: 'cpu_usage', message: 'CPU high', resolved: false,
    }]} feed={readyFeed()} />);
    expect(screen.getByText(severity.toUpperCase()).closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', tone);
  });

  it.each([
    ['missing', ''],
    ['invalid', 'not-a-time'],
    ['future', new Date(Date.now() + 60_000).toISOString()],
  ])('does not render an invalid activation age for %s timestamps', (_kind, timestamp) => {
    render(<AlertPanel alerts={[{
      id: 'cpu', timestamp, severity: 'warning', category: 'cpu_usage', message: 'CPU high', resolved: false,
    }]} feed={readyFeed()} />);

    expect(screen.getByText('Time unavailable')).toBeInTheDocument();
    expect(screen.queryByText('Invalid Date')).not.toBeInTheDocument();
  });

  it('uses the supplied render time when deciding whether an activation is in the future', () => {
    const nowMs = Date.now() - 60_000;
    const timestamp = new Date(nowMs + 30_000).toISOString();
    render(<AlertPanel alerts={[{
      id: 'cpu', timestamp, severity: 'warning', category: 'cpu_usage', message: 'CPU high', resolved: false,
    }]} feed={readyFeed()} nowMs={nowMs} />);

    expect(screen.getByText('Time unavailable')).toBeInTheDocument();
  });

  it('keeps condition priority current as new evidence arrives', () => {
    const older: Alert = { id: 'old', timestamp: '2026-10-07T11:40:00Z', severity: 'warning', category: 'cpu_usage', message: 'Older warning', resolved: false };
    const newer: Alert = { id: 'new', timestamp: '2026-10-07T11:50:00Z', severity: 'warning', category: 'memory_usage', message: 'Newer warning', resolved: false };
    const { container, rerender } = render(<AlertPanel alerts={[older, newer]} feed={readyFeed()} onInspect={vi.fn()} />);
    expect(screen.getByRole('button', { name: 'Inspect CPU' })).toBeInTheDocument();
    const order = () => [...container.querySelectorAll('.alert-item__content > div')].map(element => element.textContent);
    expect(order()).toEqual(['Newer warning', 'Older warning']);
    rerender(<AlertPanel alerts={[{ ...older, severity: 'critical' }, newer]} feed={readyFeed()} onInspect={vi.fn()} />);
    expect(order()).toEqual(['Older warning', 'Newer warning']);
  });

  it('ranks conditions, retains known conditions when evaluation is unknown, and opens their resource', () => {
    const inspect = vi.fn();
    render(<AlertPanel onInspect={inspect} alerts={[
      { id: 'm', timestamp: '2026-10-07T11:50:00Z', severity: 'warning', category: 'memory_usage', message: 'Memory high', resolved: false },
      { id: 'c', timestamp: '2026-10-07T11:45:00Z', severity: 'critical', category: 'cpu_usage', message: 'CPU high', resolved: false },
    ]} feed={{ status: 'error', error: 'offline', ruleIssues: [] }} />);
    expect(screen.getByText('Alert check failed · showing last known results')).toBeInTheDocument();
    const actions = screen.getAllByRole('button', { name: /Inspect/ });
    expect(actions.map(action => action.getAttribute('aria-label'))).toEqual(['Inspect last known CPU', 'Inspect last known memory']);
    expect(actions.map(action => action.querySelector('[data-control-slot="label"]')?.textContent)).toEqual(['Inspect', 'Inspect']);
    const firstAction = actions.at(0);
    if (!firstAction) throw new Error('Expected at least one alert inspection action');
    fireEvent.click(firstAction);
    expect(inspect).toHaveBeenCalledWith('cpu', expect.objectContaining({ id: 'c', category: 'cpu_usage' }), false);
  });

  it('offers the existing investigation workspace for an unmapped server condition', () => {
    const open = vi.fn();
    render(<AlertPanel alerts={[{ id: 'a', timestamp: '', severity: 'warning', category: 'orphaned_agents', message: 'Needs attention', resolved: false }]} feed={readyFeed()} onInspectOther={open} />);
    fireEvent.click(screen.getByRole('button', { name: 'View investigations' }));
    expect(open).toHaveBeenCalledOnce();
  });

  it('offers a read-only refresh when evaluation status is unavailable', () => {
    const refresh = vi.fn();
    render(<AlertPanel alerts={[]} feed={{ status: 'error', error: 'offline', ruleIssues: [] }} onRefresh={refresh} />);
    fireEvent.click(screen.getByRole('button', { name: 'Retry alerts' }));
    expect(refresh).toHaveBeenCalledOnce();
  });

  it('does not call a stale ready evaluation current or revalidated', () => {
    const inspect = vi.fn();
    const condition = { id: 'cpu', timestamp: new Date().toISOString(), severity: 'warning', category: 'cpu_usage', message: 'CPU high', resolved: false } as const;
    render(<AlertPanel alerts={[condition]} feed={{
      status: 'ready',
      evaluatedAt: new Date(Date.now() - 61_000).toISOString(),
      evaluationIntervalSeconds: 20,
      ruleIssues: [],
    }} onInspect={inspect} />);

    expect(screen.getByRole('status')).toHaveTextContent('Evaluation is stale');
    fireEvent.click(screen.getByRole('button', { name: 'Inspect last known CPU' }));
    expect(inspect).toHaveBeenCalledWith('cpu', condition, false);
  });

  it('leaves empty stale state to the overview assessment', () => {
    const { container } = render(<AlertPanel alerts={[]} feed={{
      status: 'ready',
      evaluatedAt: new Date(Date.now() - 61_000).toISOString(),
      evaluationIntervalSeconds: 20,
      ruleIssues: [],
    }} />);

    expect(container.querySelector('.alert-panel')).not.toBeInTheDocument();
  });

  it('keeps paused alerts explicitly last-known without repeating the overview pause state', () => {
    render(<AlertPanel
      alerts={[{ id: 'cpu', timestamp: new Date().toISOString(), severity: 'warning', category: 'cpu_usage', message: 'CPU high', resolved: false }]}
      feed={readyFeed()}
      viewPaused
      onInspect={vi.fn()}
    />);
    expect(screen.queryByText(/View paused/)).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Inspect last known CPU' })).toBeInTheDocument();
  });

  it('never renders an unreachable alert feed as a healthy empty list', () => {
    render(<AlertPanel alerts={[]} feed={{ status: 'error', error: 'Unable to reach the server.', ruleIssues: [] }} />);
    expect(screen.getByText('Alert checks unavailable')).toBeInTheDocument();
    expect(screen.queryByText('No active alerts')).not.toBeInTheDocument();
  });

  it('leaves empty paused state to the overview assessment', () => {
    const { container } = render(<AlertPanel alerts={[]} feed={{ status: 'paused', ruleIssues: [] }} />);
    expect(container.querySelector('.alert-panel')).not.toBeInTheDocument();
  });

  it('keeps current findings distinct from rules missing fresh evidence', () => {
    const alert: Alert = { id: 'cpu', timestamp: new Date().toISOString(), severity: 'critical', category: 'cpu_usage', message: 'CPU elevated', resolved: false, acknowledged: true };
    render(<AlertPanel alerts={[alert, { ...alert, id: 'ram', category: 'memory_pressure', message: 'Memory elevated', acknowledged: false }]}
      feed={readyFeed([{ ruleId: 'memory_pressure', status: 'unsupported', reason: 'missing sample' }])} />);
    expect(screen.getByRole('group', { name: '1 current, 1 last known' })).toBeInTheDocument();
    expect(screen.getByText('Acknowledged · still active')).toBeInTheDocument();
    expect(screen.getByText('Last known')).toBeInTheDocument();
  });

  it('lists server alerts with escalation detail and rules that cannot evaluate', () => {
    render(
      <AlertPanel
        alerts={[{ id: 'a', timestamp: '2026-10-07T11:50:00Z', severity: 'critical', category: 'memory_pressure', message: 'Memory pressure is critical', resolved: false, details: 'Escalated to investigation (anomaly_1)' }]}
        feed={readyFeed([{ ruleId: 'orphaned_agents', status: 'unsupported', reason: 'control plane does not classify orphans yet' }])}
      />,
    );
    expect(screen.getByText('CRITICAL')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('Some checks unavailable · displayed alerts are current');
    expect(screen.queryByText('Evaluation at')).not.toBeInTheDocument();
    expect(screen.getByText('memory_pressure').closest('details')).not.toHaveAttribute('open');
    fireEvent.click(screen.getByText('Alert diagnostics'));
    expect(screen.getByText('memory_pressure')).toBeInTheDocument();
    expect(screen.getByText('Escalated to investigation (anomaly_1)')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Alert diagnostics'));
    expect(screen.getByText(/orphaned_agents: unsupported/)).toBeInTheDocument();
  });

  it('does not claim a fully evaluated empty scope when rules cannot evaluate', () => {
    render(<AlertPanel alerts={[]} feed={readyFeed([{ ruleId: 'cpu_usage', status: 'failed', reason: 'no sample' }])} />);
    expect(screen.getByText('Some alert checks unavailable')).toBeInTheDocument();
    expect(screen.getByText(/cpu_usage: failed/).closest('details')).not.toHaveAttribute('open');
    fireEvent.click(screen.getByText('Alert diagnostics'));
    expect(screen.getByText(/cpu_usage: failed/)).toBeInTheDocument();
  });

  it('does not repeat the healthy empty state owned by the overview assessment', () => {
    const { container } = render(<AlertPanel alerts={[]} feed={readyFeed()} />);
    expect(container.querySelector('.alert-panel')).not.toBeInTheDocument();
  });

  it('does not repeat initial evaluation state owned by the overview assessment', () => {
    const { container } = render(<AlertPanel alerts={[]} feed={{ status: 'unevaluated', ruleIssues: [] }} />);
    expect(container.querySelector('.alert-panel')).not.toBeInTheDocument();
  });

  it('keeps the last known alerts visible, and says so, when a refresh fails', () => {
    render(
      <AlertPanel
        alerts={[{ id: 'b', timestamp: '', severity: 'warning', category: 'orphaned_agents', message: '5 orphaned sessions', resolved: false }]}
        feed={{ status: 'error', error: 'Unable to reach the server.', ruleIssues: [] }}
      />,
    );
    expect(screen.getByText('Alert check failed · showing last known results')).toBeInTheDocument();
    expect(screen.getByText('WARNING')).toBeInTheDocument();
    expect(screen.getByText('orphaned_agents').closest('details')).not.toHaveAttribute('open');
    fireEvent.click(screen.getByText('Alert diagnostics'));
    expect(screen.getByText('orphaned_agents')).toBeInTheDocument();
    expect(screen.getByText('5 orphaned sessions')).toBeInTheDocument();
    expect(screen.getByText('Unable to reach the server.').closest('details')).not.toHaveAttribute('open');
    fireEvent.click(screen.getByText('Request details'));
    expect(screen.getByText('Unable to reach the server.').closest('details')).toHaveAttribute('open');
  });
});

