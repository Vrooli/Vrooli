import { beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '@vrooli/api-base/testing';
import { Route, Routes, useLocation } from 'react-router-dom';
import HostedConsent from './HostedConsent';
import { hostedReturnPath } from '../lib/signInContext';

const { review, decide, auth } = vi.hoisted(() => ({
  review: vi.fn(), decide: vi.fn(), auth: { isAuthenticated: true, user: { id: 'customer' } },
}));
vi.mock('../../../app/providers/useUserAuth', () => ({ useUserAuth: () => auth }));
vi.mock('../../../shared/api', () => ({ reviewHostedAccount: review, decideHostedAccount: decide, isApiError: () => false }));
vi.mock('../../../shared/ui/AuthPageLayout', () => ({ AuthPageLayout: ({ children }: { children: React.ReactNode }) => <main>{children}</main> }));

const id = 'a'.repeat(43);
const request = {
  account: 'buyer@example.test', client: 'web-console', tenant: 'Example', installation: 'Laptop',
  workspace: 'Project', principal: 'local', revision: 'revision', scope: 'account:read',
  expires_at: new Date(Date.now() + 240000).toISOString(),
};

function Login() {
  const { search, hash } = useLocation();
  return <p>{hostedReturnPath(new URLSearchParams(search).get('next') ?? '', hash)}</p>;
}

function open(fragment = id) {
  render(<Routes>
    <Route path="/auth/hosted" element={<HostedConsent />} />
    <Route path="/auth/login" element={<Login />} />
  </Routes>, { initialEntries: ['/auth/hosted#' + fragment] });
}

beforeEach(() => {
  auth.isAuthenticated = true;
  review.mockReset().mockResolvedValue(request);
  decide.mockReset().mockResolvedValue(undefined);
});

describe('hosted consent', () => {
  it('retains the request fragment through login without reviewing anonymously', async () => {
    auth.isAuthenticated = false;
    open();
    expect(await screen.findByText('/auth/hosted#' + id)).toBeInTheDocument();
    expect(review).not.toHaveBeenCalled();
  });

  it('rejects a malformed request locally', () => {
    open('bad');
    expect(screen.getByRole('alert')).toBeInTheDocument();
    expect(review).not.toHaveBeenCalled();
  });

  it.each(['approve', 'deny'])('requires an explicit %s decision on the reviewed destination', async (action) => {
    open();
    expect(await screen.findByText(request.account)).toBeInTheDocument();
    expect(screen.getByText(request.installation)).toBeInTheDocument();
    expect(screen.getByText(id.slice(0, 8))).toBeInTheDocument();
    fireEvent.click(screen.getByText(/Workspace and local user IDs/));
    expect(screen.getByText(request.workspace)).toBeInTheDocument();
    expect(decide).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: action === 'approve' ? 'Allow read-only access' : 'Decline' }));
    expect(decide).toHaveBeenCalledWith(id, 'revision', action);
    await waitFor(() => { expect(screen.getByRole('status')).toHaveTextContent(action === 'approve' ? 'Return to' : 'No access'); });
  });

  it.each([['system-monitor', 'Vega'], ['prompt-manager', 'Worlds']])('names %s in review and return', async (client, product) => {
    review.mockResolvedValueOnce({ ...request, client });
    open();
    expect(await screen.findByText(new RegExp(product + " cannot spend credits"))).toBeInTheDocument();
    expect(screen.queryByText(/Aquila/)).not.toBeInTheDocument();
    expect(decide).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Allow read-only access' }));
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Return to the ' + product + ' workspace'));
  });

  it('states spend authority, caps and disconnect for a machine connection', async () => {
    review.mockResolvedValueOnce({ ...request, scope: 'account:connect' });
    open();
    expect(await screen.findByText(/use the AI credits on/)).toHaveTextContent('within the spending caps you set');
    expect(screen.getByText(/use the AI credits on/)).toHaveTextContent('disconnect it at any time');
    expect(screen.getByText(/If someone sent you this link, decline it/)).toBeInTheDocument();
    expect(screen.queryByText(/cannot spend credits/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Allow Aquila to use credits' }));
    expect(decide).toHaveBeenCalledWith(id, 'revision', 'approve');
    await waitFor(() => { expect(screen.getByRole('status')).toHaveTextContent('Return to Aquila. It finishes connecting on its own.'); });
  });

  it.each([{ client: 'unknown' }, { scope: 'spend' }, { client: 'system-monitor', scope: 'account:connect' }, { expires_at: '2020-01-01' }])('blocks unreviewable grants', async (change) => {
    review.mockResolvedValue({ ...request, ...change });
    open();
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('hides the old account on suspension and approves only the fresh revision', async () => {
    open();
    await screen.findByText(request.account);
    fireEvent(window, new Event('pagehide'));
    expect(screen.queryByText(request.account)).toBeNull();
    expect(screen.queryByRole('button')).toBeNull();
    review.mockResolvedValueOnce({ ...request, account: 'second@example.test', revision: 'second' });
    fireEvent(window, new Event('pageshow'));
    await screen.findByText('second@example.test');
    expect(decide).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText('Allow read-only access'));
    expect(decide).toHaveBeenCalledWith(id, 'second', 'approve');
    await screen.findByText(/Return to the/);
  });

  it('discards a late review after the tab backgrounds', async () => {
    let resolve!: (data: typeof request) => void;
    review.mockImplementationOnce(() => new Promise(done => { resolve = done; }));
    open();
    const hidden = vi.spyOn(document, 'hidden', 'get');
    try {
      hidden.mockReturnValue(true);
      fireEvent(document, new Event('visibilitychange'));
      await act(async () => { resolve(request); });
      expect(screen.queryByText(request.account)).toBeNull();
      review.mockRejectedValueOnce(new Error('offline'));
      hidden.mockReturnValue(false);
      fireEvent(document, new Event('visibilitychange'));
      await screen.findByText('Try again');
      expect(screen.queryByText(request.account)).toBeNull();
      expect(decide).not.toHaveBeenCalled();
    } finally {
      hidden.mockRestore();
    }
  });

  it('does not reopen review or resubmit while a decision is outstanding', async () => {
    let finish!: () => void;
    decide.mockImplementationOnce(() => new Promise<void>(resolve => { finish = resolve; }));
    open();
    fireEvent.click(await screen.findByText('Allow read-only access'));
    expect(screen.getByRole('status')).toHaveTextContent('Saving your decision');
    expect(screen.queryByText(request.account)).toBeNull();
    fireEvent(window, new Event('pagehide'));
    fireEvent(window, new Event('pageshow'));
    await act(async () => { finish(); });
    expect(screen.getByRole('status')).toHaveTextContent('Return to');
    expect(review).toHaveBeenCalledTimes(1);
    expect(decide).toHaveBeenCalledTimes(1);
  });

  it('does not repeat an uncertain submission', async () => {
    decide.mockRejectedValue(new Error('offline'));
    open();
    fireEvent.click(await screen.findByText('Allow read-only access'));
    expect(await screen.findByRole('alert')).toHaveTextContent('Check the connection');
    expect(decide).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('button')).toBeNull();
  });
});
