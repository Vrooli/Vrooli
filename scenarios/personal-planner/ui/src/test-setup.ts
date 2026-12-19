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
 * This file owns *setup side effects only*. Render helpers and RPC stubs
 * live in the one test rig, `observatory/testing/rig.tsx`.
 */
import "@testing-library/jest-dom/vitest";

import { afterEach, beforeEach, vi } from "vitest";
import { i18n } from "./i18n";
import { installConsoleGuard, installJsdomTestEnvironment } from "@vrooli/api-base/testing";

installJsdomTestEnvironment();

let finishConsoleGuard: () => void;

beforeEach(async () => {
  window.localStorage.clear();
  await i18n.changeLanguage("cimode");
  finishConsoleGuard = installConsoleGuard();
});

afterEach(() => {
  finishConsoleGuard();
});

// jsdom has no canvas. The spy is process-wide on purpose (part of the
// environment, not per-test arrangement): a test that needs a real surface
// spies on getContext itself and restores it.
vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);
