import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '@vrooli/api-base/testing';
import { Route, Routes, useLocation } from 'react-router-dom';
import DeviceConsent from './DeviceConsent';
import { rememberNextPath, rememberedNextPath } from '../lib/signInContext';

const { review, decide, auth } = vi.hoisted(() => ({
  review: vi.fn(), decide: vi.fn(), auth: { isAuthenticated: true, user: { id: 'customer' } },
}));
vi.mock('../../../app/providers/useUserAuth', () => ({ useUserAuth: () => auth }));
vi.mock('../../../shared/api', () => ({ reviewDeviceSignIn: review, decideDeviceSignIn: decide, isApiError: () => false }));
vi.mock('../../../shared/ui/AuthPageLayout', () => ({ AuthPageLayout: ({ title, children }: { title?: string; children: React.ReactNode }) => <main><h1>{title}</h1>{children}</main> }));

function Login() {
  return <p>{new URLSearchParams(useLocation().search).get('next')}</p>;
}

function open(address = '/auth/device') {
  render(<Routes>
    <Route path="/auth/device" element={<DeviceConsent />} />
    <Route path="/auth/login" element={<Login />} />
  </Routes>, { initialEntries: [address] });
}

const type = (code: string) => {
  fireEvent.change(screen.getByLabelText('Code'), { target: { value: code } });
  fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
};

beforeEach(() => {
  auth.isAuthenticated = true;
  review.mockReset().mockResolvedValue({ computer: 'Studio PC', address: '203.0.113.9', country: 'NL', account: 'buyer@example.test', expires_at: '', revision: 'r1' });
  decide.mockReset().mockResolvedValue(undefined);
});

describe('device sign-in approval', () => {
  it('asks a signed-out person to sign in and brings them back', async () => {
    auth.isAuthenticated = false;
    open();
    expect(await screen.findByText('/auth/device')).toBeInTheDocument();
    expect(review).not.toHaveBeenCalled();
  });

  it('never takes the code from the address', () => {
    open('/auth/device?user_code=BCDF-GHJK#BCDF-GHJK');
    expect(screen.getByLabelText('Code')).toHaveValue('');
    expect(review).not.toHaveBeenCalled();
  });

  it('names the computer and where it asks from before a yes', async () => {
    open();
    type('bcdf-ghjk');
    expect(await screen.findByRole('heading', { name: 'Sign in Studio PC?' })).toBeInTheDocument();
    expect(screen.getByText('203.0.113.9 (NL)')).toBeInTheDocument();
    expect(decide).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Yes, sign in Studio PC' }));
    expect(await screen.findByRole('heading', { name: 'Studio PC is signing in' })).toBeInTheDocument();
    expect(decide).toHaveBeenCalledWith('bcdf-ghjk', 'r1', 'approve');
  });

  it('keeps the code step and says why when a code is not waiting', async () => {
    review.mockRejectedValue(new Error('offline'));
    open();
    type('WRONG');
    expect(await screen.findByRole('alert')).toHaveTextContent('couldn’t reach Vrooli');
    expect(screen.getByLabelText('Code')).toHaveValue('WRONG');
  });
});

describe('where an emailed link goes', () => {
  it('returns to the page the sign-in started from, for a while', () => {
    vi.useFakeTimers();
    rememberNextPath('/checkout?price_id=price_solo');
    expect(rememberedNextPath()).toBe('/checkout?price_id=price_solo');
    vi.advanceTimersByTime(31 * 60 * 1000);
    expect(rememberedNextPath()).toBeNull();
    rememberNextPath('/auth/device');
    rememberNextPath('/account');
    expect(rememberedNextPath()).toBeNull();
    vi.useRealTimers();
  });
});
