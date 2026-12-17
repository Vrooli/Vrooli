import type { Page } from 'playwright-core';
import type { AppTargetKind, AppTargetSpec, SessionSpec } from '../types';
import path from 'node:path';
import { lstatSync } from 'node:fs';

type JsonTarget = {
  id?: unknown;
  type?: unknown;
  url?: unknown;
  title?: unknown;
};

const isLoopback = (hostname: string): boolean => hostname === '127.0.0.1' || hostname === '[::1]';

const targetKind = (target: AppTargetSpec): AppTargetKind => target.target_kind ?? 'electron';

export function validateAppTargetSpec(target: AppTargetSpec): void {
  for (const [field, value] of [
    ['target_id', target.target_id],
    ['cdp_endpoint', target.cdp_endpoint],
    ['renderer_id', target.renderer_id],
    ['renderer_url', target.renderer_url],
    ['scenario_name', target.scenario_name],
    ['context_id', target.context_id],
  ] as const) {
    if (typeof value !== 'string' || value.trim() === '') {
      throw new Error(`app_target.${field} is required`);
    }
  }
  // A foreground Android app opened from a native flow has no build
  // artifact. Delivery requests bind the supplied digest at admission.
  if (targetKind(target) !== 'android-webview' && !target.artifact_digest?.trim()) {
    throw new Error('app_target.artifact_digest is required');
  }
  if (targetKind(target) !== 'electron' && targetKind(target) !== 'android-webview') {
    throw new Error(`unsupported app target kind: ${String(target.target_kind)}`);
  }
  if (
    target.cdp_transport !== 'loopback-authenticated' &&
    target.cdp_transport !== 'bridge-authenticated'
  ) {
    throw new Error('unsupported app-target CDP transport');
  }
  const endpoint = new URL(target.cdp_endpoint);
  if (endpoint.protocol !== 'http:' || !isLoopback(endpoint.hostname) || !endpoint.port) {
    throw new Error(
      'app-target CDP endpoint must be an explicit loopback HTTP endpoint with a port'
    );
  }
  if (endpoint.username || endpoint.password || endpoint.search || endpoint.hash) {
    throw new Error('app-target CDP endpoint must not contain credentials or opaque query data');
  }
  if (targetKind(target) === 'android-webview' &&
    (target.cdp_transport !== 'loopback-authenticated' || endpoint.hostname !== '127.0.0.1' ||
      endpoint.pathname !== '/' || target.download_path || target.test_database_root)) {
    throw new Error('Android WebView requires an app-owned page on one local forward');
  }
  if (target.download_path) {
    if (!target.test_database_root || !path.isAbsolute(target.download_path) || !path.isAbsolute(target.test_database_root)) {
      throw new Error('app-target download path requires absolute target-owned root and download directory');
    }
    const root = path.resolve(target.test_database_root);
    const downloadPath = path.resolve(target.download_path);
    if (root !== target.test_database_root || downloadPath !== target.download_path || downloadPath !== path.join(root, 'downloads')) {
      throw new Error('app-target download directory must be the clean downloads child of its target-owned root');
    }
    for (const [label, directory] of [['root', root], ['download', downloadPath]] as const) {
      const info = lstatSync(directory);
      if (!info.isDirectory() || info.isSymbolicLink() || (info.mode & 0o777) !== 0o700) {
        throw new Error(`app-target ${label} download directory must be private and mode 0700`);
      }
    }
  }
}

export async function configureAppTargetDownloadBehavior(
  target: Pick<AppTargetSpec, 'download_path'>,
  send: (params: { behavior: 'allowAndName'; downloadPath: string; eventsEnabled: true; browserContextId?: string }) => Promise<unknown>,
  browserContextId?: string
): Promise<void> {
  if (!target.download_path) return;
  // Playwright's Download artifact is addressed by Chromium's GUID filename.
  // allowAndName keeps the on-disk name aligned with that artifact path.
  await send({
    behavior: 'allowAndName',
    downloadPath: target.download_path,
    eventsEnabled: true,
    ...(browserContextId ? { browserContextId } : {}),
  });
}

/**
 * External desktop contexts cannot retroactively acquire Playwright context
 * capabilities that are selected at browser/context creation time. Refuse
 * those requirements instead of creating a session that silently omits the
 * requested evidence.
 */
export function validateAppTargetCapabilities(
  capabilities: SessionSpec['required_capabilities']
): void {
  const unsupported = [
    ['har', capabilities?.har],
    ['video', capabilities?.video],
    ['tracing', capabilities?.tracing],
    ['performance_trace', capabilities?.performance_trace],
    ['accessibility', capabilities?.accessibility],
  ]
    .filter(([, requested]) => requested === true)
    .map(([name]) => name);
  if (unsupported.length > 0) {
    throw new Error(`app target does not support required capabilities: ${unsupported.join(', ')}`);
  }
}

export async function verifyAppTargetRenderer(target: AppTargetSpec): Promise<void> {
  validateAppTargetSpec(target);
  const response = await fetch(new URL('/json/list', target.cdp_endpoint), {
    signal: AbortSignal.timeout(3000),
    redirect: 'error',
  });
  if (!response.ok) {
    throw new Error(`app-target CDP renderer discovery failed with HTTP ${response.status}`);
  }
  const payload: unknown = await response.json();
  if (!Array.isArray(payload)) {
    throw new Error('app-target CDP renderer discovery returned a non-list payload');
  }
  if (targetKind(target) === 'android-webview' &&
    payload.filter((entry: unknown) => entry && typeof entry === 'object' && 'type' in entry && entry.type === 'page').length > 1) {
    throw new Error('Android WebView renderer identity is ambiguous');
  }
  const matches = payload.filter((entry): entry is JsonTarget => {
    if (!entry || typeof entry !== 'object') return false;
    const candidate = entry as JsonTarget;
    return candidate.id === target.renderer_id && candidate.type === 'page';
  });
  if (matches.length !== 1) {
    throw new Error(
      `app-target renderer identity is ${matches.length === 0 ? 'missing' : 'ambiguous'}`
    );
  }
  const renderer = matches[0];
  if (!renderer) throw new Error('app-target renderer identity is missing');
  if (typeof renderer.url !== 'string' || !isAllowedRendererNavigation(target, renderer.url)) {
    throw new Error('app-target renderer navigated outside the admitted origin');
  }
}

export async function selectAppTargetPage(pages: Page[], target: AppTargetSpec): Promise<Page> {
  if (targetKind(target) === 'android-webview') {
    const page = pages[0];
    if (!page) throw new Error('app-target renderer page identity is missing');
    if (pages.length !== 1) throw new Error('app-target renderer page identity is ambiguous');
    if (!isAllowedRendererNavigation(target, page.url())) {
      throw new Error('app-target renderer navigated outside the admitted origin');
    }
    let id: string | undefined;
    let session;
    try {
      session = await page.context().newCDPSession(page);
      const { targetInfo } = await session.send('Target.getTargetInfo');
      id = targetInfo.targetId;
    } catch {
      throw new Error('Android WebView page-scoped CDP target identity is unavailable');
    } finally {
      await session?.detach().catch(() => undefined);
    }
    if (id !== target.renderer_id) throw new Error('app-target renderer page identity is missing');
    return page;
  }
  const matches = pages.filter((page) => page.url() === target.renderer_url);
  if (matches.length !== 1) {
    if (matches.length === 0 && pages.length === 1) {
      const onlyPage = pages[0];
      if (onlyPage && isAllowedRendererNavigation(target, onlyPage.url())) {
        return onlyPage;
      }
    }
    const identityState = matches.length === 0 ? 'missing' : 'ambiguous';
    throw new Error(`app-target renderer page identity is ${identityState}`);
  }
  const page = matches[0];
  if (!page) throw new Error('app-target renderer page identity is missing');
  return page;
}

/**
 * Android WebView CDP can publish the renderer through /json/list slightly
 * before Playwright exposes its Page wrapper after connectOverCDP. Keep the
 * admitted renderer/origin checks intact, but allow that wrapper a short,
 * bounded window to appear before refusing the attachment.
 */
export async function waitForAppTargetPage(
  listPages: () => Page[],
  target: AppTargetSpec,
  options: { timeoutMs?: number; pollIntervalMs?: number } = {}
): Promise<Page> {
  const isAndroidWebView = targetKind(target) === 'android-webview';
  const timeoutMs = isAndroidWebView ? Math.max(0, options.timeoutMs ?? 1_000) : 0;
  const pollIntervalMs = Math.max(1, options.pollIntervalMs ?? 50);
  const deadline = Date.now() + timeoutMs;
  let lastError: unknown;

  do {
    try {
      return await selectAppTargetPage(listPages(), target);
    } catch (error) {
      if (
        !isAndroidWebView ||
        !(error instanceof Error) ||
        !error.message.includes('renderer page identity is missing')
      ) {
        throw error;
      }
      lastError = error;
    }

    const remainingMs = deadline - Date.now();
    if (remainingMs <= 0) break;
    await new Promise<void>((resolve) =>
      setTimeout(resolve, Math.min(pollIntervalMs, remainingMs))
    );
  } while (Date.now() <= deadline);

  throw lastError instanceof Error
    ? new Error(`${lastError.message} after waiting ${timeoutMs}ms for Android WebView discovery`)
    : new Error(
        `app-target renderer page identity is missing after waiting ${timeoutMs}ms for Android WebView discovery`
      );
}

export function isAllowedRendererNavigation(target: AppTargetSpec, currentURL: string): boolean {
  try {
    const admitted = new URL(target.renderer_url);
    const current = new URL(currentURL);
    if (admitted.protocol !== current.protocol || admitted.host !== current.host) return false;
    if (admitted.protocol === 'file:') {
      const directory = path.posix.dirname(admitted.pathname);
      return current.pathname === admitted.pathname || current.pathname.startsWith(`${directory}/`);
    }
    return true;
  } catch {
    return false;
  }
}
