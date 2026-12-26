import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '../../../test-utils/renderWithProviders';
import { MachineIdentityStrip } from './MachineIdentityStrip';
import type { Machine } from '../../../types';

const machine: Machine = {
  id: '25c7e426', name: 'minimouse', os: 'darwin', arch: 'amd64', online: true,
  heartbeat_fresh: true, heartbeat_age_seconds: 4, dispatchable: true,
  status: 'NODE_STATUS_ONLINE', grant_level: 'operate', comparison_binding: 'mini/1/1', scopes: ['*:read', '*:write'],
  grant: 'Read and operate; destructive actions withheld',
};
const unreachable: Machine = {
  ...machine, name: 'swarminator', dispatchable: false, heartbeat_fresh: false,
  heartbeat_age_seconds: 639479,
  readiness: [
    { identity: 'registry_record', passed: true },
    { identity: 'heartbeat_fresh', passed: false },
    { identity: 'channel_held', passed: false },
  ],
};
const props = { machine, isStale: false, onRetry: vi.fn(), onBackToLocal: vi.fn() };

afterEach(() => { vi.useRealTimers(); });

describe('remote machine context', () => {
  it('keeps identity, capability, and a deliberate return action together', () => {
    renderWithProviders(<MachineIdentityStrip {...props} />);
    const strip = screen.getByTestId('machine-identity-strip');
    expect(strip).toHaveTextContent('minimouse · darwin/amd64');
    expect(screen.getByText('Remote').closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', 'neutral');
    expect(screen.getByText('operate').closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', 'neutral');
    fireEvent.click(screen.getByTestId('back-to-local'));
    expect(props.onBackToLocal).toHaveBeenCalledOnce();
    expect(screen.queryByTestId('machine-presence-note')).not.toBeInTheDocument();
  });

  it('keeps stale evidence and its single retry with the machine identity', async () => {
    let finish!: () => void;
    const onRetry = vi.fn(() => new Promise<void>(resolve => { finish = resolve; }));
    renderWithProviders(<MachineIdentityStrip machine={machine} isStale paused={false} onRetry={onRetry}
      onBackToLocal={props.onBackToLocal} lastSuccessfulFetch={new Date('2026-08-27T14:02:11Z')} retryIntervalSeconds={15} />);
    const strip = screen.getByTestId('machine-identity-strip');
    expect(strip).toHaveTextContent('Updates delayed');
    expect(strip).toHaveTextContent(`Last reading ${new Date('2026-08-27T14:02:11Z').toLocaleTimeString(undefined, { hour12: false })}`);
    expect(strip).toHaveTextContent('retrying every 15s');
    expect(screen.getAllByRole('button', { name: 'Retry now' })).toHaveLength(1);
    vi.useFakeTimers();
    const retry = screen.getByTestId('machine-strip-retry');
    fireEvent.click(retry);
    fireEvent.click(retry);
    expect(onRetry).toHaveBeenCalledOnce();
    expect(retry).toBeDisabled();
    await act(async () => { await vi.advanceTimersByTimeAsync(300); });
    expect(retry).toHaveAttribute('data-rcl-pending', 'true');
    await act(async () => { finish(); await Promise.resolve(); });
    expect(retry).toBeEnabled();
  });

  it('shows a truthful first-sample state and disables a duplicate read', () => {
    renderWithProviders(<MachineIdentityStrip {...props} firstSamplePending refreshing />);
    expect(screen.getByTestId('machine-identity-strip')).toHaveTextContent('Waiting for the first reading');
    expect(screen.getByRole('button', { name: 'Read now' })).toBeDisabled();
  });

  it('distinguishes a failed refresh while the machine heartbeat remains live', () => {
    renderWithProviders(<MachineIdentityStrip {...props} refreshError="request timed out" />);
    const strip = screen.getByTestId('machine-identity-strip');
    expect(screen.getByText('Readings unavailable').closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', 'warning');
    expect(strip).toHaveTextContent('No reading yet');
    expect(screen.getAllByRole('button', { name: 'Retry now' })).toHaveLength(1);
    expect(screen.getByText('request timed out')).toBeVisible();
    expect(screen.queryByText('Grant read access')).toBeNull();
  });

  it('lets unreachable outrank stale and keeps readiness evidence on demand', () => {
    renderWithProviders(<MachineIdentityStrip {...props} machine={unreachable} isStale refreshError="relay timeout" />);
    const strip = screen.getByTestId('machine-identity-strip');
    expect(strip).toHaveTextContent('swarminator · darwin/amd64');
    expect(strip).toHaveTextContent('Unavailable');
    expect(strip).toHaveTextContent('No readings · last seen 7d ago');
    expect(strip).not.toHaveTextContent('operate');
    expect(screen.getAllByRole('button', { name: 'Retry now' })).toHaveLength(1);
    expect(screen.queryByText('heartbeat fresh')).not.toBeVisible();
    fireEvent.click(screen.getByText(/Connection checks/));
    expect(screen.getByText('heartbeat fresh')).toBeVisible();
    expect(screen.getByText(/not responding/)).toBeVisible();
    expect(screen.queryByText('relay timeout')).toBeNull();
  });

  it('does not invent a heartbeat time or readiness checks when none were returned', () => {
    renderWithProviders(<MachineIdentityStrip {...props} machine={{ ...unreachable, readiness: undefined, heartbeat_age_seconds: undefined }} />);
    const strip = screen.getByTestId('machine-identity-strip');
    expect(strip).toHaveTextContent('No readings · never seen');
    expect(screen.queryByText(/Connection checks/)).not.toBeInTheDocument();
  });

  it('uses pause state rather than promising automatic retries', () => {
    renderWithProviders(<MachineIdentityStrip {...props} isStale paused retryIntervalSeconds={15} />);
    const strip = screen.getByTestId('machine-identity-strip');
    expect(strip).toHaveTextContent('Paused');
    expect(strip).toHaveTextContent('monitoring paused');
    expect(strip).not.toHaveTextContent('retrying every');
    expect(screen.getByRole('button', { name: 'Retry now' })).toBeInTheDocument();
  });

  it('verifies a missing binding without asking to regrant existing access', () => {
    renderWithProviders(<MachineIdentityStrip {...props}
      machine={{ ...machine, read_access: true, comparison_binding: undefined }} onGrantAccess={vi.fn()} />);
    expect(screen.getByText('Access unverified')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Retry now' })).toBeEnabled();
    expect(screen.queryByText('Grant read access')).toBeNull();
  });

  it('keeps the last reading visible on failure and clears the warning on recovery', () => {
    const { rerender } = renderWithProviders(<MachineIdentityStrip {...props} onGrantAccess={vi.fn()}
      refreshError="The machine refused the read." lastSuccessfulFetch={new Date()} />);
    expect(screen.getByText('Updates delayed')).toBeVisible();
    expect(screen.getByText(/Last reading/)).toBeVisible();
    expect(screen.getByText('The machine refused the read.')).toBeVisible();
    expect(screen.queryByText('Grant read access')).toBeNull();
    rerender(<MachineIdentityStrip {...props} lastSuccessfulFetch={new Date()} />);
    expect(screen.getByText('Remote')).toBeVisible();
    expect(screen.queryByText('The machine refused the read.')).toBeNull();
    expect(screen.queryByText('Retry now')).toBeNull();
  });

  it('offers a monitor grant for an online machine missing read access', async () => {
    const onGrantAccess = vi.fn().mockResolvedValue(undefined);
    renderWithProviders(<MachineIdentityStrip {...props}
      machine={{ ...machine, grant_level: 'none', comparison_binding: undefined, scopes: ['vrooli-bridge:write'] }}
      onGrantAccess={onGrantAccess} />);
    const strip = screen.getByTestId('machine-identity-strip');
    expect(strip).toHaveTextContent('Access needed');
    expect(strip).toHaveTextContent('Grant Vega read access');
    fireEvent.click(screen.getByRole('button', { name: 'Grant read access' }));
    await act(async () => { await onGrantAccess.mock.results[0]?.value; });
    expect(onGrantAccess).toHaveBeenCalledOnce();
  });
});
