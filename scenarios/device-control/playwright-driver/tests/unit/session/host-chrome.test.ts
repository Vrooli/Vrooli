/**
 * Host Chrome Discovery Tests
 *
 * Proves the managed backend's executable resolution:
 * - explicit BROWSER_EXECUTABLE_PATH wins
 * - the host Chrome is preferred when present
 * - Playwright's bundled browser is the fallback when no host Chrome exists
 * - opting out forces the bundled browser
 */

import { chmodSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'fs';
import { tmpdir } from 'os';
import { join } from 'path';
import {
  hostChromeCandidates,
  resolveHostChromeExecutable,
  resolveManagedBrowserExecutable,
} from '../../../src/session/host-chrome';

describe('hostChromeCandidates', () => {
  it('lists absolute candidate paths for the current platform', () => {
    const candidates = hostChromeCandidates();
    expect(Array.isArray(candidates)).toBe(true);
    if (process.platform === 'linux') {
      expect(candidates).toContain('/opt/google/chrome/chrome');
      expect(candidates).toContain('/usr/bin/google-chrome');
      expect(candidates.every(candidate => candidate.startsWith('/'))).toBe(true);
    }
    if (process.platform === 'darwin') {
      expect(candidates).toContain('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome');
    }
    if (process.platform === 'win32') {
      expect(candidates.every(candidate => candidate.endsWith('chrome.exe'))).toBe(true);
    }
  });
});

describe('resolveHostChromeExecutable', () => {
  let root: string;
  let executable: string;

  beforeEach(() => {
    root = mkdtempSync(join(tmpdir(), 'bas-host-chrome-'));
    executable = join(root, 'chrome');
    writeFileSync(executable, 'test fixture; never executed');
    chmodSync(executable, 0o755);
  });

  afterEach(() => rmSync(root, { recursive: true, force: true }));

  it('returns the first candidate that is a regular file', () => {
    const directory = join(root, 'not-a-file');
    mkdirSync(directory);
    expect(resolveHostChromeExecutable([join(root, 'missing'), directory, executable])).toBe(executable);
  });

  it('returns undefined when no candidate exists', () => {
    expect(resolveHostChromeExecutable([join(root, 'missing'), join(root, 'also-missing')])).toBeUndefined();
  });
});

describe('resolveManagedBrowserExecutable', () => {
  it('prefers the discovered host Chrome by default', () => {
    expect(resolveManagedBrowserExecutable(undefined, true, () => '/host/chrome')).toEqual({
      path: '/host/chrome',
      source: 'system_chrome',
    });
  });

  it('falls back to the bundled browser when no host Chrome exists', () => {
    expect(resolveManagedBrowserExecutable(undefined, true, () => undefined)).toEqual({
      source: 'bundled',
    });
  });

  it('honors an explicit configured path over the host Chrome', () => {
    expect(resolveManagedBrowserExecutable('/configured/chrome', true, () => '/host/chrome')).toEqual({
      path: '/configured/chrome',
      source: 'configured',
    });
  });

  it('forces the bundled browser when system-Chrome preference is disabled', () => {
    expect(resolveManagedBrowserExecutable(undefined, false, () => '/host/chrome')).toEqual({
      source: 'bundled',
    });
    // An explicit path still wins even with the preference disabled.
    expect(resolveManagedBrowserExecutable('/configured/chrome', false, () => '/host/chrome')).toEqual({
      path: '/configured/chrome',
      source: 'configured',
    });
  });

  it('treats a blank configured path as unset', () => {
    expect(resolveManagedBrowserExecutable('   ', true, () => '/host/chrome')).toEqual({
      path: '/host/chrome',
      source: 'system_chrome',
    });
  });
});
