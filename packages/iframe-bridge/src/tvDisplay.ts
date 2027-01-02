/**
 * TV (10-foot) display mode.
 *
 * Resolves whether this document is being shown on a television, records that
 * on the document element as `data-display="tv"`, and injects the shared
 * 10-foot token scale. Scenarios import nothing extra: `initSpatialNav()` —
 * which every scenario already calls in its entry point — turns this on, so a
 * TV surface grows its type, spacing, and controls for viewing distance without
 * per-scenario styling.
 *
 * The signal is resolved in priority order:
 *   1. an explicit `mode` option,
 *   2. a host `postMessage` (`{ v: 1, t: 'DISPLAY', mode: 'tv' }`),
 *   3. a `?display=tv` (or `?tv=1`) URL parameter.
 *
 * Desktop documents are untouched (`data-display` is absent).
 *
 * Zero runtime dependencies. Framework-agnostic.
 */

// ---------------------------------------------------------------------------
// Public types
// ---------------------------------------------------------------------------

export type DisplayMode = 'desktop' | 'tv';

/** Attribute set on `<html>` while TV display is active. */
export const DISPLAY_ATTRIBUTE = 'data-display';
export const TV_DISPLAY_VALUE = 'tv';

export interface TvDisplayOptions {
  /** Force a mode instead of resolving it. */
  mode?: DisplayMode;
  /** Inject the shared 10-foot token CSS. Default `true`. */
  injectStyles?: boolean;
  /** Accept host display-mode messages. Default `true`. */
  listenForHost?: boolean;
  /** Override the document element (testing seam). */
  documentElement?: HTMLElement;
}

export interface TvDisplayController {
  /** The resolved display mode. */
  readonly mode: DisplayMode;
  /** Whether TV display is active. */
  isTv(): boolean;
  /** Switch modes at runtime (e.g. in response to a host message). */
  setMode(mode: DisplayMode): void;
  /** Remove listeners and injected styles. */
  dispose(): void;
}

// ---------------------------------------------------------------------------
// 10-foot token scale
// ---------------------------------------------------------------------------

const TV_STYLE_ATTR = 'data-tv-display-styles';

/**
 * The shared 10-foot scale. It rides on the same design tokens the React
 * Component Library publishes, so a scenario that already consumes those tokens
 * grows consistently and nothing has to be re-styled per app.
 *
 * `font-size` on the document element scales every rem-based utility (Tailwind
 * spacing/type); the explicit overrides cover the library's px-valued text,
 * spacing, and control-size tokens.
 */
export const TV_DISPLAY_CSS = `
:root[${DISPLAY_ATTRIBUTE}="${TV_DISPLAY_VALUE}"] {
  font-size: 20px;

  --font-size-sm: 18px;
  --font-size-lg: 24px;

  --text-xs: 16px;
  --text-body-sm-size: 18px;
  --text-body-sm-line: 26px;
  --text-body-size: 20px;
  --text-body-line: 30px;
  --text-caption-size: 16px;
  --text-caption-line: 22px;
  --text-label-size: 17px;
  --text-label-line: 22px;
  --text-subheading-size: 21px;
  --text-subheading-line: 28px;
  --text-heading-size: 26px;
  --text-heading-line: 34px;
  --text-title-size: 34px;
  --text-title-line: 42px;
  --text-display-size: 44px;
  --text-display-line: 52px;

  --space-3xs: 6px;
  --space-2xs: 12px;
  --space-xs: 18px;
  --space-sm: 24px;
  --space-md: 34px;
  --space-lg: 44px;
  --space-xl: 56px;
  --space-2xl: 68px;

  --icon-size-sm: 22px;
  --icon-size-md: 28px;
  --icon-size-lg: 32px;

  --control-size-xs: 44px;
  --control-size-sm: 50px;
  --control-size-md: 56px;
  --control-size-lg: 60px;
  --control-size-xl: 64px;
  --control-size-icon: 56px;
  --touch-target: 60px;
  --tap-target-min: 60px;
}
`.trim();

// ---------------------------------------------------------------------------
// Detection + lifecycle
// ---------------------------------------------------------------------------

function readUrlMode(search: string): DisplayMode | null {
  try {
    const params = new URLSearchParams(search);
    const value = (params.get('display') ?? params.get('tv') ?? '').toLowerCase();
    if (value === 'tv' || value === 'television' || value === '1') return 'tv';
    if (value === 'desktop') return 'desktop';
  } catch {
    /* URLSearchParams unavailable — treat as no signal */
  }
  return null;
}

/**
 * A television's browser identifies itself in the user agent. The TV launcher
 * and 10-foot browsers (Hisense/Google TV, Android TV, Fire TV, tvOS, the
 * Vrooli launcher marker) carry one of these tokens. This is the fallback for a
 * surface reached without a `?display=tv` host or URL signal — for example an
 * owner UI the installed TV launcher opens directly, which does not append the
 * query. A desktop user agent never matches.
 */
const TV_USER_AGENT =
  /\b(?:VrooliPortalTV\/\d+|SmartTV|Android ?TV|Google ?TV|Fire ?TV|AFT[A-Z]|BRAVIA|tvOS|AppleTV|HbbTV|NetCast|Web0S|webOS ?TV|Tizen|Hisense)\b/i;

function readUserAgentMode(): DisplayMode | null {
  if (typeof navigator === 'undefined' || typeof navigator.userAgent !== 'string') return null;
  return TV_USER_AGENT.test(navigator.userAgent) ? 'tv' : null;
}

/** Resolve the display mode without applying it. */
export function resolveDisplayMode(
  options: Pick<TvDisplayOptions, 'mode'> = {},
  search = typeof window !== 'undefined' ? window.location.search : '',
): DisplayMode {
  if (options.mode) return options.mode;
  return readUrlMode(search) ?? readUserAgentMode() ?? 'desktop';
}

function injectTvDisplayStyles(): HTMLStyleElement {
  const existing = document.querySelector(`style[${TV_STYLE_ATTR}]`);
  if (existing instanceof HTMLStyleElement) return existing;
  const style = document.createElement('style');
  style.setAttribute(TV_STYLE_ATTR, '');
  style.textContent = TV_DISPLAY_CSS;
  document.head.appendChild(style);
  return style;
}

/**
 * Activate TV display for this document and return a controller.
 *
 * Safe to call in every document: on desktop (no signal) it is a no-op that
 * only listens for a later host message.
 */
export function initTvDisplay(options: TvDisplayOptions = {}): TvDisplayController {
  const documentElement =
    options.documentElement ?? (typeof document !== 'undefined' ? document.documentElement : undefined);
  const injectStyles = options.injectStyles ?? true;
  const listenForHost = options.listenForHost ?? true;

  let mode = resolveDisplayMode(options);
  let styleElement: HTMLStyleElement | null = null;

  const apply = (): void => {
    if (!documentElement) return;
    if (mode === 'tv') {
      documentElement.setAttribute(DISPLAY_ATTRIBUTE, TV_DISPLAY_VALUE);
      if (injectStyles) styleElement = injectTvDisplayStyles();
    } else {
      if (documentElement.getAttribute(DISPLAY_ATTRIBUTE) === TV_DISPLAY_VALUE) {
        documentElement.removeAttribute(DISPLAY_ATTRIBUTE);
      }
      if (styleElement) {
        styleElement.remove();
        styleElement = null;
      }
    }
  };

  apply();

  const onMessage = (event: MessageEvent): void => {
    const data = event.data as { v?: unknown; t?: unknown; mode?: unknown } | null;
    if (!data || typeof data !== 'object' || data.v !== 1 || data.t !== 'DISPLAY') return;
    if (data.mode === 'tv' || data.mode === 'desktop') {
      mode = data.mode;
      apply();
    }
  };

  if (listenForHost && typeof window !== 'undefined') {
    window.addEventListener('message', onMessage);
  }

  return {
    get mode() {
      return mode;
    },
    isTv: () => mode === 'tv',
    setMode(next: DisplayMode) {
      mode = next;
      apply();
    },
    dispose() {
      if (listenForHost && typeof window !== 'undefined') {
        window.removeEventListener('message', onMessage);
      }
      if (documentElement && documentElement.getAttribute(DISPLAY_ATTRIBUTE) === TV_DISPLAY_VALUE) {
        documentElement.removeAttribute(DISPLAY_ATTRIBUTE);
      }
      if (styleElement) {
        styleElement.remove();
        styleElement = null;
      }
    },
  };
}

/** Remove a previously injected TV display style element. */
export function removeTvDisplayStyles(style: HTMLStyleElement): void {
  style.remove();
}
