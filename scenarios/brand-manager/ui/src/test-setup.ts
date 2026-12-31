import "@testing-library/jest-dom/vitest";
import {
  installConsoleGuard,
  installJsdomTestEnvironment,
} from "@vrooli/api-base/testing";
import { afterEach, beforeEach, vi } from "vitest";
import { i18n } from "./i18n";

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

// Process-wide spy by intent — axe-core probes canvas during every a11y
// run, and jsdom doesn't implement HTMLCanvasElement.getContext. We do
// NOT call vi.restoreAllMocks() between tests because the canvas mock
// is part of the test environment, not per-test arrangement. If a
// future test legitimately needs a real canvas surface, it should
// explicitly `vi.spyOn(HTMLCanvasElement.prototype, "getContext")` in
// its own beforeEach and restore it on teardown — opt-in override
// rather than process-wide unwiring.
vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);
