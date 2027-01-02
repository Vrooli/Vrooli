/**
 * Browser Manager
 *
 * Manages shared browser instance lifecycles including:
 * - Launch with configuration
 * - Verification (smoke test on startup)
 * - Connection monitoring
 * - Graceful shutdown
 *
 * BROWSER POOLING:
 * - One default browser serves ordinary sessions.
 * - Chromium fake media capture (--use-file-for-fake-audio-capture) is a
 *   process-wide launch flag, so sessions requesting a fake microphone WAV
 *   get a dedicated browser instance pooled per distinct WAV path.
 *
 * CONCURRENCY SAFETY:
 * - Uses per-key launch-promise locks to prevent concurrent browser launches
 * - Multiple concurrent calls to getBrowser() await the same launch promise
 * - Safe to call from multiple sessions simultaneously
 *
 * @module session/browser-manager
 */

import { accessSync, constants, existsSync, realpathSync, statSync } from 'fs';
import { isAbsolute, join } from 'path';
import { tmpdir } from 'os';
import { mkdtemp, rm } from 'fs/promises';
import { browserEnvironment } from './browser-environment';
import { chromium, type Browser } from 'playwright-core';
import type { BrowserBackend } from '../types/session';
import type { Config } from '../config';
import { logger, metrics } from '../utils';
import {
  detectHostAudioCapability,
  getAudioLaunchArgs,
  selectAudioStrategy,
  type AudioStrategy,
  type HostAudioCapability,
} from './audio';
import { BrowserPool, NonRetryableBrowserLaunchError } from './browser-pool';
import { createAndroidCDPProxy } from './android-cdp-proxy';
import {
  resolveHostChromeExecutable,
  resolveManagedBrowserExecutable,
  type ResolvedBrowserExecutable,
} from './host-chrome';

// =============================================================================
// Types
// =============================================================================

/**
 * Browser health status for health endpoint.
 */
export interface BrowserStatus {
  healthy: boolean;
  /** Whether the version below came from a currently connected browser process. */
  runtime_identity_status?: 'reported' | 'unavailable';
  error?: string;
  family?: 'chromium';
  version?: string;
  /** Where the pooled managed browser's executable came from. */
  executable_source?: 'configured' | 'system_chrome' | 'bundled';
  /** Absolute launch path for the pooled managed browser; absent for the bundled browser. */
  executable?: string;
  audioCapability?: HostAudioCapability;
}

// =============================================================================
// BrowserManager
// =============================================================================

/**
 * Manages the shared browser instances used by all sessions.
 *
 * Browsers are lazily launched on first matching session creation and kept
 * alive until shutdown. This avoids the startup cost of launching
 * Chromium for each session.
 */
export class BrowserManager {
  private readonly pool = new BrowserPool();
  private config: Config;

  /**
   * Executable the ordinary managed browser launches from, resolved once.
   * Also fixes the default pool key so real Chrome and the bundled browser
   * never share a process.
   */
  private readonly managedExecutable: ResolvedBrowserExecutable;
  private readonly defaultBrowserKey: string;

  private browserVerified = false;
  private browserError: string | null = null;

  private audioCapabilityPromise?: Promise<HostAudioCapability>;
  private audioCapability?: HostAudioCapability;

  constructor(config: Config) {
    this.config = config;
    this.managedExecutable = resolveManagedBrowserExecutable(
      config.browser.executablePath,
      config.browser.preferSystemChrome,
      resolveHostChromeExecutable
    );
    this.defaultBrowserKey = getBrowserPoolKey(
      '',
      'host_device',
      false,
      '',
      'managed',
      this.managedExecutable.path ?? ''
    );
  }

  /**
   * Verify that the browser can be launched.
   * Called during startup to catch Chromium issues early.
   * Returns null on success, error message on failure.
   */
  async verifyBrowserLaunch(): Promise<string | null> {
    if (this.browserVerified) {
      return this.browserError;
    }

    try {
      logger.info('browser: verifying launch capability');
      const browser = await this.getBrowser();

      // Verify we can create a context and page
      const context = await browser.newContext();
      const page = await context.newPage();

      // Verify basic navigation works
      await page.goto('about:blank');

      // Cleanup verification resources
      await page.close();
      await context.close();

      this.browserVerified = true;
      this.browserError = null;

      logger.info('browser: verification successful', {
        version: browser.version(),
      });

      return null;
    } catch (error) {
      const errorMessage = error instanceof Error ? error.message : String(error);
      this.browserError = errorMessage;
      this.browserVerified = true; // Mark as verified (we checked, it failed)

      logger.error('browser: verification failed', {
        error: errorMessage,
        hint: 'Check that Chromium is installed and sandbox settings are correct',
      });

      return errorMessage;
    }
  }

  /**
   * Get browser health status for health endpoint.
   */
  getBrowserStatus(): BrowserStatus {
    if (!this.browserVerified) {
      return { healthy: false, runtime_identity_status: 'unavailable', error: 'Browser not yet verified' };
    }

    if (this.browserError) {
      return { healthy: false, runtime_identity_status: 'unavailable', error: this.browserError };
    }

    const defaultBrowser = this.pool.get(this.defaultBrowserKey);
    if (defaultBrowser) {
      return {
        healthy: true,
        runtime_identity_status: 'reported',
        family: 'chromium',
        version: defaultBrowser.version(),
        executable_source: this.managedExecutable.source,
        executable: this.managedExecutable.path,
        audioCapability: this.audioCapability,
      };
    }

    // A successful earlier launch is not evidence of a currently serving
    // binary. Idle eviction or a process exit can remove the default browser;
    // keep readiness separate from the unavailable live identity.
    return { healthy: true, runtime_identity_status: 'unavailable', audioCapability: this.audioCapability };
  }

  /**
   * Get or create a shared browser instance.
   *
   * @param fakeMicrophoneWav - Optional absolute WAV path to serve as a
   *   deterministic fake microphone. Sessions requesting fake media get a
   *   dedicated browser instance pooled per distinct WAV path, because the
   *   Chromium fake-capture flags are process-wide.
   *
   * @param sessionIsolationKey - Driver-generated session ID for dedicated
   *   processes. Trace isolation must never enable extension debugging.
   *
   * Temporal hardening:
   * - Uses per-key locks (browserLaunchPromises) to prevent concurrent launches
   * - Multiple concurrent calls will all await the same launch promise
   * - If browser disconnects mid-launch, subsequent calls will retry
   */
  async getBrowser(
    fakeMicrophoneWav?: string,
    audioStrategy: AudioStrategy = 'host_device',
    allowExtensionDebugging = false,
    sessionIsolationKey = '',
    backend: BrowserBackend = 'managed'
  ): Promise<Browser> {
    const wavPath = fakeMicrophoneWav?.trim() ?? '';
    let executablePath: string | undefined;
    if (backend === 'installed') {
      executablePath = resolveInstalledExecutablePath(this.config.browser.executablePath);
    } else {
      // Managed sessions prefer the host's real Chrome over Playwright's
      // bundled browser, which is chrome-headless-shell in headless mode.
      // An explicit BROWSER_EXECUTABLE_PATH still wins.
      executablePath = resolveManagedBrowserExecutable(
        this.config.browser.executablePath,
        this.config.browser.preferSystemChrome,
        resolveHostChromeExecutable
      ).path;
    }
    if (allowExtensionDebugging && backend !== 'installed') {
      executablePath = resolveExtensionBrowserExecutable(executablePath);
    }
    const key = getBrowserPoolKey(wavPath, audioStrategy, allowExtensionDebugging, sessionIsolationKey, backend, executablePath);
    if (allowExtensionDebugging && !sessionIsolationKey.trim()) {
      throw new Error('extension debugging requires a session-specific browser pool key');
    }
    if (wavPath) {
      this.validateFakeMicrophoneWav(wavPath);
    }

    const browser = await this.pool.getOrLaunch(key, () => this.launchBrowserInternal(key, executablePath, backend));
    this.updatePoolMetrics();
    return browser;
  }

  /** Connect to a browser owned by a controlled desktop target. */
  async connectOverCDP(endpoint: string, androidWebView = false): Promise<Browser> {
    if (!androidWebView) return chromium.connectOverCDP(endpoint);
    const proxy = await createAndroidCDPProxy(endpoint);
    try {
      const browser = await chromium.connectOverCDP(proxy.endpoint);
      browser.on('disconnected', () => {
        void proxy.close();
      });
      return browser;
    } catch (error) {
      await proxy.close();
      throw error;
    }
  }

  /**
   * Validate a per-session fake microphone WAV request.
   * The path must be absolute (the API layer resolves workflow-relative
   * fixture paths against the execution's project root) and readable.
   */
  private validateFakeMicrophoneWav(wavPath: string): void {
    if (!isAbsolute(wavPath)) {
      throw new Error(`fake_media.microphone_wav must be an absolute path, got "${wavPath}"`);
    }
    if (!existsSync(wavPath) || !statSync(wavPath).isFile()) {
      throw new Error(`fake_media.microphone_wav "${wavPath}" does not exist or is not a file`);
    }
  }

  /**
   * Internal browser launch implementation.
   * Separated from getBrowser() to make the locking logic clearer.
   *
   */
  private async launchBrowserInternal(poolKey: string, executablePath?: string, backend: BrowserBackend = 'managed'): Promise<Browser> {
    // Per-session fake media wins; the process-level env knob
    // (DEVICE_CONTROL_BROWSER_FAKE_MICROPHONE_FILE) remains as the default-browser fallback for
    // dedicated qualification drivers.
    const [, fakeMicrophoneKey = '', extensionDebuggingKey = ''] = poolKey.split('\u0000', 3);
    const [strategy] = poolKey.split('\u0000', 1) as [AudioStrategy];
    const extensionDebugging = extensionDebuggingKey.startsWith('enabled:');
    const sessionIsolationKey = extensionDebugging ? extensionDebuggingKey.slice('enabled:'.length) : '';
    const fakeMicrophoneFile = fakeMicrophoneKey || this.config.browser.fakeMicrophoneFile;
    const args = [...this.config.browser.args, ...getAudioLaunchArgs(strategy)];
    if (extensionDebugging && sessionIsolationKey) {
      // Chromium exposes Extensions.loadUnpacked only through the DevTools
      // pipe when this security-sensitive switch is enabled. Keep the switch
      // off normal browsers and isolate each extension-enabled session in its
      // own BAS-owned browser process so installs cannot bleed across leases.
      args.push('--enable-unsafe-extension-debugging');
    }
    if (fakeMicrophoneFile) {
      // Chromium still performs its normal getUserMedia capture path. These
      // flags only replace the physical device and permission prompt with a
      // deterministic WAV-backed device for an explicitly configured test run.
      args.push(
        '--use-fake-device-for-media-stream',
        '--use-fake-ui-for-media-stream',
        `--use-file-for-fake-audio-capture=${fakeMicrophoneFile}`
      );
    }
    logger.info('browser: launching', {
      headless: this.config.browser.headless,
      backend,
      executable: executablePath ?? 'bundled',
      provider: 'playwright-core',
      fakeMicrophone: Boolean(fakeMicrophoneFile),
      dedicatedFakeMediaBrowser: Boolean(fakeMicrophoneKey),
    });

    if (args.some(arg => /^--(?:no-sandbox|disable-.*sandbox|disable-web-security|user-data-dir|remote-debugging-port)(?:=|$)/.test(arg))) {
      throw new NonRetryableBrowserLaunchError('Unsafe process flag for an isolated browser');
    }
    // A fresh user-data-dir alone still leaves per-user native messaging
    // registrations and desktop config under the operator's home visible.
    const env = browserEnvironment();
    const home = extensionDebugging ? await mkdtemp(join(tmpdir(), 'dc-extension-')) : undefined;
    if (home) {
      env.HOME = env.USERPROFILE = env.APPDATA = env.LOCALAPPDATA = home;
      env.XDG_CONFIG_HOME = join(home, '.config');
    }
    const cleanHome = async () => {
      if (home) await rm(home, { recursive: true, force: true, maxRetries: 3 }).catch(() =>
        logger.warn('browser: failed to remove isolated extension home'));
    };
    const browser = await chromium.launch({
      // Driver shutdown first drains the recording and context owners.
      handleSIGINT: false, handleSIGTERM: false, handleSIGHUP: false,
      chromiumSandbox: true,
      env,
      headless: this.config.browser.headless,
      executablePath,
      args,
      // Playwright disables extensions by default. Managed extension sessions
      // need extensions enabled and the CDP Extensions domain available.
      ...(extensionDebugging ? { ignoreDefaultArgs: ['--disable-extensions'] } : {}),
    }).catch(async error => {
      await cleanHome();
      throw error;
    });
    if (home) browser.once('disconnected', cleanHome);

    let version: string;
    if (backend === 'installed') {
      try {
        version = browser.version();
        validateInstalledBrowserVersion(version);
      } catch {
        await browser.close().catch(() => undefined);
        throw new NonRetryableBrowserLaunchError(
          'installed browser did not report a valid Chromium version'
        );
      }
    } else {
      version = browser.version();
    }
    logger.info('browser: launched', {
      version,
      provider: 'playwright-core',
      backend,
      executable: executablePath ?? 'bundled',
    });
    return browser;
  }

  /** Measure host output once per driver process and reuse its durable verdict. */
  async getHostAudioCapability(): Promise<HostAudioCapability> {
    if (!this.audioCapabilityPromise) {
      this.audioCapabilityPromise = this.getBrowser()
        .then(detectHostAudioCapability)
        .then((capability) => {
          this.audioCapability = capability;
          logger.info('browser: host audio capability detected', capability);
          return capability;
        })
        .catch((error: unknown) => {
          this.audioCapabilityPromise = undefined;
          throw error;
        });
    }
    return this.audioCapabilityPromise;
  }

  async getAudioStrategy(): Promise<AudioStrategy> {
    return selectAudioStrategy(await this.getHostAudioCapability());
  }

  /** Close only pooled Chromium processes whose contexts are all gone. */
  async recycleIdleBrowsers(idleForMs: number): Promise<number> {
    try {
      const recycled = await this.pool.closeIdle(idleForMs, async (key, browser) => {
        try {
          await browser.close();
          metrics.browserPoolRecycles.inc();
        } catch (error) {
          const message = error instanceof Error ? error.message : String(error);
          logger.warn('Failed to recycle idle browser', {
            error: message,
            browserKey: key === this.defaultBrowserKey ? 'default' : key,
          });
          metrics.cleanupFailures.inc({ operation: 'browser_idle_recycle' });
          throw error;
        }
      });
      if (recycled > 0) logger.info('browser: recycled idle pooled browsers', { count: recycled });
      return recycled;
    } finally {
      this.updatePoolMetrics();
    }
  }

  updatePoolMetrics(): void {
    const usage = this.pool.usageSnapshot();
    metrics.browserPoolBrowsers.set(usage.browserCount);
    metrics.browserPoolContexts.set(usage.contextCount);
    metrics.browserPoolIdleBrowsers.set(usage.idleBrowserCount);
    metrics.browserPoolMaxIdleSeconds.set(usage.maxIdleSeconds);
  }

  /** True only when one managed browser/context is the entire driver-owned
   * browser pool. Used to keep process-tree measurements session attributable. */
  canAttributeProcessTree(browser: Browser): boolean {
    return this.pool.ownsExclusiveContext(browser);
  }

  /** Start the pool's idle grace period when a caller's browser work ends. */
  markPoolUsedNow(): void {
    this.pool.markUsed();
    this.updatePoolMetrics();
  }

  /**
   * Shutdown all browsers and cleanup resources.
   */
  async shutdown(): Promise<void> {
    try {
      await this.pool.closeAll(async (key, browser) => {
        await browser.close().catch((error: unknown) => {
          const message = error instanceof Error ? error.message : String(error);
          logger.warn('Failed to close browser', {
            error: message,
            browserKey: key === this.defaultBrowserKey ? 'default' : key,
          });
          metrics.cleanupFailures.inc({ operation: 'browser_close' });
        });
      });
    } finally {
      this.updatePoolMetrics();
    }
  }

  /**
   * Check if the default browser is currently connected.
   */
  isConnected(): boolean {
    return this.pool.get(this.defaultBrowserKey) !== undefined;
  }
}

/** Chromium launch configuration is process-wide, so every launch axis is keyed. */
function resolveExtensionBrowserExecutable(configured?: string): string | undefined {
  const explicit = process.env.DEVICE_CONTROL_EXTENSION_BROWSER_EXECUTABLE_PATH?.trim();
  if (explicit && existsSync(explicit) && statSync(explicit).isFile()) return explicit;
  return resolveHostChromeExecutable() ?? configured;
}

export function getBrowserPoolKey(
  fakeMicrophoneWav = '',
  strategy: AudioStrategy = 'host_device',
  allowExtensionDebugging = false,
  sessionIsolationKey = '',
  backend: BrowserBackend = 'managed',
  executablePath = ''
): string {
  const extensionKey = allowExtensionDebugging
    ? `enabled:${sessionIsolationKey.trim()}`
    : sessionIsolationKey.trim() ? `isolated:${sessionIsolationKey.trim()}` : 'disabled';
  return `${strategy}\u0000${fakeMicrophoneWav}\u0000${extensionKey}\u0000${backend}\u0000${executablePath}`;
}

/** Resolve only an explicitly configured, existing executable; never search or download. */
export function resolveInstalledExecutablePath(configuredPath?: string): string {
  const candidate = configuredPath?.trim() ?? '';
  if (!candidate || !isAbsolute(candidate)) {
    throw new Error('installed-binary backend requires an absolute BROWSER_EXECUTABLE_PATH');
  }
  let resolved: string;
  try {
    resolved = realpathSync(candidate);
    if (!statSync(resolved).isFile()) throw new Error('not a regular file');
    accessSync(resolved, constants.X_OK);
  } catch {
    throw new Error('configured BROWSER_EXECUTABLE_PATH is missing or not executable');
  }
  return resolved;
}

/** Require an owner-observed Chromium version before creating any session context. */
export function validateInstalledBrowserVersion(version: string): void {
  if (!/^\d+\.\d+(?:\.\d+){1,2}$/.test(version.trim())) {
    throw new NonRetryableBrowserLaunchError('installed browser did not report a valid Chromium version');
  }
}

/**
 * Create a BrowserManager instance.
 *
 * @param config - Application config with browser settings
 * @returns BrowserManager instance
 */
export function createBrowserManager(config: Config): BrowserManager {
  return new BrowserManager(config);
}
