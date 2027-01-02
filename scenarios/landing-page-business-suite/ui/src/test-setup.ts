import '@testing-library/jest-dom/vitest';
import { vi } from 'vitest';

if (typeof window !== 'undefined') {
  if (typeof window.matchMedia !== 'function') {
    Object.defineProperty(window, 'matchMedia', {
      configurable: true,
      value: (media: string) => ({ matches: false, media, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }),
    });
  }
  Object.defineProperty(window, 'scrollTo', { configurable: true, value: () => {} });
}

// Global mock for useLandingVariant hook - prevents "must be used within provider" errors
// Individual tests can override this mock if they need different behavior
vi.mock('./app/providers/useLandingVariant', () => ({
  useLandingVariant: () => ({
    variant: { slug: 'test-variant', name: 'Test Variant' },
    config: { sections: [], downloads: [], fallback: false, branding: { coming_soon_enabled: false } },
    loading: false,
    error: null,
    resolution: 'api_select',
    statusNote: null,
    lastUpdated: Date.now(),
    refresh: vi.fn().mockResolvedValue(undefined),
  }),
}));

// Site chrome reads public branding once per page load. Tests render site pages
// without an API; they get "nothing configured" unless they override this mock.
vi.mock('./surfaces/public-landing/site/siteBrandingSource', () => ({
  loadSiteBranding: vi.fn(() => Promise.resolve(null)),
  loadFrontPage: vi.fn(() => Promise.resolve(null)),
  resetSiteBrandingCache: vi.fn(),
}));

// Global notification mock keeps page tests independent from the app-level manager provider.
vi.mock('./shared/ui/useNotifications', () => ({
  useNotifications: () => ({
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn(),
  }),
}));

// Polyfill for jsdom missing pointer capture APIs (required for @radix-ui/react-select)
if (typeof Element !== 'undefined') {
  // jsdom versions differ from the DOM lib typings; inspect as an unknown test
  // environment boundary before installing only the missing Radix APIs.
  const elementPrototype = Element.prototype as unknown as Record<string, unknown>;
  if (typeof elementPrototype.hasPointerCapture !== 'function') {
    Object.defineProperty(Element.prototype, 'hasPointerCapture', {
      value: () => false,
      configurable: true,
    });
  }
  if (typeof elementPrototype.setPointerCapture !== 'function') {
    Object.defineProperty(Element.prototype, 'setPointerCapture', {
      value: () => undefined,
      configurable: true,
    });
  }
  if (typeof elementPrototype.releasePointerCapture !== 'function') {
    Object.defineProperty(Element.prototype, 'releasePointerCapture', {
      value: () => undefined,
      configurable: true,
    });
  }
  if (typeof elementPrototype.scrollIntoView !== 'function') {
    Object.defineProperty(Element.prototype, 'scrollIntoView', {
      value: () => undefined,
      configurable: true,
    });
  }
}
