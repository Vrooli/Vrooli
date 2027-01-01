import { createElement } from "react";
import { configureTestProviders} from "@vrooli/api-base/testing";
import { I18nextProvider } from "react-i18next";
import { Providers } from "./app/providers";

// The canonical helper owns a fresh query client for each render. A second
// provider here would shadow that client and leak pending queries across tests.
configureTestProviders((children) => createElement(I18nextProvider, { i18n }, createElement(Providers, null, children)));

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
import { installConsoleGuard } from "@vrooli/api-base/testing";
import { afterEach, beforeEach, vi } from "vitest";
import { i18n } from "./i18n";

let finishConsoleGuard: () => void;

beforeEach(async () => {
  window.localStorage.clear();
  await i18n.changeLanguage("cimode");
  finishConsoleGuard = installConsoleGuard();
});

afterEach(() => {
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

// jsdom exposes a dialog element without the browser top layer. Install the
// missing methods once for the lifetime of this realm. Provider cleanup can
// outlive an individual test's afterEach callback.
if (!('showModal' in HTMLDialogElement.prototype)) {
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal:{writable:true,configurable:true,value(this:HTMLDialogElement){this.open=true}},
    close:{writable:true,configurable:true,value(this:HTMLDialogElement){this.open=false}},
  });
}
