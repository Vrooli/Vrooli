/**
 * Ad Blocker Module
 *
 * Provides configurable ad blocking using @ghostery/adblocker-playwright.
 * Supports two modes:
 * - 'ads_only': Blocks advertisements only (EasyList + uBlock filters)
 * - 'ads_and_tracking': Blocks ads + tracking scripts (includes privacy lists)
 *
 * Uses Ghostery's enableBlockingInPage() for network and cosmetic filters.
 * Supports domain whitelisting at the page level.
 */

import { PlaywrightBlocker } from '@ghostery/adblocker-playwright';
import type { BrowserContext, Page } from 'rebrowser-playwright';
import type { AdBlockingMode } from '../types/browser-profile';
import { logger } from '../utils';
import { DEFAULT_ANTI_DETECTION } from './presets';

type EnabledMode = Exclude<AdBlockingMode, 'none'>;
const FILTER_LOAD_TIMEOUT_MS = 2_000;
const FILTER_RETRY_DELAY_MS = 30_000;

type BlockerLoad = { result: Promise<PlaywrightBlocker | undefined>; retryAt?: number };
const blockerLoads = new Map<EnabledMode, BlockerLoad>();

async function loadBlocker(mode: EnabledMode): Promise<PlaywrightBlocker> {
  const startedAt = Date.now();
  const controller = new AbortController();
  const deadline = setTimeout(
    () => controller.abort(new Error('Filter list initialization timed out')),
    FILTER_LOAD_TIMEOUT_MS
  );
  const timedOut = new Promise<never>((_, reject) => {
    controller.signal.addEventListener('abort', () => reject(controller.signal.reason), {
      once: true,
    });
  });
  const fetchFilter: typeof fetch = async (input, init) => {
    const response = await fetch(input, { ...init, signal: controller.signal });
    if (!response.ok) throw new Error(`Filter download returned HTTP ${response.status}`);
    return response;
  };
  try {
    // Bound the entire load, including Ghostery's retry delays.
    const load =
      mode === 'ads_only'
        ? PlaywrightBlocker.fromPrebuiltAdsOnly(fetchFilter)
        : PlaywrightBlocker.fromPrebuiltAdsAndTracking(fetchFilter);
    const blocker = await Promise.race([load, timedOut]);
    logger.info('Ad blocker initialized', { mode, elapsedMs: Date.now() - startedAt });
    return blocker;
  } finally {
    clearTimeout(deadline);
  }
}

function getBlocker(mode: EnabledMode): Promise<PlaywrightBlocker | undefined> {
  const previous = blockerLoads.get(mode);
  if (previous && (previous.retryAt === undefined || Date.now() < previous.retryAt)) {
    return previous.result;
  }

  const attempt: BlockerLoad = {
    result: loadBlocker(mode).catch((error: unknown) => {
      attempt.retryAt = Date.now() + FILTER_RETRY_DELAY_MS;
      logger.warn('Ad blocker unavailable, opening browser without filters', {
        mode,
        error: error instanceof Error ? error.message : String(error),
      });
      return undefined;
    }),
  };
  blockerLoads.set(mode, attempt);
  return attempt.result;
}

/** Begin loading the ordinary browser's filters while Chromium starts. */
export function warmDefaultAdBlocking(): void {
  const mode = DEFAULT_ANTI_DETECTION.ad_blocking_mode;
  if (isAdBlockingEnabled(mode)) void getBlocker(mode);
}

/**
 * Check if a URL's hostname matches any pattern in the whitelist.
 * Supports exact matches and wildcard patterns (e.g., "*.google.com").
 *
 * @param url - The URL to check
 * @param whitelist - Array of domain patterns to match against
 * @returns True if the URL matches any whitelist pattern
 */
function isUrlWhitelisted(url: string, whitelist: string[]): boolean {
  if (!whitelist.length) return false;

  try {
    const hostname = new URL(url).hostname;
    return whitelist.some((pattern) => {
      // Handle wildcard patterns like "*.google.com"
      if (pattern.startsWith('*.')) {
        const suffix = pattern.slice(1); // ".google.com"
        const baseDomain = pattern.slice(2); // "google.com"
        return hostname.endsWith(suffix) || hostname === baseDomain;
      }
      // Exact match or subdomain match
      return hostname === pattern || hostname.endsWith('.' + pattern);
    });
  } catch {
    // Invalid URL - don't whitelist
    return false;
  }
}

/**
 * Enable ad blocking on a single page if not whitelisted.
 *
 * @param blocker - The Ghostery blocker instance
 * @param page - The page to enable blocking on
 * @param whitelist - Domain patterns to exclude from blocking
 */
async function enableBlockingOnPage(
  blocker: PlaywrightBlocker,
  page: Page,
  whitelist: string[]
): Promise<void> {
  try {
    const url = page.url();

    // Skip blocking for whitelisted domains
    if (whitelist.length > 0 && isUrlWhitelisted(url, whitelist)) {
      logger.debug('Ad blocker: skipping whitelisted page', { url });
      return;
    }

    // Skip about:blank and other special pages
    if (!url || url === 'about:blank' || url.startsWith('chrome:') || url.startsWith('devtools:')) {
      return;
    }

    await blocker.enableBlockingInPage(page);

    logger.debug('Ad blocker: enabled on page', { url });
  } catch (error) {
    // Log but don't fail - ad blocking is best-effort
    logger.warn('Ad blocker: failed to enable on page', {
      url: page.url(),
      error: error instanceof Error ? error.message : String(error),
    });
  }
}

/**
 * Apply Ghostery filters to the context's pages when the filter engine is available.
 *
 * @param context - The browser context to apply blocking to
 * @param mode - The blocking mode ('ads_only' or 'ads_and_tracking')
 * @param whitelist - Optional array of domain patterns to exclude from blocking
 * @returns Whether the filter engine was available to attach to the context
 */
export async function applyAdBlocking(
  context: BrowserContext,
  mode: EnabledMode,
  whitelist?: string[]
): Promise<boolean> {
  const blocker = await getBlocker(mode);
  if (!blocker) return false;

  const domainWhitelist = whitelist ?? [];

  // Enable blocking on existing pages
  for (const page of context.pages()) {
    await enableBlockingOnPage(blocker, page, domainWhitelist);
  }

  // Enable blocking on new pages as they're created
  context.on('page', async (page: Page) => {
    // Wait for page to have a URL before checking whitelist
    // This handles the case where the page is created but not yet navigated
    await enableBlockingOnPage(blocker, page, domainWhitelist);

    // Also handle navigation to new domains
    page.on('framenavigated', async (frame) => {
      // Only handle main frame navigations
      if (frame === page.mainFrame()) {
        await enableBlockingOnPage(blocker, page, domainWhitelist);
      }
    });
  });

  logger.debug('Ad blocking configured for context pages', {
    mode,
    whitelistDomains: domainWhitelist.length,
    whitelist: domainWhitelist,
  });
  return true;
}

/**
 * Check if ad blocking is enabled for a given mode.
 *
 * @param mode - The ad blocking mode to check
 * @returns True if the mode enables ad blocking
 */
export function isAdBlockingEnabled(mode: AdBlockingMode | undefined): mode is EnabledMode {
  return mode !== undefined && mode !== 'none';
}
