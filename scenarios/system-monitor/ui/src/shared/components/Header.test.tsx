import { fireEvent, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders as render } from '../../test-utils/renderWithProviders';
import type { InvestigationAgentState } from '../../types';
import type { SystemHealthStatus } from '../../features/monitoring/model';
import { Header } from './Header';

const renderHeader = () => {
  const onToggleMonitoring = vi.fn().mockResolvedValue(undefined);
  const onRefreshHealth = vi.fn().mockResolvedValue(undefined);
  const onToggleTerminal = vi.fn();
  const onOpenSettings = vi.fn();
  const props = {
    agents: [] as InvestigationAgentState[],
    onStopAgent: vi.fn().mockResolvedValue(undefined),
    stoppingAgentIds: new Set<string>(),
    agentErrors: {},
    onToggleTerminal,
    onOpenSettings,
    healthStatus: { status: 'healthy', processor_active: false } as SystemHealthStatus,
    healthError: null,
    onToggleMonitoring,
    onRefreshHealth,
    isLoadingHealth: false,
  };
  return { ...render(<Header {...props} />), onToggleMonitoring, onRefreshHealth };
};

describe('Header shell slot', () => {
  it('leaves primary navigation to VegaShell instead of creating a second route list', () => {
    renderHeader();
    expect(screen.queryByRole('navigation', { name: /primary navigation/i })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /open navigation/i })).not.toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: 'Shared time range' })).toHaveAttribute('data-variant', 'toolbar');
    expect(screen.queryByRole('button', { name: 'Open controls' })).not.toBeInTheDocument();
    const tools = screen.getByRole('button', { name: 'Open tools' });
    expect(tools).toHaveAttribute('data-rcl-icon-button');
    expect(screen.queryByRole('button', { name: 'Switch to light appearance' })).not.toBeInTheDocument();
    fireEvent.click(tools);
    expect(screen.getByRole('dialog', { name: 'System tools' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Switch to light appearance' })).toBeInTheDocument();
  });

  it('uses the RCL phone controls surface and returns focus after Escape', () => {
    vi.spyOn(window, 'matchMedia').mockImplementation(query => ({
      matches: query === '(max-width: 56.25rem)',
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }));
    renderHeader();
    const trigger = screen.getByRole('button', { name: 'Open controls' });
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByRole('dialog', { name: 'System controls' })).toBeInTheDocument();
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
    expect(document.activeElement).toBe(trigger);
  });

  it('names the machine in view, reaches linking from the picker, and disables local output remotely', () => {
    const onAddMachine = vi.fn();
    render(<Header
      agents={[]}
      onStopAgent={vi.fn().mockResolvedValue(undefined)}
      stoppingAgentIds={new Set()}
      agentErrors={{}}
      onToggleTerminal={vi.fn()}
      onOpenSettings={vi.fn()}
      healthStatus={null}
      healthError={null}
      onToggleMonitoring={vi.fn().mockResolvedValue(undefined)}
      onRefreshHealth={vi.fn().mockResolvedValue(undefined)}
      isLoadingHealth={false}
      machines={[
        { id: '', name: 'This machine', os: 'linux', arch: 'x86_64', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local' },
        { id: 'mac-node', name: 'Mac mini', os: 'darwin', arch: 'amd64', online: true, heartbeat_fresh: true, heartbeat_age_seconds: 8, dispatchable: true, status: 'online', grant: 'Read only; changes are not permitted', grant_level: 'read', scopes: ['system-monitor:read', 'vrooli-bridge:read'] },
        { id: 'gone', name: 'swarminator', os: 'linux', arch: 'amd64', online: false, heartbeat_fresh: false, heartbeat_age_seconds: 639479, dispatchable: false, status: 'offline', readiness: [{ identity: 'heartbeat_fresh', passed: false }] }
      ]}
      selectedMachineID="mac-node"
      onSelectMachine={vi.fn()}
      onAddMachine={onAddMachine}
      terminalDisabledReason="System output is local to this computer"
    />);

    // The trigger names the subject without being opened; a reader must never
    // have to open a menu to learn which machine they are looking at.
    const machinePicker = screen.getByTestId('machine-picker');
    expect(machinePicker).toHaveTextContent('Mac mini');
    expect(machinePicker.closest('.app-header-machine')).toBeInTheDocument();
    expect(machinePicker.closest('[data-rcl-popover-content]')).toBeNull();
    expect(screen.getByText('Agent and collection controls are local to this computer')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Open tools' }));
    expect(screen.getByRole('button', { name: 'Settings are local to this computer' })).toBeDisabled();
    fireEvent.click(screen.getByTestId('machine-picker'));

    // Reachability is stated in the picker, not as an error after choosing.
    expect(screen.getByRole('option', { name: /Mac mini/ })).toHaveTextContent('darwin · amd64 · 8s ago');
    expect(screen.getByRole('option', { name: /swarminator/ })).toHaveTextContent('not responding · 7d ago');

    // The grant is legible before any action is offered.
    expect(screen.getByRole('option', { name: /This machine/ })).toHaveTextContent('linux · x86_64');

    fireEvent.click(screen.getByTestId('add-machine'));
    expect(onAddMachine).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('button', { name: 'Open tools' }));
    expect(screen.getByRole('button', { name: 'System output is local to this computer' })).toBeDisabled();
  });

  it('offers linking even when the only machine is this computer', () => {
    const onAddMachine = vi.fn();
    render(<Header
      agents={[]}
      onStopAgent={vi.fn().mockResolvedValue(undefined)}
      stoppingAgentIds={new Set()}
      agentErrors={{}}
      onToggleTerminal={vi.fn()}
      onOpenSettings={vi.fn()}
      healthStatus={null}
      healthError={null}
      onToggleMonitoring={vi.fn().mockResolvedValue(undefined)}
      onRefreshHealth={vi.fn().mockResolvedValue(undefined)}
      isLoadingHealth={false}
      machines={[{ id: '', name: 'This machine', os: 'linux', arch: 'x86_64', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local' }]}
      selectedMachineID=""
      onSelectMachine={vi.fn()}
      onAddMachine={onAddMachine}
    />);

    fireEvent.click(screen.getByTestId('machine-picker'));
    // A fleet of one must still reach linking from here: routing that through
    // vrooli-bridge is the detour this control exists to remove.
    expect(screen.getByTestId('add-machine')).toBeInTheDocument();
  });
});
