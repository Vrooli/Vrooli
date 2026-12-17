import { fireEvent, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '../../test-utils/renderWithProviders';
import type { Machine } from '../../types';
import FleetPage from './FleetPage';

const fleet = vi.hoisted(() => ({ loadPage: vi.fn(() => () => undefined) }));
vi.mock('./fleet', async importOriginal => ({
  ...await importOriginal<typeof import('./fleet')>(),
  loadPage: fleet.loadPage,
}));
const api = vi.hoisted(() => ({ grantMachineMonitorAccess: vi.fn() }));
vi.mock('./api', () => api);

const machines: Machine[] = [
  {
    id: '', name: 'This machine', os: 'linux', arch: 'amd64', online: true, heartbeat_fresh: true,
    dispatchable: true, status: 'local', read_access: true,
    bridge: { id: 'control', name: 'swarminator', online: true, heartbeat_fresh: true, dispatchable: true, status: 'NODE_STATUS_ONLINE', read_access: false, grant_level: 'none' },
  },
  {
    id: 'mini', name: 'minimouse', os: 'darwin', arch: 'amd64', online: true, heartbeat_fresh: true,
    heartbeat_age_seconds: 4, dispatchable: true, status: 'NODE_STATUS_ONLINE', grant_level: 'none',
    scopes: ['vrooli-bridge:write'], read_access: false,
  },
  {
    id: 'offline', name: 'offline-box', os: 'linux', arch: 'amd64', online: false, heartbeat_fresh: false,
    heartbeat_age_seconds: 3600, dispatchable: false, status: 'NODE_STATUS_OFFLINE',
  },
];

describe('FleetPage machine connection actions', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.grantMachineMonitorAccess.mockResolvedValue({ id: 'mini', read_access: true, grant_level: 'read', grant: 'Read only', scopes: [] });
  });

  it('shows the local bridge enrollment once and offers contextual connection actions', () => {
    const refresh = vi.fn();
    renderWithProviders(<FleetPage machines={machines} discovery="ready" refresh={refresh} link={vi.fn()} />);
    expect(screen.getByText(/linux\/amd64 · Local · Bridge connected/i)).toBeVisible();
    expect(screen.queryByText('swarminator')).toBeNull();
    expect(screen.getByText('Access needed')).toBeVisible();
    expect(screen.getByText('Offline')).toBeVisible();
    const retry = screen.getByRole('button', { name: 'Retry' });
    fireEvent.click(retry);
    expect(refresh).toHaveBeenCalledOnce();
  });

  it('grants monitor read access to an online machine without reading it first', async () => {
    const refresh = vi.fn();
    renderWithProviders(<FleetPage machines={machines} discovery="ready" refresh={refresh} link={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: 'Grant access' }));
    await waitFor(() => { expect(api.grantMachineMonitorAccess).toHaveBeenCalledWith('mini'); });
    expect(refresh).toHaveBeenCalled();
  });

  it('keeps an action failure visible instead of claiming access changed', async () => {
    api.grantMachineMonitorAccess.mockRejectedValueOnce(new Error('Bridge unavailable'));
    renderWithProviders(<FleetPage machines={machines} discovery="ready" refresh={vi.fn()} link={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: 'Grant access' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Bridge unavailable');
  });

  it('surfaces pending join requests on the link action', () => {
    renderWithProviders(<FleetPage machines={machines} discovery="ready" refresh={vi.fn()} link={vi.fn()} pendingRequests={1} />);
    expect(screen.getByText('1 waiting')).toBeVisible();
  });

  it('opens the machine list and rent flow from the mockup-aligned toolbar', () => {
    const onRent = vi.fn();
    const link = vi.fn();
    renderWithProviders(<FleetPage machines={machines} discovery="ready" refresh={vi.fn()} link={link} onRent={onRent} />);
    expect(screen.getByRole('link', { name: 'Find capacity' })).toHaveAttribute('href', '/plan');
    fireEvent.click(screen.getByRole('button', { name: /Rent a machine/ }));
    fireEvent.click(screen.getByRole('button', { name: /Switch or link/ }));
    expect(onRent).toHaveBeenCalledOnce();
    expect(link).toHaveBeenCalledOnce();
  });
});
