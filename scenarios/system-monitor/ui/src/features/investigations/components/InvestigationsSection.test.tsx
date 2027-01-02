import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Investigation } from '../../../types';
import { InvestigationsSection } from './InvestigationsSection';
import { REQUEST_DEADLINE_MS } from '../../../shared/asyncRequest';

const mocks = vi.hoisted(() => ({ protoFetch: vi.fn() }));
vi.mock('../../../shared/api/apiFetch', () => ({
  protoFetch: mocks.protoFetch,
  extractErrorMessage: (error: unknown, fallback: string) => error instanceof Error ? error.message : fallback,
}));
vi.mock('../../../shared/api/proto-contracts/investigations', () => ({ parseGetCooldownStatusResponse: vi.fn() }));

vi.mock('./InvestigationsPanel', () => ({ InvestigationsPanel: () => <div>embedded reports</div> }));
vi.mock('./InvestigationScriptsPanel', () => ({ InvestigationScriptsPanel: () => <div>embedded scripts</div> }));

describe('InvestigationsSection', () => {
  afterEach(() => { vi.useRealTimers(); });
  beforeEach(() => {
    mocks.protoFetch.mockReset().mockResolvedValue({ cooldown: { cooldownPeriodSeconds: 300, isReady: true, remainingSeconds: 0 } });
  });

  it('supports agent options, notes, searches, and navigation controls', async () => {
    const onSpawnAgent = vi.fn().mockResolvedValue(undefined);
    const onOpenScriptEditor = vi.fn();
    const investigations = [{ id: 'disk', status: 'completed', findings: 'disk issue' }] as unknown as Investigation[];
    render(<InvestigationsSection investigations={investigations} onOpenScriptEditor={onOpenScriptEditor} onSpawnAgent={onSpawnAgent} agents={[]} isSpawningAgent={false} />);
    expect(screen.getByText('INVESTIGATIONS')).toBeInTheDocument();
    const section = screen.getByRole('region', { name: 'INVESTIGATIONS' });
    expect(section).not.toHaveAttribute('data-rcl-card');
    expect(screen.getByRole('heading', { name: 'Investigation Agent' }).closest('[data-rcl-card]'))
      .toHaveClass('agent-spawn-card');
    expect(screen.getByLabelText('Investigation request cooldown')).toBeInTheDocument();
    expect(screen.getByText('No active agents').closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', 'neutral');
    await waitFor(() => { expect(screen.getByText('Ready')).toBeInTheDocument(); });
    const autoFix = screen.getByRole('switch', { name: 'Auto-fix' });
    expect(autoFix).not.toBeChecked();
    fireEvent.click(autoFix);
    expect(autoFix).toBeChecked();
    fireEvent.click(screen.getByTitle('Add note for agent context'));
    fireEvent.change(screen.getByLabelText('Optional note for agent context'), { target: { value: 'inspect disk' } });
    fireEvent.click(screen.getByRole('button', { name: 'Spawn Agent' }));
    await waitFor(() => { expect(onSpawnAgent).toHaveBeenCalledWith({ autoFix: true, note: 'inspect disk' }); });
    fireEvent.change(screen.getByPlaceholderText('Search reports...'), { target: { value: 'disk' } });
    fireEvent.change(screen.getByPlaceholderText('Search scripts...'), { target: { value: 'shell' } });
    fireEvent.click(screen.getByText('Reports'));
    expect(screen.queryByText('embedded reports')).not.toBeInTheDocument();
    fireEvent.click(screen.getByText('Reports'));
    expect(screen.getByText('embedded reports')).toBeInTheDocument();
  });

  it('shows spawn failures and disabled spawning state', () => {
    render(<InvestigationsSection investigations={[]} onOpenScriptEditor={vi.fn()} onSpawnAgent={vi.fn()} agents={[{ id: 'a', status: 'running', startTime: '', autoFix: false }]} isSpawningAgent spawnAgentError="agent service unavailable" />);
    expect(screen.getByText('agent service unavailable')).toBeInTheDocument();
    expect(screen.getByText('running').closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', 'info');
    expect(screen.getByRole('button', { name: 'Sending request…' })).toBeDisabled();
  });

  it('never reports a ready cooldown when status cannot be read', async () => {
    mocks.protoFetch.mockRejectedValueOnce(new Error('service unavailable'));
    render(<InvestigationsSection investigations={[]} onOpenScriptEditor={vi.fn()} onSpawnAgent={vi.fn()} agents={[]} isSpawningAgent={false} />);
    await waitFor(() => { expect(screen.getByText('Status unavailable')).toBeInTheDocument(); });
    expect(screen.queryByText('Ready')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument();
  });

  it('shows remaining time from the current cooldown response', async () => {
    mocks.protoFetch.mockResolvedValueOnce({ cooldown: { cooldownPeriodSeconds: 300, isReady: false, remainingSeconds: 61 } });
    render(<InvestigationsSection investigations={[]} onOpenScriptEditor={vi.fn()} onSpawnAgent={vi.fn()} agents={[]} isSpawningAgent={false} />);
    await waitFor(() => { expect(screen.getByText('2m remaining')).toBeInTheDocument(); });
  });

  it('treats inconsistent cooldown data as unavailable', async () => {
    mocks.protoFetch.mockResolvedValueOnce({ cooldown: { cooldownPeriodSeconds: 300, isReady: true, remainingSeconds: 42 } });
    render(<InvestigationsSection investigations={[]} onOpenScriptEditor={vi.fn()} onSpawnAgent={vi.fn()} agents={[]} isSpawningAgent={false} />);
    await waitFor(() => { expect(screen.getByText('Status unavailable')).toBeInTheDocument(); });
    expect(screen.queryByText('Ready')).not.toBeInTheDocument();
  });

  it('releases a stalled cooldown check and lets the operator retry', async () => {
    vi.useFakeTimers();
    mocks.protoFetch.mockReset().mockReturnValue(new Promise(() => {}));
    render(<InvestigationsSection investigations={[]} onOpenScriptEditor={vi.fn()} onSpawnAgent={vi.fn()} agents={[]} isSpawningAgent={false} />);

    await act(async () => { await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS); });
    expect(screen.getByLabelText('Investigation request cooldown')).toHaveTextContent('Status unavailable');
    vi.useRealTimers();
    mocks.protoFetch.mockResolvedValue({ cooldown: { cooldownPeriodSeconds: 300, isReady: true, remainingSeconds: 0 } });
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() => { expect(screen.getByText('Ready')).toBeInTheDocument(); });
  });
});
