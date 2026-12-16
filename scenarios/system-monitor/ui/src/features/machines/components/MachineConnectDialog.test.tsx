import { fireEvent, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '../../../test-utils/renderWithProviders';
import { MachineConnectDialog } from './MachineConnectDialog';

const api = vi.hoisted(() => ({
  fetchMachineConnect: vi.fn(),
  issueMachinePairingCode: vi.fn(),
  decideMachinePairingRequest: vi.fn(),
  grantMachineMonitorAccess: vi.fn(),
  renameMachine: vi.fn(),
  applyMachinePermissions: vi.fn(),
  forgetMachine: vi.fn(),
}));
vi.mock('../api', () => api);

const connectState = {
  bridge_available: true,
  enrollment_available: true,
  local: {
    id: 'control', name: 'swarminator', online: true, heartbeat_fresh: true,
    dispatchable: true, status: 'NODE_STATUS_ONLINE', read_access: false, grant_level: 'none',
    scopes: ['vrooli-bridge:write'],
  },
  pending_requests: [{
    id: 'req-1', name: 'cedar-01', os: 'linux', arch: 'amd64', endpoint: '10.0.0.5',
    confirmation_words: ['amber', 'cedar', 'harbor'], key_fingerprint: 'SHA256:abc',
  }],
  presets: [
    { name: 'read-only', description: 'Read status and telemetry', scopes: ['system-monitor:read', 'vrooli-bridge:read'], grant_level: 'read', withholds: ['write'] },
    { name: 'operate', description: 'Operate', scopes: ['system-monitor:read', 'system-monitor:write', 'vrooli-bridge:read'], grant_level: 'operate', elevated: true },
  ],
};

const linkedMachine = {
  id: 'mini', name: 'minimouse', os: 'darwin', arch: 'amd64', online: true, heartbeat_fresh: true,
  heartbeat_age_seconds: 4, dispatchable: true, status: 'NODE_STATUS_ONLINE', grant_level: 'read' as const,
  read_access: true, scopes: ['system-monitor:read', 'vrooli-bridge:read'],
};

describe('MachineConnectDialog', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.fetchMachineConnect.mockResolvedValue(connectState);
    api.issueMachinePairingCode.mockResolvedValue({
      code: 'pair-code-xyz', control_plane_public_key: 'cp-public-key', preset: 'read-only',
      scopes: ['system-monitor:read', 'vrooli-bridge:read'], expires_at: new Date(Date.now() + 600_000).toISOString(),
    });
    api.decideMachinePairingRequest.mockResolvedValue({ node_id: 'node-new', approved: true });
    api.grantMachineMonitorAccess.mockResolvedValue({ id: 'control', read_access: true, grant_level: 'read', grant: 'Read only', scopes: [] });
    api.renameMachine.mockResolvedValue({ id: 'mini', name: 'mini-renamed', read_access: true, grant_level: 'read', grant: 'Read only', scopes: ['system-monitor:read', 'vrooli-bridge:read'] });
    api.applyMachinePermissions.mockResolvedValue({ id: 'mini', name: 'minimouse', read_access: true, grant_level: 'operate', grant: 'Read and operate', scopes: ['system-monitor:read', 'system-monitor:write', 'vrooli-bridge:read'] });
    api.forgetMachine.mockResolvedValue({ id: 'mini', removed: true });
  });

  it('shows the local bridge state and approves a verified pending identity', async () => {
    const onRefresh = vi.fn();
    renderWithProviders(<MachineConnectDialog open onClose={vi.fn()} onRefresh={onRefresh} localMachine={{ id: '', name: 'This machine', os: 'linux', arch: 'amd64', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local', bridge: { ...connectState.local, grant_level: 'none' } }} />);
    expect(await screen.findByText('Bridge connected')).toBeVisible();
    expect(screen.getByTestId('pairing-request-words')).toHaveTextContent('amber cedar harbor');
    const approve = screen.getByRole('button', { name: 'Approve cedar-01' });
    expect(approve).toBeDisabled();
    fireEvent.click(screen.getByRole('checkbox', { name: /verified these words match/i }));
    expect(approve).toBeEnabled();
    fireEvent.click(approve);
    await waitFor(() => {
      expect(api.decideMachinePairingRequest).toHaveBeenCalledWith('req-1', {
        approve: true, preset: 'read-only', confirmation_words: ['amber', 'cedar', 'harbor'],
      });
    });
    expect(onRefresh).toHaveBeenCalled();
  });

  it('creates a pairing code using the selected preset and shows it once', async () => {
    renderWithProviders(<MachineConnectDialog open onClose={vi.fn()} />);
    await screen.findByText('Link a new machine');
    fireEvent.change(screen.getByPlaceholderText('e.g. cedar-01'), { target: { value: 'cedar-02' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create pairing code' }));
    await waitFor(() => { expect(api.issueMachinePairingCode).toHaveBeenCalledWith({ name: 'cedar-02', preset: 'read-only' }); });
    expect(await screen.findByText('pair-code-xyz')).toBeVisible();
    expect(screen.getByText('cp-public-key')).toBeVisible();
    expect(screen.getByText(/Expires in \d+:\d+/)).toBeVisible();
  });

  it('renames, changes permissions and forgets a linked machine with explicit confirmation', async () => {
    const onRefresh = vi.fn();
    renderWithProviders(<MachineConnectDialog open onClose={vi.fn()} onRefresh={onRefresh} machines={[linkedMachine]} />);
    await screen.findByText('Linked machines');
    fireEvent.click(screen.getByText('minimouse'));

    const nameInput = screen.getByLabelText('Rename minimouse');
    fireEvent.change(nameInput, { target: { value: 'mini-renamed' } });
    fireEvent.click(screen.getByRole('button', { name: 'Rename' }));
    await waitFor(() => { expect(api.renameMachine).toHaveBeenCalledWith('mini', 'mini-renamed'); });

    const permission = screen.getByLabelText('Permissions for minimouse');
    fireEvent.change(permission, { target: { value: 'operate' } });
    const apply = screen.getByRole('button', { name: 'Apply permissions' });
    expect(apply).toBeDisabled();
    fireEvent.click(screen.getByRole('checkbox', { name: /grants write or destructive authority on minimouse/i }));
    expect(apply).toBeEnabled();
    fireEvent.click(apply);
    await waitFor(() => { expect(api.applyMachinePermissions).toHaveBeenCalledWith('mini', { preset: 'operate', confirm: true }); });

    fireEvent.click(screen.getByRole('button', { name: 'Forget machine…' }));
    const confirm = screen.getByLabelText('Confirm forgetting minimouse');
    const forget = screen.getByRole('button', { name: 'Forget minimouse' });
    expect(forget).toBeDisabled();
    fireEvent.change(confirm, { target: { value: 'minimouse' } });
    expect(forget).toBeEnabled();
    fireEvent.click(forget);
    await waitFor(() => { expect(api.forgetMachine).toHaveBeenCalledWith('mini', 'minimouse'); });
    expect(onRefresh).toHaveBeenCalled();
  });

  it('repairs the local node scope without duplicating the local machine', async () => {
    const onRefresh = vi.fn();
    renderWithProviders(<MachineConnectDialog open onClose={vi.fn()} onRefresh={onRefresh} />);
    const grant = await screen.findByRole('button', { name: /Grant monitor read access/i });
    fireEvent.click(grant);
    await waitFor(() => { expect(api.grantMachineMonitorAccess).toHaveBeenCalledWith('control'); });
    expect(onRefresh).toHaveBeenCalled();
    expect(screen.getByText(/one current node per machine/i)).toBeVisible();
  });

  it('explains an offline linked machine with last-seen and readiness detail', async () => {
    const offlineMachine = {
      ...linkedMachine,
      online: false,
      heartbeat_fresh: false,
      heartbeat_age_seconds: 3600,
      dispatchable: false,
      status: 'NODE_STATUS_OFFLINE',
      readiness: [
        { identity: 'heartbeat_fresh', passed: false },
        { identity: 'channel_held', passed: false },
      ],
    };
    renderWithProviders(<MachineConnectDialog open onClose={vi.fn()} machines={[offlineMachine]} />);
    await screen.findByText('Linked machines');
    expect(screen.getByText(/last seen 1h ago/i)).toBeVisible();
    fireEvent.click(screen.getByText('minimouse'));
    expect(screen.getByText('Connection check')).toBeVisible();
    expect(screen.getByText(/heartbeat fresh/i)).toBeVisible();
    expect(screen.getByText(/start or restart the vrooli bridge node agent/i)).toBeVisible();
  });

  it('keeps local monitoring available when Bridge is unavailable', async () => {
    api.fetchMachineConnect.mockResolvedValue({
      bridge_available: false, enrollment_available: false,
      error: 'Vrooli Bridge is unavailable.', pending_requests: [], presets: [],
    });
    renderWithProviders(<MachineConnectDialog open onClose={vi.fn()} />);
    expect(await screen.findByText('Vrooli Bridge is unavailable')).toBeVisible();
    expect(screen.getByText('This computer')).toBeVisible();
    expect(screen.getByText('Local only')).toBeVisible();
  });
});
