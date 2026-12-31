import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { Code, ConnectError } from '@connectrpc/connect';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '@vrooli/api-base/testing';
import { expectNoA11yViolations } from '@vrooli/api-base/testing';
import { AccountSecurity } from './AccountSecurity';

const mocks = vi.hoisted(() => ({
  removeProvider: vi.fn(), list: vi.fn(), listPasskeys: vi.fn(), revoke: vi.fn(), revokeOthers: vi.fn(), start: vi.fn(), complete: vi.fn(), renamePasskey: vi.fn(), revokePasskey: vi.fn(), listSocial: vi.fn(),
}));
vi.mock('../../shared/api', () => ({
  removeProviderLink: mocks.removeProvider,
  listAccountSessions: mocks.list,
  listPasskeys: mocks.listPasskeys,
  revokeAccountSession: mocks.revoke,
  revokeOtherAccountSessions: mocks.revokeOthers,
  startAccountReauthentication: mocks.start,
  completeAccountReauthentication: mocks.complete,
  renamePasskey: mocks.renamePasskey,
  revokePasskey: mocks.revokePasskey,
  listSocialProviders: mocks.listSocial,
  socialStartUrl: (key: string, next?: string) => `https://app.test/api/v1/auth/social/${key}/start${next ? `?next=${encodeURIComponent(next)}` : ''}`,
}));
// An authenticated session always carries its account identity.
const signedIn = { isAuthenticated: true, isSessionLoading: false, user: { id: 'buyer-1', email: 'buyer@example.test', email_verified: true } };
vi.mock('../../app/providers/useUserAuth', () => ({ useUserAuth: () => signedIn }));

describe('AccountSecurity', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.list.mockResolvedValue({ sessions: [
      { id: 'current', deviceLabel: 'Chrome on macOS', ipHint: '203.0.113.x', authMethod: 'email_code', current: true },
      { id: 'other', deviceLabel: 'Safari on iOS', ipHint: '198.51.100.x', authMethod: 'email_code', current: false },
    ] });
    mocks.revoke.mockResolvedValue({ revoked: true });
    mocks.revokeOthers.mockResolvedValue({ revokedCount: 1 });
    mocks.start.mockResolvedValue({});
    mocks.listPasskeys.mockResolvedValue({ passkeys: [] });
    mocks.listSocial.mockResolvedValue([]);
  });
  afterEach(() => { cleanup(); });

  it('offers a configured provider and asks for verification before linking', async () => {
    mocks.list.mockResolvedValueOnce({ sessions: [], providers: [] });
    mocks.listSocial.mockResolvedValueOnce([{ key: 'google', display_name: 'Google', configured: true }]);
    const fetchMock = vi.fn().mockResolvedValue({ status: 403, ok: false, json: async () => ({}) });
    vi.stubGlobal('fetch', fetchMock);
    renderWithProviders(<AccountSecurity />);
    await userEvent.click(await screen.findByRole('button', { name: 'Connect Google' }));
    expect(await screen.findByRole('dialog', { name: 'Connect Google?' })).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining('/auth/social/google/start'), expect.objectContaining({ method: 'POST' }));
    vi.unstubAllGlobals();
  });

  it('only disconnects the selected enrollment after email confirmation', async () => {
    mocks.list.mockResolvedValueOnce({ sessions: [], providers: [{ id: 'enrollment', issuer: 'https://accounts.google.com' }] });
    mocks.complete.mockResolvedValueOnce({ reauthenticated: true });
    mocks.removeProvider.mockResolvedValueOnce({ removed: true });
    renderWithProviders(<AccountSecurity />);
    await userEvent.click(await screen.findByRole('button', { name: 'Disconnect Google' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
    expect(mocks.removeProvider).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: 'Disconnect Google' }));
    await userEvent.type(await screen.findByLabelText('Verification code'), '123456');
    await userEvent.click(screen.getByRole('button', { name: 'Verify and disconnect' }));
    expect(await screen.findByText(/Google was disconnected/)).toBeVisible();
    expect(mocks.removeProvider).toHaveBeenCalledWith('enrollment');
    expect(screen.queryByText('Linked sign-in methods')).toBeNull();
  });

  it('only opens verification after a successful request and clears canceled drafts', async () => {
    mocks.start.mockRejectedValueOnce(new Error('offline'));
    renderWithProviders(<AccountSecurity />);
    const start = await screen.findByRole('button', { name: 'Verify identity' });
    await userEvent.click(start);
    expect(await screen.findByText(/could not start identity verification/)).toBeVisible();
    expect(screen.queryByRole('dialog')).toBeNull();
    await userEvent.click(start);
    await userEvent.type(await screen.findByLabelText('Verification code'), '123');
    expect(screen.getByRole('button', { name: 'Continue' })).toBeDisabled();
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await userEvent.click(start);
    expect(await screen.findByLabelText('Verification code')).toHaveValue('');
  });

  it('accepts a formatted code and keeps retry guidance in the dialog until verified', async () => {
    mocks.complete.mockResolvedValueOnce({ reauthenticated: false })
      .mockResolvedValueOnce({ reauthenticated: true });
    renderWithProviders(<AccountSecurity />);
    await userEvent.click(await screen.findByRole('button', { name: 'Verify identity' }));
    const dialog = within(await screen.findByRole('dialog'));
    const input = dialog.getByLabelText('Verification code');
    await userEvent.type(input, '123 456{Enter}');
    expect(mocks.complete).toHaveBeenCalledWith('123456');
    expect(await dialog.findByRole('alert')).toHaveTextContent('could not verify');
    expect(input).toHaveValue('');
    expect(input).toHaveFocus();
    await userEvent.type(input, '765432{Enter}');
    expect(await screen.findByText(/Identity verified/)).toBeVisible();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('explains the cooldown after too many attempts', async () => {
    mocks.complete.mockRejectedValueOnce(new ConnectError('limited', Code.ResourceExhausted));
    renderWithProviders(<AccountSecurity />);
    await userEvent.click(await screen.findByRole('button', { name: 'Verify identity' }));
    await userEvent.type(await screen.findByLabelText('Verification code'), '123456{Enter}');
    expect(await screen.findByRole('alert')).toHaveTextContent('Wait 15 minutes');
  });

  it('lists sessions and revokes another device', async () => {
    renderWithProviders(<AccountSecurity />);
    expect(await screen.findByText('Chrome on macOS · This device')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Revoke' }));
    await waitFor(() => { expect(mocks.revoke).toHaveBeenCalledWith('other'); });
    await waitFor(() => { expect(screen.queryByText('Safari on iOS')).not.toBeInTheDocument(); });
  });

  it('names a computer connected by approval and lets it be revoked', async () => {
    mocks.list.mockResolvedValueOnce({ sessions: [
      { id: 'current', deviceLabel: 'Chrome on macOS', ipHint: '203.0.113.x', authMethod: 'email_code', current: true },
      { id: 'machine', deviceLabel: 'Aquila · Studio PC', ipHint: 'unknown', authMethod: 'hosted_connect', current: false },
    ], providers: [] });
    renderWithProviders(<AccountSecurity />);
    expect(await screen.findByText('Connected computer')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Revoke' }));
    await waitFor(() => { expect(mocks.revoke).toHaveBeenCalledWith('machine'); });
  });

  it('signs out elsewhere without offering to revoke the current session', async () => {
    renderWithProviders(<AccountSecurity />);
    await screen.findByText('Safari on iOS');
    await userEvent.click(screen.getByRole('button', { name: 'Sign out elsewhere' }));
    await waitFor(() => { expect(mocks.revokeOthers).toHaveBeenCalledOnce(); });
    expect(screen.getByText('Chrome on macOS · This device')).toBeInTheDocument();
  });

  it('has no detectable accessibility violations', async () => {
    const { container } = renderWithProviders(<AccountSecurity />);
    await screen.findByText('Safari on iOS');
    await expectNoA11yViolations(container);
  });

  const saved = { id: 'pk-1', nickname: 'Phone' };

  it('distinguishes a failed passkey list from an empty account and retries', async () => {
    mocks.listPasskeys.mockRejectedValueOnce(new Error('offline'));
    renderWithProviders(<AccountSecurity />);
    expect(await screen.findByRole('alert')).toHaveTextContent('load your passkeys');
    expect(screen.queryByText('No passkeys saved.')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('No passkeys saved.')).toBeInTheDocument();
  });

  it('validates names and keeps the draft after a failed keyboard submission', async () => {
    mocks.listPasskeys.mockResolvedValue({ passkeys: [saved] });
    mocks.renamePasskey.mockRejectedValueOnce(new Error()).mockResolvedValue({ passkey: { ...saved, nickname: 'Laptop' } });
    renderWithProviders(<AccountSecurity />);
    await userEvent.click(await screen.findByRole('button', { name: 'Rename' }));
    const input = screen.getByLabelText('Passkey name');
    await userEvent.clear(input);
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    await userEvent.type(input, ' Laptop {Enter}');
    expect(await screen.findByRole('alert')).toHaveTextContent('save this name');
    expect(input).toHaveValue(' Laptop ');
    expect(mocks.renamePasskey).toHaveBeenCalledWith('pk-1', 'Laptop');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Laptop')).toBeInTheDocument();
  });

  it('requires confirmation, keeps the key after a failure and removes it on success', async () => {
    mocks.listPasskeys.mockResolvedValue({ passkeys: [saved] });
    mocks.revokePasskey.mockRejectedValueOnce(new Error()).mockResolvedValue({ revoked: true });
    renderWithProviders(<AccountSecurity />);
    const remove = await screen.findByRole('button', { name: 'Remove' });
    await userEvent.click(remove);
    expect(screen.getByRole('dialog', { name: 'Remove passkey?' })).toHaveTextContent('another sign-in method');
    await waitFor(() => { expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus(); });
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(mocks.revokePasskey).not.toHaveBeenCalled();
    await userEvent.click(remove);
    const confirm = screen.getByRole('button', { name: 'Remove passkey' });
    await userEvent.click(confirm);
    expect(await screen.findByRole('alert')).toHaveTextContent('Verify identity');
    expect(remove).toBeInTheDocument();
    await userEvent.click(confirm);
    expect(mocks.revokePasskey).toHaveBeenCalledWith('pk-1');
    expect(await screen.findByText('Passkey removed.')).toBeInTheDocument();
    expect(screen.queryByText('Phone')).toBeNull();
  });

  it('discards an open removal confirmation when the account changes', async () => {
    mocks.listPasskeys.mockResolvedValueOnce({ passkeys: [saved] });
    const { rerender } = renderWithProviders(<AccountSecurity />);
    await userEvent.click(await screen.findByRole('button', { name: 'Remove' }));
    const original = signedIn.user.id;
    try {
      signedIn.user.id = 'buyer-2';
      rerender(<AccountSecurity />);
      await screen.findByText('No passkeys saved.');
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(screen.queryByText('Phone')).toBeNull();
    } finally {
      signedIn.user.id = original;
    }
  });
});
