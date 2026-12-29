import { screen, fireEvent } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { describe, expect, it, vi } from 'vitest';
import { parseListAlertsResponse } from '../../../shared/api/proto-contracts/alerts';
import { fetchResolvedAlerts } from '../serverAlerts';
import { RecoveryHistory } from './RecoveryHistory';

vi.mock('../serverAlerts', () => ({ fetchResolvedAlerts: vi.fn() }));

const closed = {
  id: 'one', ruleId: 'cpu_usage', openedAt: '2026-12-14T14:00:00Z', resolvedAt: '2026-12-14T14:20:00Z',
  message: 'private process message',
  details: { clear_since: '2026-12-14T14:15:00Z', lifecycle_phase: 'resolved', command: 'private command' },
};

describe('Recovery history', () => {
  it('separates clearance evidence from acknowledgment and excludes open alerts and private diagnostic text', async () => {
    vi.mocked(fetchResolvedAlerts).mockResolvedValueOnce(parseListAlertsResponse({alerts: [
      { ...closed, ackedAt: '2026-12-14T14:10:00Z' },
      { id: 'active', ruleId: 'disk_usage' },
      { ...closed, id: 'legacy', ruleId: 'memory_usage', details: {} },
    ]}));
    const {container} = render(<RecoveryHistory />);
    fireEvent.click(await screen.findByText('CPU usage'));
    expect(screen.getByText('Acknowledged')).toBeVisible();
    expect(container.querySelector('time[datetime="2026-12-14T14:15:00.000Z"]')).toBeVisible();
    expect(container.textContent).not.toMatch(/private|Disk usage/);
    fireEvent.click(screen.getByText('Memory usage'));
    expect(screen.getByText('Evidence unavailable')).toBeVisible();
  });

  it('keeps older records reachable without filling the initial investigation view', async () => {
    vi.mocked(fetchResolvedAlerts).mockResolvedValueOnce(parseListAlertsResponse({
      alerts: Array.from({ length: 6 }, (_, i) => ({ ...closed, id: String(i) })),
    }));
    render(<RecoveryHistory />);
    const expand = await screen.findByRole('button', { name: 'Show all 6 records' });
    expect(screen.getAllByText('CPU usage')).toHaveLength(4);
    fireEvent.click(expand);
    expect(screen.getAllByText('CPU usage')).toHaveLength(6);
    fireEvent.click(screen.getByRole('button', { name: 'Show fewer records' }));
    expect(screen.getAllByText('CPU usage')).toHaveLength(4);
  });

  it('cancels stale reads and distinguishes unavailable history from an empty result', async () => {
    vi.mocked(fetchResolvedAlerts).mockImplementationOnce(() => new Promise(() => {}))
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce(parseListAlertsResponse({alerts: []}));
    render(<RecoveryHistory />);
    const refresh = screen.getByRole('button', {name: 'Refresh history'});
    fireEvent.click(refresh);
    expect(vi.mocked(fetchResolvedAlerts).mock.calls[0]?.[0].aborted).toBe(true);
    expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t load');
    fireEvent.click(refresh);
    expect(await screen.findByText(/No resolved alerts/)).toBeVisible();
  });
});
