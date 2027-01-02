import type { Page } from 'playwright-core';
import { RECORDING_VERSION } from '../capture/init-script-generator';

export interface InjectionVerification {
  loaded: boolean;
  loadTime: number | null;
  version: string | null;
  ready: boolean;
  handlersCount: number;
  inMainContext: boolean;
  initError?: string;
  error?: string;
}

interface Markers {
  __vrooli_recording_script_loaded?: boolean;
  __vrooli_recording_script_load_time?: number;
  __vrooli_recording_script_version?: string;
  __vrooli_recording_ready?: boolean;
  __vrooli_recording_handlers_count?: number;
  __vrooli_recording_script_context?: string;
  __vrooli_recording_control?: unknown;
  __vrooli_recording_init_error?: unknown;
}

/** Inspect the active document without opening a debugging session. */
export async function verifyScriptInjection(page: Page): Promise<InjectionVerification> {
  try {
    return await page.evaluate((expectedVersion) => {
      const markers = window as Window & Markers;
      const at = markers.__vrooli_recording_script_load_time;
      const count = markers.__vrooli_recording_handlers_count;
      const version =
        markers.__vrooli_recording_script_version === expectedVersion ? expectedVersion : null;
      return {
        loaded: markers.__vrooli_recording_script_loaded === true,
        loadTime: typeof at === 'number' && Number.isFinite(at) ? at : null,
        version,
        ready:
          !!version &&
          markers.__vrooli_recording_ready === true &&
          typeof markers.__vrooli_recording_control === 'function',
        handlersCount:
          typeof count === 'number' && Number.isSafeInteger(count) && count > 0 ? count : 0,
        inMainContext: markers.__vrooli_recording_script_context === 'MAIN',
        initError: markers.__vrooli_recording_init_error ? 'Recorder setup failed' : undefined,
      };
    }, RECORDING_VERSION);
  } catch {
    return {
      loaded: false,
      loadTime: null,
      version: null,
      ready: false,
      handlersCount: 0,
      inMainContext: false,
      error: 'The document was unavailable during recorder verification',
    };
  }
}

export async function waitForScriptReady(
  page: Page,
  timeoutMs = 5000
): Promise<InjectionVerification> {
  const status = await verifyScriptInjection(page);
  if (page.isClosed()) throw new Error('Recording readiness page is closed');
  if (status.ready || status.initError || timeoutMs <= 0) return status;
  // Playwright follows a replaced document. Only an actual navigation race
  // needs this wait and the page owner cancels it when the tab closes.
  const result = await page
    .waitForFunction(
      () => {
        const markers = window as Window & Markers;
        return !!(markers.__vrooli_recording_ready || markers.__vrooli_recording_init_error);
      },
      undefined,
      { timeout: timeoutMs, polling: 50 }
    )
    .catch(() => undefined);
  await result?.dispose();
  if (page.isClosed()) throw new Error('Recording readiness page is closed');
  return verifyScriptInjection(page);
}
