/**
 * Host Chrome Discovery
 *
 * Single source of truth for locating the operator's installed Chrome/Chromium.
 *
 * The managed browser backend prefers the host browser over Playwright's
 * bundled browser, which is `chrome-headless-shell` in headless mode. Falling
 * back to the bundled browser only when no host browser exists keeps managed
 * sessions on the same engine the operator actually uses.
 *
 * Nothing here downloads or installs a browser: it only reports an executable
 * that already exists on disk.
 *
 * @module session/host-chrome
 */

import { existsSync, statSync } from 'fs';
import { join } from 'path';

/**
 * Where the launched managed browser came from.
 * - `configured`: explicit BROWSER_EXECUTABLE_PATH was supplied
 * - `system_chrome`: the host's installed Chrome/Chromium was discovered
 * - `bundled`: neither was available, so Playwright's bundled browser runs
 */
export type BrowserExecutableSource = 'configured' | 'system_chrome' | 'bundled';

export interface ResolvedBrowserExecutable {
  /** Absolute path to launch, or undefined to use Playwright's bundled browser. */
  path?: string;
  source: BrowserExecutableSource;
}

/**
 * Ordered host Chrome/Chromium candidate paths for the current platform.
 * macOS and Linux mirror the well-known system locations; Windows uses the
 * per-machine and per-user install roots exposed through the environment.
 */
export function hostChromeCandidates(): string[] {
  if (process.platform === 'darwin') {
    return ['/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'];
  }
  if (process.platform === 'win32') {
    const roots = [
      process.env.ProgramFiles,
      process.env['ProgramFiles(x86)'],
      process.env.LOCALAPPDATA,
    ].filter((root): root is string => Boolean(root));
    return roots.map(root => join(root, 'Google', 'Chrome', 'Application', 'chrome.exe'));
  }
  return [
    '/opt/google/chrome/chrome',
    '/usr/bin/google-chrome',
    '/usr/bin/google-chrome-stable',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
  ];
}

/**
 * Discover the operator's real Chrome/Chromium.
 *
 * Returns the first candidate that exists as a regular file, or undefined when
 * none is installed (Playwright's bundled browser then applies). Never
 * downloads or resolves a relative path.
 *
 * @param candidates - Ordered candidate paths; defaults to the platform list.
 */
export function resolveHostChromeExecutable(
  candidates: string[] = hostChromeCandidates()
): string | undefined {
  for (const candidate of candidates) {
    if (existsSync(candidate) && statSync(candidate).isFile()) return candidate;
  }
  return undefined;
}

/**
 * Resolve the managed backend's launch executable.
 *
 * Precedence: an explicit BROWSER_EXECUTABLE_PATH always wins; otherwise the
 * host browser is used when `preferSystemChrome` is enabled (the default), and
 * only a missing host browser falls back to Playwright's bundled browser.
 *
 * @param discoverHostChrome - Discovery seam, injectable for deterministic tests.
 */
export function resolveManagedBrowserExecutable(
  configured?: string,
  preferSystemChrome = true,
  discoverHostChrome: () => string | undefined = resolveHostChromeExecutable
): ResolvedBrowserExecutable {
  const explicit = configured?.trim();
  if (explicit) return { path: explicit, source: 'configured' };
  if (!preferSystemChrome) return { source: 'bundled' };
  const host = discoverHostChrome();
  return host ? { path: host, source: 'system_chrome' } : { source: 'bundled' };
}
