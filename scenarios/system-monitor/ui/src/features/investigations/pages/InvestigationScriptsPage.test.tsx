import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { InvestigationScriptsPage } from './InvestigationScriptsPage';
import { REQUEST_DEADLINE_MS } from '../../../shared/asyncRequest';
import { InvestigationScriptSchema } from '@vrooli/proto-types/system-monitor/v1/scripts/scripts_pb';

const mocks = vi.hoisted(() => ({ protoFetch: vi.fn() }));
vi.mock('../../../shared/api/apiFetch', () => ({
  protoFetch: mocks.protoFetch,
  extractErrorMessage: (error: unknown, fallback: string) => error instanceof Error ? error.message : fallback,
}));

const script = create(InvestigationScriptSchema, {
  id: 'disk-check', name: 'Disk check', description: 'Inspect disk pressure', category: 'storage', author: 'system',
  enabled: true, executionMode: 'native', createdAt: timestampFromDate(new Date('2026-01-01T00:00:00Z')),
});
const secondScript = create(InvestigationScriptSchema, {
  id: 'network-check', name: 'Network check', description: 'Inspect network', category: 'network', author: 'system', enabled: false,
});

describe('InvestigationScriptsPage', () => {
  afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); });
  beforeEach(() => { mocks.protoFetch.mockReset(); });

  it('lists, filters, opens source in the shared editor, creates, and refreshes', async () => {
    const onOpen = vi.fn();
    mocks.protoFetch
      .mockResolvedValueOnce({ scripts: [script, secondScript] })
      .mockResolvedValueOnce({ script, content: '#!/bin/sh\necho disk' })
      .mockResolvedValueOnce({ scripts: [script] });
    render(<InvestigationScriptsPage onOpenScriptEditor={onOpen} />);

    expect(await screen.findByRole('heading', { name: 'Scripts' })).toBeInTheDocument();
    expect(screen.getByRole('searchbox', { name: 'Search scripts' })).toBeInTheDocument();
    const diskItem = screen.getByRole('button', { name: /Disk check/ });
    expect(diskItem).toHaveAccessibleDescription(/typed collector queries/);
    expect(screen.getByText('Enabled')).toBeVisible();
    expect(diskItem).not.toHaveTextContent('NATIVE QUERY');
    fireEvent.change(screen.getByPlaceholderText('Search scripts'), { target: { value: 'network' } });
    expect(screen.getByRole('button', { name: /Network check/ })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Disk check/ })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Clear search' }));

    fireEvent.click(screen.getByRole('button', { name: /Disk check/ }));
    await waitFor(() => { expect(onOpen).toHaveBeenCalledWith(script, '#!/bin/sh\necho disk', 'view'); });
    fireEvent.click(screen.getByRole('button', { name: /New script/ }));
    expect(onOpen).toHaveBeenLastCalledWith(undefined, '', 'create');
    fireEvent.click(screen.getByRole('button', { name: /Refresh/ }));
    expect(screen.getByRole('button', { name: /Disk check/ })).toBeInTheDocument();
    expect(screen.queryByText('Loading scripts')).not.toBeInTheDocument();
    await waitFor(() => { expect(mocks.protoFetch).toHaveBeenCalledTimes(3); });
  });

  it('ends a stalled inventory read with a retryable error', async () => {
    vi.useFakeTimers();
    mocks.protoFetch.mockReturnValue(new Promise(() => {}));
    render(<InvestigationScriptsPage onOpenScriptEditor={vi.fn()} />);

    await act(async () => { await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS); });
    expect(screen.getByRole('alert')).toHaveTextContent('Request timed out after 15 seconds.');
    expect(screen.queryByText('No scripts available')).not.toBeInTheDocument();
    expect(screen.queryByText('Loading scripts')).not.toBeInTheDocument();
  });

  it('keeps the latest selection when a slower source request finishes late', async () => {
    const pending: Array<{ url: string; resolve: (value: { content: string; script?: typeof script }) => void }> = [];
    mocks.protoFetch.mockImplementation((url: string) => url === '/investigations/scripts'
      ? Promise.resolve({ scripts: [script, secondScript] })
      : new Promise(resolve => pending.push({ url, resolve })));
    const onOpen = vi.fn();
    render(<InvestigationScriptsPage onOpenScriptEditor={onOpen} />);

    fireEvent.click(await screen.findByRole('button', { name: /Disk check/ }));
    fireEvent.click(screen.getByRole('button', { name: /Network check/ }));
    expect(pending).toHaveLength(2);
    expect(screen.getByRole('button', { name: /Network check/ })).toHaveAttribute('aria-busy', 'true');
    pending[1]?.resolve({ script: secondScript, content: 'network source' });
    await waitFor(() => { expect(onOpen).toHaveBeenCalledWith(secondScript, 'network source', 'view'); });
    await waitFor(() => expect(screen.getByRole('button', { name: /Network check/ })).not.toHaveAttribute('aria-busy', 'true'));
    pending[0]?.resolve({ script, content: 'stale disk source' });
    await waitFor(() => { expect(pending[0]?.url).toContain('/disk-check'); });
    expect(onOpen).toHaveBeenCalledTimes(1);
  });

  it('shows source failures and retries the selected script', async () => {
    mocks.protoFetch
      .mockResolvedValueOnce({ scripts: [script] })
      .mockRejectedValueOnce(new Error('content unavailable'))
      .mockResolvedValueOnce({ script, content: 'recovered source' });
    const onOpen = vi.fn();
    render(<InvestigationScriptsPage onOpenScriptEditor={onOpen} />);

    fireEvent.click(await screen.findByRole('button', { name: /Disk check/ }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not load script source');
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() => { expect(onOpen).toHaveBeenCalledWith(script, 'recovered source', 'view'); });
  });
});
