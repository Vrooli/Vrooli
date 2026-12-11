export type BridgeShortcutOutcome = 'handled' | 'unhandled' | 'noop';

export interface BridgeShortcutIntent {
  action: string;
  outcome?: BridgeShortcutOutcome;
  chord?: string;
  source?: 'keyboard' | 'programmatic';
  requestId?: string;
  ts?: number;
  detail?: Record<string, unknown> | null;
}

export const HOST_SHORTCUT_ACTION_OPEN_GLOBAL_SWITCHER = 'host.open-global-switcher';
export const HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO = 'host.navigate-scenario';

export interface BridgeScenarioNavigationIntent {
  scenarioId: string;
  path: string;
}

const SCENARIO_ID_PATTERN = /^[a-z0-9][a-z0-9._-]*$/i;

function normalizeScenarioPath(value: unknown): string | null {
  if (typeof value !== 'string' || !value.startsWith('/') || value.startsWith('//')) return null;
  if (/[\\\u0000-\u001f\u007f]/.test(value)) return null;
  try {
    const base = new URL('https://scenario.invalid');
    const parsed = new URL(value, base);
    if (parsed.origin !== base.origin || parsed.username || parsed.password) return null;
    const path = `${parsed.pathname}${parsed.search}${parsed.hash}`;
    // URL parsing normalizes dot segments. Reject them explicitly so a host
    // never receives an intent whose route changed during normalization.
    if (path !== value) return null;
    for (const part of parsed.pathname.split('/')) {
      let decoded: string;
      try {
        decoded = decodeURIComponent(part);
      } catch {
        return null;
      }
      if (decoded === '.' || decoded === '..' || decoded.includes('/') || decoded.includes('\\')) return null;
    }
    return path;
  } catch {
    return null;
  }
}

export function parseScenarioNavigationIntent(
  intent: BridgeShortcutIntent | null | undefined,
): BridgeScenarioNavigationIntent | null {
  if (intent?.action !== HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO) return null;
  const detail = intent.detail;
  if (!detail || typeof detail !== 'object') return null;
  const scenarioId = typeof detail.scenarioId === 'string' ? detail.scenarioId.trim().toLowerCase() : '';
  const path = normalizeScenarioPath(detail.path);
  if (!SCENARIO_ID_PATTERN.test(scenarioId) || !path) return null;
  return { scenarioId, path };
}

/** Ask an embedding host to open a scenario-owned route in its preview pane. */
export function emitScenarioNavigationIntent(
  target: BridgeScenarioNavigationIntent,
  options?: { parentOrigin?: string },
): boolean {
  const parsed = parseScenarioNavigationIntent({
    action: HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO,
    detail: { ...target },
  });
  if (!parsed) return false;
  return emitShortcutIntent({
    action: HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO,
    outcome: 'unhandled',
    source: 'programmatic',
    detail: { ...parsed },
  }, { parentOrigin: options?.parentOrigin ?? window.location.origin });
}

/** Relay a keyboard or programmatic shortcut to the host without loading the full child bridge. */
export function emitShortcutIntent(
  intent: BridgeShortcutIntent,
  options?: { parentOrigin?: string },
): boolean {
  if (typeof window === 'undefined' || window.parent === window) {
    return false;
  }
  const action = typeof intent.action === 'string' ? intent.action.trim() : '';
  if (!action) {
    return false;
  }

  const payload = {
    v: 1 as const,
    t: 'SHORTCUT' as const,
    intent: {
      action,
      outcome: intent.outcome ?? 'unhandled',
      chord: intent.chord ?? undefined,
      source: intent.source ?? 'keyboard',
      requestId: intent.requestId,
      ts: typeof intent.ts === 'number' ? intent.ts : Date.now(),
      detail: intent.detail ?? null,
    },
  };

  try {
    window.parent.postMessage(payload, options?.parentOrigin ?? '*');
    return true;
  } catch (error) {
    console.warn('[BridgeChild] Shortcut intent postMessage failed', error);
    return false;
  }
}
