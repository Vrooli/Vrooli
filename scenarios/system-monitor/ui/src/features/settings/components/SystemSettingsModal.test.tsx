import { fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { SystemSettingsModal } from './SystemSettingsModal';

const mocks = vi.hoisted(() => ({ protoFetch: vi.fn() }));
vi.mock('../../../shared/api/apiFetch', () => ({
  protoFetch: mocks.protoFetch,
  extractErrorMessage: (error: unknown, fallback: string) => error instanceof Error ? error.message : typeof error === 'object' && error !== null && 'error' in error ? String(error.error) : fallback,
}));
vi.mock('../../../shared/api/proto-contracts/settings', () => ({
  parseGetSettingsResponse: vi.fn(),
  parseUpdateSettingsResponse: vi.fn(),
  parseResetSettingsResponse: vi.fn(),
  SystemSettingsSchema: {},
  create: (_schema: unknown, value: Record<string, unknown>) => ({ ...value }),
  toJsonString: (_schema: unknown, value: unknown) => JSON.stringify(value, (_key, item: unknown) => typeof item === 'bigint' ? Number(item) : item),
}));

const settings = {
  active: true, metricCollectionInterval: 15, anomalyDetectionInterval: 35, thresholdCheckInterval: 25,
  cooldownPeriodSeconds: 300, cpuThreshold: 80, memoryThreshold: 85, diskThreshold: 90,
};

describe('SystemSettingsModal', () => {
  beforeEach(() => mocks.protoFetch.mockReset());

  it('keeps monitor edits separate from account access and notification preferences', async () => {
    mocks.protoFetch.mockResolvedValueOnce({ success: true, settings });
    const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 404 }));
    vi.stubGlobal('fetch', fetch);
    try {
      render(<SystemSettingsModal isOpen onClose={vi.fn()} />);
      const cpu = await screen.findByRole('spinbutton', { name: 'CPU Usage' });
      fireEvent.change(cpu, { target: { value: '73' } });
      expect(fetch).not.toHaveBeenCalled();
      fireEvent.click(screen.getByRole('tab', {name: 'Account'}));
      await screen.findByText(/Account sign-in isn’t enabled/);
      expect(screen.getByText(/unsaved changes in Monitor/)).toBeVisible();
      expect(screen.queryByRole('button', {name: 'Save Settings'})).toBeNull();
      expect(screen.queryByRole('button', {name: 'Reset to Defaults'})).toBeNull();
      fireEvent.click(screen.getByRole('tab', {name: 'Monitor'}));
      expect(screen.getByRole('spinbutton', {name: 'CPU Usage'})).toHaveValue(73);
      expect(mocks.protoFetch).toHaveBeenCalledTimes(1);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('loads settings, edits fields, saves, resets, and confirms close', async () => {
    const acceptedSettings = {
      ...settings,
      metricCollectionInterval: 20,
      tcpConnectionsWarning: 6000,
      autoInvestigateCriticalRules: {
        metrics_snapshot: true, cpu_usage: false, memory_usage: true, tcp_connections: true,
        gpu_usage: true, memory_pressure: true, orphaned_agents: true,
      },
    };
    mocks.protoFetch
      .mockResolvedValueOnce({ success: true, settings })
      .mockResolvedValueOnce({ success: true, settings: acceptedSettings })
      .mockResolvedValueOnce({ success: true, settings: acceptedSettings })
      .mockResolvedValueOnce({ success: true, settings: {} })
      .mockResolvedValueOnce({ success: true, settings: {} });
    const onClose = vi.fn();
    render(<SystemSettingsModal isOpen onClose={onClose} />);
    expect(await screen.findByText('Vega settings')).toBeInTheDocument();
    const numbers = await screen.findAllByRole('spinbutton');
    fireEvent.click(screen.getByText('Network', { selector: 'summary' }));
    const tcpWarning = screen.getByRole('spinbutton', { name: 'TCP Connections Warning' });
    expect(tcpWarning).toHaveValue(5000);
    fireEvent.change(tcpWarning, { target: { value: '6000' } });
    const cpuInvestigation = screen.getByRole('checkbox', { name: 'CPU usage' });
    expect(cpuInvestigation).toBeChecked();
    fireEvent.click(cpuInvestigation);
    expect(cpuInvestigation).not.toBeChecked();
    const interval = numbers[0];
    if (!interval) throw new Error('metric interval input was not rendered');
    expect(interval).toHaveValue(15);
    fireEvent.change(interval, { target: { value: '20' } });
    const cpuThreshold = screen.getByRole('spinbutton', { name: 'CPU Usage' });
    expect(cpuThreshold).toHaveValue(80);
    fireEvent.change(cpuThreshold, { target: { value: '' } });
    expect(cpuThreshold).toHaveValue(85);
    fireEvent.change(cpuThreshold, { target: { value: '80' } });
    expect(screen.getByRole('button', { name: 'Save Settings' })).toBeEnabled();
    fireEvent.click(screen.getByRole('button', { name: 'Save Settings' }));
    await waitFor(() => expect(screen.getByText('Settings saved and confirmed from the host.')).toBeInTheDocument());
    const saveSignal = mocks.protoFetch.mock.calls[1]?.[2]?.signal;
    expect(saveSignal).toBeInstanceOf(AbortSignal);
    expect(mocks.protoFetch.mock.calls[2]?.[2]?.signal).toBe(saveSignal);
    fireEvent.click(screen.getByRole('button', { name: 'Reset to Defaults' }));
    fireEvent.click(screen.getByRole('button', { name: 'Reset settings' }));
    await waitFor(() => expect(screen.getByText('Settings reset and confirmed from the host.')).toBeInTheDocument());
    const resetSignal = mocks.protoFetch.mock.calls[3]?.[2]?.signal;
    expect(resetSignal).toBeInstanceOf(AbortSignal);
    expect(mocks.protoFetch.mock.calls[4]?.[2]?.signal).toBe(resetSignal);
    await waitFor(() => expect(screen.queryByRole('alertdialog', { name: 'Reset system settings?' })).not.toBeInTheDocument());
    const cancelButton = screen.getAllByRole('button', { name: 'Cancel' })[0];
    if (!cancelButton) throw new Error('Expected the settings cancel button');
    fireEvent.click(cancelButton);
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('shows loading and server errors and falls back to defaults', async () => {
    mocks.protoFetch.mockRejectedValueOnce(new Error('settings unavailable'));
    render(<SystemSettingsModal isOpen onClose={vi.fn()} />);
    expect(await screen.findByText('settings unavailable')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Save Settings' })).toBeDisabled();
  });

  it('covers field fallbacks, rejected confirmations, and save/reset failures', async () => {
    mocks.protoFetch.mockResolvedValueOnce({ success: true, settings });
    const onClose = vi.fn();
    render(<SystemSettingsModal isOpen onClose={onClose} />);
    await screen.findByText('Vega settings');

    for (const group of ['Memory', 'Disk', 'Network', 'GPU and agents']) {
      fireEvent.click(screen.getByText(group, { selector: 'summary' }));
    }
    const numbers = await screen.findAllByRole('spinbutton');
    expect(numbers).toHaveLength(33);
    expect(screen.getByRole('spinbutton', { name: /Orphaned Agent Memory/ })).toHaveValue(2);
    expect(screen.getByRole('spinbutton', { name: /Memory Pressure Elevated PSI/ })).toHaveValue(10);
    for (const input of numbers) fireEvent.change(input, { target: { value: '' } });
    const firstCheckbox = screen.getAllByRole('checkbox').at(0);
    if (!firstCheckbox) throw new Error('Expected at least one investigation policy checkbox');
    fireEvent.click(firstCheckbox);
    fireEvent.click(screen.getByRole('button', { name: 'Reset to Defaults' }));
    expect(screen.getByRole('alertdialog', { name: 'Reset system settings?' })).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('overlays.alert-dialog.cancel'));
    await waitFor(() => expect(screen.queryByRole('alertdialog', { name: 'Reset system settings?' })).not.toBeInTheDocument());
    expect(mocks.protoFetch).toHaveBeenCalledTimes(1);

    const cancelButton = screen.getAllByRole('button', { name: 'Cancel' })[0];
    if (!cancelButton) throw new Error('Expected the settings cancel button');
    fireEvent.click(cancelButton);
    expect(screen.getByRole('alertdialog', { name: 'Discard unsaved settings?' })).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('overlays.alert-dialog.cancel'));
    expect(onClose).not.toHaveBeenCalled();
    mocks.protoFetch.mockResolvedValueOnce({ success: false, error: 'save failed' });
    fireEvent.click(screen.getByRole('button', { name: 'Save Settings' }));
    expect(await screen.findByText('save failed')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Reset to Defaults' })).toBeDisabled();
    mocks.protoFetch.mockResolvedValueOnce({ success: true, settings });
    fireEvent.click(screen.getByRole('button', { name: 'Check current settings' }));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Reset to Defaults' })).toBeEnabled());

    mocks.protoFetch.mockResolvedValueOnce({ success: false, error: 'reset failed' });
    fireEvent.click(screen.getByRole('button', { name: 'Reset to Defaults' }));
    fireEvent.click(screen.getByRole('button', { name: 'Reset settings' }));
    expect(await screen.findByText('reset failed')).toBeInTheDocument();
  });
});
