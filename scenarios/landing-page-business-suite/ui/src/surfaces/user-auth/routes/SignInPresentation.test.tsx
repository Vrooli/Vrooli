import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders } from '@vrooli/api-base/testing';
import { UserAuthProvider } from '../../../app/providers/UserAuthProvider';
import * as api from '../../../shared/api';
import * as webauthn from '../lib/webauthn';
import { appPresentationFor, resolveSignInPresentation } from '../apps/registry';
import { signInContextFromSearch } from '../lib/signInContext';
import { UserLogin } from './UserLogin';
import { VerifyMagicLink } from './VerifyMagicLink';

vi.mock('../../../shared/api', async () => {
  const actual = await vi.importActual<typeof import('../../../shared/api')>('../../../shared/api');
  return {
    ...actual,
    getUserMe: vi.fn(),
    requestMagicLink: vi.fn(),
    verifySignInCode: vi.fn(),
    authorizeNativeApp: vi.fn(),
    previewSignIn: vi.fn(),
    getSignInDeliveryStatus: vi.fn(),
  };
});

const signedIn: api.SignInResult = { user: { id: 'u1', email: 'buyer@example.com', email_verified: true } };
const NATIVE = 'redirect_uri=http%3A%2F%2F127.0.0.1%3A43111%2Fcallback&state=nonce&code_challenge=abc&code_challenge_method=S256';

function renderLogin(query: string, redirectTo = vi.fn()) {
  renderWithProviders(<UserAuthProvider><UserLogin redirectTo={redirectTo} /></UserAuthProvider>, { route: `/auth/login?${query}` });
  return redirectTo;
}

async function signInWithCode() {
  fireEvent.change(screen.getByTestId('email-input'), { target: { value: 'buyer@example.com' } });
  fireEvent.click(screen.getByTestId('submit-button'));
  await screen.findByRole('heading', { name: 'Check your email' });
  fireEvent.change(screen.getByTestId('code-input'), { target: { value: '123456' } });
}

describe('app presentation registry', () => {
  it('keys presentations by registered client id only', () => {
    expect(appPresentationFor('web-console')?.name).toBe('Aquila');
    for (const client of ['Aquila', 'unknown-app', '__proto__', 'constructor', 'web-console ', '', null, undefined]) {
      expect(appPresentationFor(client)).toBeUndefined();
    }
  });

  it('never lets free-text app names choose first-party content', () => {
    const spoofed = resolveSignInPresentation({ context: { app: 'Aquila', redirect_uri: 'http://127.0.0.1:1/cb' }, fallbackName: 'Vrooli' });
    expect(spoofed.app).toBeUndefined();
    expect(spoofed.appName).toBe('Aquila');
    // A registered client shows its registered name, whatever `app=` says.
    const registered = resolveSignInPresentation({ context: { app: 'Totally Legit Bank', client: 'web-console' }, fallbackName: 'Vrooli' });
    expect(registered.appName).toBe('Aquila');
  });

  it('turns a known purpose into copy and ignores anything else', () => {
    const credits = resolveSignInPresentation({ search: new URLSearchParams('client=web-console&purpose=credits'), fallbackName: 'Vrooli' });
    expect(credits.copy).toEqual({ headline: 'Sign in to add credits', lede: 'Sign in or create your account to add credits — Aquila picks up where you left off.' });
    const generic = resolveSignInPresentation({ search: new URLSearchParams('purpose=credits'), fallbackName: 'Vrooli' });
    expect(generic.copy?.lede).toBe('Sign in or create your account to add credits.');
    expect(resolveSignInPresentation({ search: new URLSearchParams('purpose=refund'), fallbackName: 'Vrooli' }).copy).toBeUndefined();
  });

  it('stores only short identifiers for client and purpose in the app context', () => {
    const context = signInContextFromSearch(new URLSearchParams(`${NATIVE}&client=web-console&purpose=credits`));
    expect(context).toMatchObject({ client: 'web-console', purpose: 'credits' });
    const noisy = signInContextFromSearch(new URLSearchParams(`${NATIVE}&client=${'x'.repeat(200)}&purpose=%3Cscript%3E`));
    expect(noisy?.client).toBeUndefined();
    expect(noisy?.purpose).toBeUndefined();
  });
});

describe('sign-in for a registered app with a purpose', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.clearAllMocks();
    localStorage.clear();
    vi.mocked(api.getUserMe).mockResolvedValue({ user: signedIn.user });
    vi.mocked(api.requestMagicLink).mockResolvedValue({ message: 'sent', expires_at: '2030-01-01T00:15:00Z' });
    vi.mocked(api.getSignInDeliveryStatus).mockResolvedValue({ status: 'pending', reasonClass: '', expiresAt: undefined } as never);
  });

  it('says why Aquila sent the person and finishes the same PKCE round trip', async () => {
    vi.mocked(api.authorizeNativeApp).mockResolvedValue('http://127.0.0.1:43111/callback?code=one-use&state=nonce');
    const redirect = renderLogin(`${NATIVE}&app=Aquila&client=web-console&purpose=credits`);

    expect(screen.getByRole('heading', { level: 1, name: 'Sign in to add credits' })).toBeInTheDocument();
    expect(screen.getByText('Sign in or create your account to add credits — Aquila picks up where you left off.')).toBeInTheDocument();
    expect(screen.getByRole('complementary', { name: 'About signing in to Aquila' })).toBeInTheDocument();
    // Where the person returns is still stated; the purpose changes no check.
    expect(screen.getByText(/you’ll return to/)).toHaveTextContent('After you sign in, you’ll return to Aquila on this computer.');

    await signInWithCode();
    expect(vi.mocked(api.requestMagicLink).mock.calls[0]?.[1]?.context).toMatchObject({ client: 'web-console', purpose: 'credits', code_challenge: 'abc', state: 'nonce' });
    await waitFor(() => { expect(redirect).toHaveBeenCalledWith('http://127.0.0.1:43111/callback?code=one-use&state=nonce'); });
    expect(api.verifySignInCode).not.toHaveBeenCalled();
  });

  it('keeps the generic page for an app that only names itself', () => {
    renderLogin(`${NATIVE}&app=Aquila`);
    expect(screen.getByRole('heading', { level: 1, name: 'Continue to Aquila' })).toBeInTheDocument();
    expect(screen.getByRole('complementary', { name: 'About signing in' })).toBeInTheDocument();
  });

  it('skips the optional passkey screen when the visit has a purpose', async () => {
    vi.spyOn(webauthn, 'isPasskeySupported').mockReturnValue(true);
    vi.spyOn(webauthn, 'isConditionalAvailable').mockResolvedValue(false);
    vi.mocked(api.verifySignInCode).mockResolvedValue(signedIn);
    renderLogin('purpose=credits&next=%2Faccount%2Fcredits');
    expect(screen.getByRole('heading', { level: 1, name: 'Sign in to add credits' })).toBeInTheDocument();
    await signInWithCode();
    expect(await screen.findByText('Taking you there now…')).toBeInTheDocument();
    expect(screen.queryByTestId('save-passkey-button')).toBeNull();
  });

  it('brings the app’s look back when the emailed link is opened', async () => {
    vi.mocked(api.previewSignIn).mockResolvedValue({
      email_hint: 'b***@example.com', expires_at: '2030-01-01T00:15:00Z', flow: 'native_app', same_browser: true,
      context: { redirect_uri: 'http://127.0.0.1:43111/callback', state: 'nonce', code_challenge: 'abc', code_challenge_method: 'S256', app: 'Aquila', client: 'web-console', purpose: 'credits' },
    });
    renderWithProviders(<UserAuthProvider><VerifyMagicLink redirectTo={vi.fn()} /></UserAuthProvider>, { route: '/auth/verify#token=link-proof' });
    expect(await screen.findByRole('heading', { level: 1, name: 'Continue to Aquila' })).toBeInTheDocument();
    expect(screen.getByRole('complementary', { name: 'About signing in to Aquila' })).toBeInTheDocument();
  });
});
