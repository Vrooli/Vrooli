import { create } from '@bufbuild/protobuf';
import { cleanup, fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '@vrooli/api-base/testing';
import { ResolvedProductPresentationSchema } from '@vrooli/proto-types/landing-page-business-suite/v1/shared/product_presentation_pb';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import { LandingVariantContext, type LandingVariantContextType } from '../../../app/providers/LandingVariantContext';
import { UserAuthContext } from '../../../app/providers/UserAuthContext';
import type { DownloadApp } from '../../../shared/api/types';
import { publicConfig } from '../presentation/publicTestFixtures';
import { PublicLanding } from '../routes/PublicLanding';
import { DownloadPage } from './DownloadPage';

const submitWaitlistEmail = vi.hoisted(() => vi.fn());
vi.mock('../../../shared/api/waitlist', () => ({ submitWaitlistEmail }));
vi.unmock('../../../app/providers/useLandingVariant');
vi.unmock('../../../app/providers/useUserAuth');
afterEach(() => { cleanup(); vi.restoreAllMocks(); });

function aquila(gated: boolean, bundle = 'suite'): DownloadApp {
  const app = { app_key: 'web-console', bundle_key: bundle };
  return { ...app, name: 'Aquila', platforms: ['windows', 'mac', 'linux'].map((platform, i) => ({
    ...app, id: i + 1, platform, requires_entitlement: gated, artifact_url: '', release_version: '1.0',
  })) };
}

/** Published copy can predate the current installer permissions. Render both routes as a guest. */
function mount(path: string, downloads: DownloadApp[]) {
  const config = publicConfig();
  const { page, diagnostics } = config.presentation;
  if (!page?.theme || !diagnostics) throw new Error('Missing test presentation');
  config.downloads = downloads;
  config.presentation = create(ResolvedProductPresentationSchema, {
    schemaVersion: 1, mode: 'bundle', scope: 'bundle',
    diagnostics: { ...diagnostics, bundleKey: 'suite', eligibleAppKeys: ['web-console'] },
    selectedAppKeys: ['web-console'],
    spotlights: [{ appKey: 'web-console', slug: 'aquila', name: 'Aquila', detailRoute: '/apps/aquila' }],
    page: { id: page.id, locale: 'en', title: page.title, description: page.description, navigation: page.navigation,
      footer: page.footer, display: page.display, theme: { ...page.theme, variant: 'night' }, blocks: [
      { id: 'hero', kind: 'bundle-hero', variant: 'scene', version: 1, content: { value: { case: 'bundleHero', value: {
        title: 'Work nights.', description: 'Free. No account needed.', actions: [{ kind: 'open', label: 'Download', accessibleLabel: 'Download', target: '/download' }],
      } } } },
      { id: 'plans', kind: 'pricing', variant: 'catalog', version: 1, content: { value: { case: 'pricing', value: { heading: 'Start free.' } } } },
    ] },
  });
  const value: LandingVariantContextType = { config, variant: { slug: 'control' }, loading: false, error: null, resolution: 'api_select',
    statusNote: null, lastUpdated: null, refresh: vi.fn(), request: { route: '/', locale: '', variant: '' } };
  const guest = { user: null, isAuthenticated: false, isSessionLoading: false, logout: vi.fn(), refreshSession: vi.fn() };
  return render(<MemoryRouter initialEntries={[path]}><LandingVariantContext.Provider value={value}>
    <UserAuthContext.Provider value={guest}>{path === '/' ? <PublicLanding /> : <DownloadPage />}</UserAuthContext.Provider>
  </LandingVariantContext.Provider></MemoryRouter>, { withoutRouter: true });
}

it.each([
  { scenario: 'gated installers', downloads: [aquila(true)] },
  { scenario: 'an unrelated free bundle', downloads: [aquila(true), aquila(false, 'another-bundle')] },
])('discloses sign-in before all three Aquila installer choices with $scenario', ({ downloads }) => {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Windows');
  const home = mount('/', downloads);
  expect(document.body).not.toHaveTextContent(/free|no account|no sign-up|\$0/i);
  expect(screen.getByText(/Sign in with an active plan or trial/)).toBeVisible();
  expect(screen.getByText('Aquila · Plan or trial')).toBeVisible();
  expect(screen.getByText('Sign in to download.')).toBeVisible();
  expect(screen.getByRole('link', { name: 'Download Aquila' })).toHaveAttribute('href', '/download#aquila');
  home.unmount();
  mount('/download#aquila', downloads);
  for (const name of ['Windows', 'macOS', 'Linux']) {
    fireEvent.click(screen.getByRole('radio', { name }));
    expect(screen.getByRole('link', { name: 'Sign in to download' })).toHaveAttribute('href', '/auth/login?next=%2Fdownload%23aquila');
    expect(screen.getByText('Requires an active plan or trial.')).toBeVisible();
  }
});

it('keeps genuinely open releases available without a sign-in step', () => {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Linux');
  const downloads = [aquila(false)];
  const home = mount('/', downloads);
  expect(screen.getByText('Free. No account needed.')).toBeVisible();
  expect(screen.getByRole('heading', { name: 'Start free.' })).toBeVisible();
  home.unmount();
  mount('/download#aquila', downloads);
  expect(screen.getByRole('button', { name: 'Download Aquila for Linux' })).toBeEnabled();
  expect(screen.getByText('Free. No account needed.')).toBeVisible();
});

it('discloses plan access before a phone hands off to a computer', () => {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('iPhone');
  mount('/download#aquila', [aquila(true)]);
  expect(screen.getByRole('button', { name: 'Send to my computer' })).toBeEnabled();
  expect(screen.getByText(/sign in with an active plan or trial/)).toBeVisible();
});

it('avoids blanket promises for mixed platforms and missing releases', () => {
  const mixed = aquila(true);
  mixed.platforms[0]!.requires_entitlement = false;
  const home = mount('/', [mixed]);
  expect(screen.getByText('Aquila · Check your system')).toBeVisible();
  expect(document.body).not.toHaveTextContent(/free|no account|no sign-up|sign in to download/i);
  home.unmount();
  mount('/', []);
  expect(screen.getByText('Aquila · Waitlist')).toBeVisible();
  expect(document.body).not.toHaveTextContent(/free|no account|no sign-up|sign in to download/i);
});

it('keeps the product but strips private query data when handing a link to another device', () => {
  const original = window.location.href;
  const share = vi.fn().mockResolvedValue(undefined);
  const owned = Object.getOwnPropertyDescriptor(navigator, 'share');
  Object.defineProperty(navigator, 'share', { configurable: true, value: share });
  try {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('iPhone');
    window.history.replaceState({}, '', '/download?next=private&utm_content=pl_abcdefghijklmnopqrstuv#aquila');
    mount('/download#aquila', [aquila(true)]);
    fireEvent.click(screen.getByRole('button', { name: 'Send to my computer' }));
    expect(share).toHaveBeenCalledWith({ title: 'Download Aquila', url: window.location.origin + '/download#aquila' });
  } finally {
    window.history.replaceState({}, '', original);
    if (owned) Object.defineProperty(navigator, 'share', owned);
    else Reflect.deleteProperty(navigator, 'share');
  }
});

it('keeps the waitlist independent from access and confirms only an accepted registration', async () => {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Linux');
  const incomplete = aquila(true);
  incomplete.platforms = incomplete.platforms.filter(platform => platform.platform === 'windows');
  submitWaitlistEmail.mockResolvedValueOnce({ success: false }).mockResolvedValueOnce({ success: true });
  mount('/download#aquila', [incomplete]);
  const input = screen.getByRole('textbox', { name: /Not out for Linux yet/ });
  fireEvent.change(input, { target: { value: 'trial@example.invalid' } });
  fireEvent.submit(input.closest('form')!);
  expect(await screen.findByText('That didn’t save. Try again.')).toBeVisible();
  fireEvent.submit(input.closest('form')!);
  expect(await screen.findByText('Done. One email, on release day.')).toBeVisible();
  expect(submitWaitlistEmail).toHaveBeenCalledWith('trial@example.invalid', 'download-aquila-linux');
  expect(screen.queryByRole('textbox')).toBeNull();
  expect(screen.queryByRole('button', { name: 'Download Aquila for Linux' })).toBeNull();
});
