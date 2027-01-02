import { vi } from "vitest";

/** Observe the parts of a new tab that Onboarding uses, without navigating jsdom. */
export function openedPage() {
  const page = { opener: window, location: { replace: vi.fn() }, close: vi.fn() };
  vi.stubGlobal("open", vi.fn(() => page));
  return page;
}
