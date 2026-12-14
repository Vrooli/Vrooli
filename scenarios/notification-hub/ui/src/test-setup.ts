/**
 * Vitest setup file
 *
 * 1. Registers @testing-library/jest-dom matchers (`.toBeInTheDocument()`, …).
 * 2. Defaults i18next into `cimode` before every test so `t('app.title')`
 *    returns the *key* (`"app.title"`), not translated copy. This makes
 *    component tests robust against any wording change in any locale —
 *    assertions reference the typed `strings.*` registry, not brittle
 *    string literals.
 *
 * Tests that specifically need to validate translation behaviour (locale
 * switcher, real English/Japanese rendering, etc.) opt back via their own
 * `beforeEach`:
 *
 *   beforeEach(async () => { await setLocale("en"); });
 *
 * The setup-file `beforeEach` runs first, so per-file overrides win.
 *
 * This file owns *setup-side-effects only*. Helpers tests reach for
 * (e.g. `interp`) live in `@/test-utils` so the setup-file remains a
 * pure registration surface — moving them out keeps test-setup.ts
 * single-purpose and makes the import graph for individual tests
 * easier to follow.
 */
import "@testing-library/jest-dom/vitest";
import { cleanupTestProviders, installConsoleGuard } from "@vrooli/api-base/testing";
import { afterEach, beforeEach, vi } from "vitest";
import { i18n } from "./i18n";

// jsdom does not implement layout, so scrolling is a no-op (the component
// library's scroll lock restores the page position with scrollTo when a drawer
// closes). Tests that care replace these with their own spy.
Element.prototype.scrollIntoView = vi.fn();
window.scrollTo = vi.fn();

let finishConsoleGuard: () => void;

beforeEach(async () => {
  // jsdom omits this browser security signal; tests start in an HTTPS context.
  Object.defineProperty(window, "isSecureContext", { configurable: true, value: true });
  window.localStorage.clear();
  await i18n.changeLanguage("cimode");
  finishConsoleGuard = installConsoleGuard();
});

afterEach(() => {
  // Unmount through the renderer that created the provider roots, even when
  // the console guard is about to report a failed assertion.
  cleanupTestProviders();
  finishConsoleGuard();
});

// Process-wide spy by intent — axe-core probes canvas during every a11y
// run, and jsdom doesn't implement HTMLCanvasElement.getContext. We do
// NOT call vi.restoreAllMocks() between tests because the canvas mock
// is part of the test environment, not per-test arrangement. If a
// future test legitimately needs a real canvas surface, it should
// explicitly `vi.spyOn(HTMLCanvasElement.prototype, "getContext")` in
// its own beforeEach and restore it on teardown — opt-in override
// rather than process-wide unwiring.
vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);

// jsdom has no viewport query implementation. Shell tests use a desktop
// baseline; individual breakpoint/theme tests may replace this browser API.
Object.defineProperty(window, "matchMedia", {
  configurable: true,
  writable: true,
  value: (media: string) => ({
    media,
    matches: media.includes("min-width"),
    onchange: null,
    addListener() {},
    removeListener() {},
    addEventListener() {},
    removeEventListener() {},
    dispatchEvent: () => false,
  }),
});
