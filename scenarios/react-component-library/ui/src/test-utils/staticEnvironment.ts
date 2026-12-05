import { vi } from "vitest";

import {
  DEFAULT_ENVIRONMENT,
  type PreviewEnvironment,
  type PreviewEnvironmentState,
} from "../workbench/component/previewEnvironment";

/** A fixed environment for tests that only read it. */
export function staticEnvironment(
  patch: Partial<PreviewEnvironment> = {},
): PreviewEnvironmentState {
  return { value: { ...DEFAULT_ENVIRONMENT, ...patch }, update: vi.fn(), reset: vi.fn() };
}
