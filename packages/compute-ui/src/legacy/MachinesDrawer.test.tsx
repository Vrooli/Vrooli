import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { MachinesDrawer } from './MachinesDrawer';
import type { ComputeClient, ComputeCatalogue, ComputeInstance, ComputeQuote, ComputeSpendReceipt, MachineConnectClient, MachineConnectState, MachineEntry } from './types';

const localMachine: MachineEntry = { id: '', name: 'This machine', kind: 'local', status: 'Online', tone: 'ok', ownership: 'Local', detail: 'linux/amd64', selected: true };
const linkedMachine: MachineEntry = {
  id: 'mini', name: 'minimouse', kind: 'linked', status: 'Online', tone: 'ok', ownership: 'Linked',
  os: 'darwin', arch: 'amd64', online: true, heartbeat_fresh: true, heartbeat_age_seconds: 4, dispatchable: true,
  read_access: true, grant_level: 'read', grant: 'Read only', scopes: ['system-monitor:read', 'vrooli-bridge:read'],
};

function connectFixture(overrides: Partial<MachineConnectClient> = {}): MachineConnectClient {
  const state: MachineConnectState = {
    bridge_available: true,
    enrollment_available: true,
    local: { id: 'control', name: 'swarminator', online: true, heartbeat_fresh: true, dispatchable: true, status: 'NODE_STATUS_ONLINE', read_access: true, grant_level: 'read', scopes: ['system-monitor:read'] },
    pending_requests: [{ id: 'req-1', name: 'cedar-01', os: 'linux', arch: 'amd64', endpoint: '10.0.0.5', confirmation_words: ['amber', 'cedar', 'harbor'], key_fingerprint: 'SHA256:fixture' }],
    presets: [
      { name: 'read-only', description: 'Read status and telemetry', scopes: ['system-monitor:read', 'vrooli-bridge:read'], grant_level: 'read', withholds: ['write'] },
      { name: 'operate', description: 'Read and operate', scopes: ['system-monitor:read', 'system-monitor:write', 'vrooli-bridge:read', 'vrooli-bridge:write'], grant_level: 'operate', elevated: true },
    ],
  };
  return {
    load: vi.fn().mockResolvedValue(state),
    issuePairingCode: vi.fn().mockResolvedValue({ code: 'pair-code', control_plane_public_key: 'cp-key', preset: 'read-only', scopes: ['system-monitor:read'], expires_at: '2099-01-01T00:00:00Z' }),
    decideRequest: vi.fn().mockResolvedValue({ approved: true }),
    grantAccess: vi.fn().mockResolvedValue({ id: 'control', read_access: true, grant_level: 'read', grant: 'Read only', scopes: [] }),
    rename: vi.fn().mockResolvedValue({ id: 'mini', name: 'mini-renamed', read_access: true, grant_level: 'read', grant: 'Read only', scopes: [] }),
    applyPermissions: vi.fn().mockResolvedValue({ id: 'mini', name: 'minimouse', read_access: true, grant_level: 'operate', grant: 'Read and operate', scopes: [] }),
    forget: vi.fn().mockResolvedValue({ id: 'mini', removed: true }),
    ...overrides,
  };
}

const catalogue: ComputeCatalogue = {
  provider_actions: true,
  providers: [{
    id: 'hetzner', name: 'Hetzner Cloud',
    offers: [{ id: 'cx23', label: 'CX23', vcpu_count: 2, memory_gb: 4, regions: ['nbg1', 'fsn1'] }],
    readiness: {
      current: 'purchase_enabled', purchase_enabled: true,
      prices: [{ provider: 'hetzner', offer_id: 'cx23', region: 'nbg1', size: 'cx23', currency: 'EUR', server_minor_per_month: 400, ipv4_minor_per_month: 50, tax_basis: 'pre-tax', expires_at: '2099-01-01T00:00:00Z' }],
    },
  }],
};

const instance: ComputeInstance = {
  id: 'inst-12345678', provider: 'hetzner', state: 'INSTANCE_STATE_RUNNING', region: 'nbg1', size: 'cx23',
  image: 'ubuntu-24.04', expires_at: '2099-01-01T06:00:00Z', created_at: '2098-12-31T23:00:00Z',
  elapsed_cost: 0.08, remaining_seconds: 25200, spend_idempotency_key: 'spend-key-12345678', bridge_machine_id: 'bridge-machine',
};

const quote: ComputeQuote = {
  review_digest: 'digest-1', provider: 'hetzner', region: 'nbg1', size: 'cx23', image: 'ubuntu-24.04', lifetime_seconds: 21600,
  currency: 'EUR', tax_basis: 'pre-tax', server_minor_per_month: 400, ipv4_minor_per_month: 50, total_minor_per_month: 450,
  cap_monthly_minor: 709, within_cap: true, offer_id: 'cx23', purchase_ready: true, expires_at: '2099-01-01T00:10:00Z',
  observed_at: '2099-01-01T00:00:00Z', source_url: 'https://example.test/price', source_version: 'fixture-1', payer_reference: 'payer-1',
};

function computeFixture(overrides: Partial<ComputeClient> = {}): ComputeClient {
  return {
    providers: vi.fn().mockResolvedValue(catalogue),
    preview: vi.fn().mockResolvedValue(quote),
    request: vi.fn().mockResolvedValue({ instance }),
    instances: vi.fn().mockResolvedValue([instance]),
    instance: vi.fn().mockResolvedValue({ instance, release_review: 'release-review' }),
    release: vi.fn().mockResolvedValue({ instance: { ...instance, state: 'INSTANCE_STATE_DESTROYED', destroyed_at: '2099-01-01T01:00:00Z' }, receipt: { idempotency_key: 'release-key', owner: 'me', instance_id: instance.id, provider: 'hetzner', provider_instance_id: 'provider-1', action: 'release', state: 'RELEASE_STATE_RELEASED' } }),
    spendReceipt: vi.fn(async (key: string) => ({ idempotency_key: key, provider: 'hetzner', offer_id: 'cx23', region: 'nbg1', size: 'cx23', currency: 'EUR', total_minor_per_month: 450, tax_basis: 'pre-tax', quote_state: 'approved', cap_monthly_minor: 709, admission_decision: 'approved', request_state: 'fulfilled', instance_id: instance.id })),
    releaseReceipt: vi.fn().mockResolvedValue({ receipt: { idempotency_key: 'release-key', owner: 'me', instance_id: instance.id, provider: 'hetzner', provider_instance_id: 'provider-1', action: 'release', state: 'RELEASE_STATE_AMBIGUOUS', reason: 'provider readback pending' } }),
    ...overrides,
  };
}

describe('MachinesDrawer', () => {
  it('lists local and rental machines and opens the rent flow from the cloud hero', async () => {
    const user = userEvent.setup();
    const compute = computeFixture();
    render(<MachinesDrawer open onClose={vi.fn()} machines={[localMachine, linkedMachine]} compute={compute} />);
    expect(screen.getByRole('dialog', { name: 'Machines' })).toBeInTheDocument();
    expect(screen.getByText('This machine')).toBeInTheDocument();
    expect(await screen.findByText('inst-123')).toBeInTheDocument();
    expect(screen.getByText('Need more room?')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Rent a machine/ }));
    expect(await screen.findByRole('option', { name: 'Hetzner Cloud' })).toBeInTheDocument();
  });

  it('previews a quote, orders explicitly and resolves the receipt', async () => {
    const user = userEvent.setup();
    const compute = computeFixture();
    const onOrdered = vi.fn();
    render(<MachinesDrawer open initialView="rent" onClose={vi.fn()} compute={compute} onLinkMachine={undefined} />);
    await screen.findByRole('option', { name: 'Hetzner Cloud' });
    await user.click(screen.getByRole('button', { name: /Review rental/ }));
    expect(await screen.findByRole('heading', { name: 'Review rental' })).toBeInTheDocument();
    expect(screen.getAllByText(/4\.50/).length).toBeGreaterThan(0);
    await user.click(screen.getByRole('button', { name: /Confirm rental/ }));
    await waitFor(() => { expect(compute.request).toHaveBeenCalledOnce(); });
    expect(compute.request).toHaveBeenCalledWith(expect.objectContaining({ provider: 'hetzner', region: 'nbg1', size: 'cx23', review_digest: 'digest-1' }));
    expect(await screen.findByRole('button', { name: /Open machine/ })).toBeInTheDocument();
    expect(compute.spendReceipt).toHaveBeenCalled();
  });

  it('recovers a lost order reply by the same request key', async () => {
    const user = userEvent.setup();
    const request = vi.fn().mockRejectedValue(new Error('connection reset'));
    const compute = computeFixture({ request });
    render(<MachinesDrawer open initialView="rent" onClose={vi.fn()} compute={compute} />);
    await screen.findByRole('option', { name: 'Hetzner Cloud' });
    await user.click(screen.getByRole('button', { name: /Review rental/ }));
    await screen.findByRole('heading', { name: 'Review rental' });
    await user.click(screen.getByRole('button', { name: /Confirm rental/ }));
    await waitFor(() => { expect(compute.spendReceipt).toHaveBeenCalled(); });
    expect(await screen.findByRole('button', { name: /Open machine/ })).toBeInTheDocument();
    expect(screen.getByText(/connection reset|Request accepted/)).toBeInTheDocument();
  });

  it('shows a quote refusal instead of allowing an order', async () => {
    const user = userEvent.setup();
    const compute = computeFixture({
      preview: vi.fn().mockResolvedValue({ ...quote, purchase_ready: false, review_digest: '', unavailable_reason: 'Verify the linked subscription session before ordering.' }),
    });
    render(<MachinesDrawer open initialView="rent" onClose={vi.fn()} compute={compute} />);
    await screen.findByRole('option', { name: 'Hetzner Cloud' });
    await user.click(screen.getByRole('button', { name: /Review rental/ }));
    expect(await screen.findByText('Verify the linked subscription session before ordering.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Confirm rental/ })).toBeDisabled();
  });

  it('opens a rental, confirms deletion by name and checks an unsettled receipt', async () => {
    const user = userEvent.setup();
    const compute = computeFixture({
      releaseReceipt: vi.fn().mockResolvedValue({ receipt: { idempotency_key: 'release-key', owner: 'me', instance_id: instance.id, provider: 'hetzner', provider_instance_id: 'provider-1', action: 'release', state: 'RELEASE_STATE_AMBIGUOUS', reason: 'provider readback pending' } }),
    });
    render(<MachinesDrawer open onClose={vi.fn()} compute={compute} />);
    await screen.findByText('inst-123');
    await user.click(screen.getByRole('button', { name: /inst-123/ }));
    expect(await screen.findByRole('button', { name: 'Delete machine' })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Delete machine' }));
    const confirm = screen.getByLabelText('Confirm deleting inst-123');
    const deleteButton = screen.getByRole('button', { name: 'Delete inst-123' });
    expect(deleteButton).toBeDisabled();
    await user.type(confirm, 'inst-123');
    await user.click(deleteButton);
    await waitFor(() => { expect(compute.release).toHaveBeenCalledOnce(); });
    expect(compute.release).toHaveBeenCalledWith(instance.id, expect.objectContaining({ release_review: 'release-review', idempotency_key: expect.stringContaining('release-') }));
    expect(await screen.findByText(/Deletion is not verified/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Check status/ }));
    expect(compute.releaseReceipt).toHaveBeenCalled();
  });

  it('links an existing machine with verified words, rename, confirmed permissions and forget', async () => {
    const user = userEvent.setup();
    const connect = connectFixture();
    render(<MachinesDrawer open initialView="link" onClose={vi.fn()} machines={[localMachine, { ...linkedMachine, pending_requests: undefined } as MachineEntry]} connect={connect} />);
    expect(await screen.findByTestId('pairing-request-words')).toHaveTextContent('amber cedar harbor');
    expect(screen.getByText('This machine')).toBeInTheDocument();
    expect(screen.getByText(/Bridge node swarminator/)).toBeInTheDocument();
    expect(screen.getByText('Granted')).toBeInTheDocument();
    await user.click(screen.getByText('I verified these words match the machine joining the fleet.'));
    await user.click(screen.getByRole('button', { name: 'Approve cedar-01' }));
    await waitFor(() => { expect(connect.decideRequest).toHaveBeenCalledWith('req-1', { approve: true, preset: 'read-only', confirmation_words: ['amber', 'cedar', 'harbor'] }); });

    await user.click(screen.getByText('minimouse'));
    await user.clear(screen.getByLabelText('Rename minimouse'));
    await user.type(screen.getByLabelText('Rename minimouse'), 'mini-renamed');
    await user.click(screen.getByRole('button', { name: 'Rename' }));
    await waitFor(() => { expect(connect.rename).toHaveBeenCalledWith('mini', 'mini-renamed'); });

    await user.selectOptions(screen.getByLabelText('Permissions for minimouse'), 'operate');
    const apply = screen.getByRole('button', { name: 'Apply permissions' });
    expect(apply).toBeDisabled();
    await user.click(screen.getByLabelText(/I confirm this grants write or destructive authority/));
    await user.click(apply);
    await waitFor(() => { expect(connect.applyPermissions).toHaveBeenCalledWith('mini', { preset: 'operate', confirm: true }); });

    await user.click(screen.getByRole('button', { name: 'Forget machine…' }));
    await user.type(screen.getByLabelText('Confirm forgetting minimouse'), 'minimouse');
    await user.click(screen.getByRole('button', { name: 'Forget minimouse' }));
    await waitFor(() => { expect(connect.forget).toHaveBeenCalledWith('mini', 'minimouse'); });

    await user.type(screen.getByPlaceholderText('e.g. cedar-01'), 'cedar-02');
    await user.click(screen.getByRole('button', { name: 'Create pairing code' }));
    await waitFor(() => { expect(connect.issuePairingCode).toHaveBeenCalledWith({ name: 'cedar-02', preset: 'read-only' }); });
    expect(await screen.findByText('pair-code')).toBeInTheDocument();
    expect(screen.getByText(/Expires in/)).toBeInTheDocument();
  });

  it('passes a job demand into the rent flow and blocks undersized offers', async () => {
    const user = userEvent.setup();
    const compute = computeFixture();
    render(<MachinesDrawer open initialView="rent" onClose={vi.fn()} compute={compute} rentalDemand={{ cores: 8, memoryGb: 16 }} />);
    await screen.findByRole('option', { name: 'Hetzner Cloud' });
    expect(screen.getByText(/Job needs 8 cores/)).toBeInTheDocument();
    expect(screen.getByText(/This size is smaller than the job requires/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Review rental/ })).toBeDisabled();
  });

  it('shows a linked machine connection summary and offers monitor read access', async () => {
    const user = userEvent.setup();
    const connect = connectFixture();
    render(<MachinesDrawer open initialView="link" onClose={vi.fn()}
      machines={[localMachine, { ...linkedMachine, read_access: false, grant_level: 'none', scopes: ['vrooli-bridge:write'] }]} connect={connect} />);
    await user.click(await screen.findByText('minimouse'));
    expect(screen.getByText(/Bridge heartbeat fresh · last seen 4 s ago/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Grant monitor read access' }));
    await waitFor(() => { expect(connect.grantAccess).toHaveBeenCalledWith('mini'); });
  });

  it('shows an offline linked machine heartbeat and readiness diagnostic', async () => {
    const user = userEvent.setup();
    const connect = connectFixture();
    render(<MachinesDrawer open initialView="link" onClose={vi.fn()}
      machines={[localMachine, { ...linkedMachine, online: false, heartbeat_fresh: false, heartbeat_age_seconds: 172800,
        dispatchable: false, readiness: [{ identity: 'registry_record', passed: true }, { identity: 'heartbeat_fresh', passed: false }] }]} connect={connect} />);
    await user.click(await screen.findByText('minimouse'));
    expect(screen.getByText(/Bridge heartbeat missing · last seen 2 d ago/)).toBeInTheDocument();
    expect(screen.getByText('Connection check')).toBeInTheDocument();
    expect(screen.getByText('heartbeat fresh')).toBeInTheDocument();
  });

  it('shows Bridge unavailable with a retry', async () => {
    const user = userEvent.setup();
    const connect = connectFixture();
    vi.mocked(connect.load).mockResolvedValueOnce({
      bridge_available: false, enrollment_available: false, error: 'Bridge did not answer.',
      pending_requests: [], presets: [],
    });
    render(<MachinesDrawer open initialView="link" onClose={vi.fn()}
      machines={[localMachine]} connect={connect} />);
    expect(await screen.findByText('Vrooli Bridge unavailable')).toBeInTheDocument();
    expect(screen.getByText('Bridge did not answer.')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Check Bridge again' }));
    await waitFor(() => { expect(connect.load).toHaveBeenCalledTimes(2); });
  });

  it('renders scenario links without building them in the component', async () => {
    const user = userEvent.setup();
    const onLink = vi.fn();
    render(<MachinesDrawer open onClose={vi.fn()} machines={[localMachine]} onLinkMachine={onLink} externalLinks={[{ label: 'Open in Web Console', url: 'https://console.example.test/' }]} />);
    expect(screen.getByRole('link', { name: 'Open in Web Console' })).toHaveAttribute('href', 'https://console.example.test/');
    await user.click(screen.getByRole('button', { name: /Link an existing machine/ }));
    expect(onLink).toHaveBeenCalledOnce();
  });
});
