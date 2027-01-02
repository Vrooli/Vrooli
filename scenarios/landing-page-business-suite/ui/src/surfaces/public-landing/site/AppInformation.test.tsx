import { describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithProviders as render } from '@vrooli/api-base/testing';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { pageFor } from './listingPages';
import { AppInformation } from './AppInformation';

const pages = { app: 'sample', revision: 1, collect: 'Profile name', sharing: 'No partners', ai: 'Disabled', age: 'Adults', deletion: 'Erase my account', conditions: 'For personal use', support: 'Contact the developer' };
const downloads = [{ app_key: 'sample', bundle_key: 'suite', name: 'Sample', platforms: [], metadata: { listing_pages: pages } }];
vi.mock('../../../app/providers/useLandingVariant', () => ({ useLandingVariant: () => ({
  loading: false, error: null, config: { downloads, presentation: { diagnostics: { bundleKey: 'suite' } } },
}) }));
vi.mock('./SiteShell', () => ({ SiteShell: ({ children }: { children: React.ReactNode }) => children }));

describe('App information', () => {
  it.each([
    ['help', pages.support], ['privacy', pages.collect], ['terms', pages.conditions], ['leaving', pages.deletion],
  ] as const)('renders the public %s page from the current app', (kind, expected) => {
    render(<MemoryRouter initialEntries={[`/apps/sample/${kind}`]}>
      <Routes><Route path={`/apps/:slug/${kind}`} element={<AppInformation kind={kind} />} /></Routes>
    </MemoryRouter>, { withoutRouter: true });
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Sample');
    expect(screen.getByText(expected)).toBeVisible();
    expect(screen.getByRole('link', { name: 'Contact us' })).toHaveAttribute('href', '/contact');
  });
  it('excludes other bundles, other apps and incomplete documents', () => {
    expect(pageFor(downloads, 'other', 'sample', 'help')).toBeUndefined();
    expect(pageFor(downloads, 'suite', 'other', 'help')).toBeUndefined();
    expect(pageFor(downloads.map(app => ({ ...app, metadata: { listing_pages: { ...pages, collect: '' } } })), 'suite', 'sample', 'privacy')).toBeUndefined();
    expect(pageFor(downloads.map(app => ({ ...app, metadata: { listing_pages: { ...pages, app: 'other' } } })), 'suite', 'sample', 'terms')).toBeUndefined();
  });
});
