/**
 * Spatial navigation bridge — wires `GamepadInputManager` to
 * `SpatialNavManager`, handles mode switching, and relays unhandled
 * actions to the host via the existing shortcut-intent protocol.
 *
 * This is the primary public entry point for the `./spatial` subpath.
 * Scenarios call `initSpatialNav()` and interact with the returned
 * `SpatialNavController`.
 *
 * Zero runtime dependencies. Framework-agnostic.
 */

import {
  GamepadInputManager,
  type GamepadAction,
  type GamepadInputOptions,
} from './gamepadInput.js';
import {
  SpatialNavManager,
  type Direction,
  type FocusGroupMode,
  type FocusGroupOptions,
  type SpatialNavOptions,
} from './spatialNav.js';
import { emitShortcutIntent } from './shortcutIntent.js';
import { initTvDisplay, type TvDisplayController } from './tvDisplay.js';
// Activation overlay is available as a standalone export for scenarios that
// want an explicit "press any button" prompt.  It is NOT wired into
// initSpatialNav — see `showActivationOverlay` in './activationOverlay.js'.

// ---------------------------------------------------------------------------
// Re-exports (so consumers only need `@vrooli/iframe-bridge/spatial`)
// ---------------------------------------------------------------------------

export { GamepadInputManager, type GamepadAction, type GamepadInputOptions } from './gamepadInput.js';
export {
  SpatialNavManager,
  FOCUSABLE_SELECTOR,
  type Direction,
  type FocusGroupMode,
  type FocusGroupOptions,
  type SpatialNavOptions,
} from './spatialNav.js';
export {
  DEFAULT_SPATIAL_FOCUS_CSS,
  injectSpatialStyles,
  removeSpatialStyles,
} from './spatialNavStyles.js';
export {
  showActivationOverlay,
  type ActivationOverlayOptions,
  type ActivationOverlayHandle,
  type DismissReason,
} from './activationOverlay.js';

// ---------------------------------------------------------------------------
// Public types
// ---------------------------------------------------------------------------

export interface SpatialNavBridgeOptions extends Omit<GamepadInputOptions, 'onAction'>, SpatialNavOptions {
  /**
   * Start gamepad polling immediately after initialisation.
   * Default `true`.
   */
  autoActivate?: boolean;
  /**
   * Relay unhandled gamepad actions to the host (app-monitor) via
   * `emitShortcutIntent`.  Default `true`.
   */
  hostRelay?: boolean;
  /**
   * Treat unmodified arrow keys like a directional pad. Defaults to on when
   * this document resolves to television display mode (a `?display=tv` host or
   * launcher signal), because a TV remote is the only pointer there; otherwise
   * off, since arrows ordinarily scroll documents and operate native widgets.
   * Set explicitly to force it on or off.
   */
  directionalKeys?: boolean;
  /** Let an embedding shell handle Back outside a modal after action handlers. */
  onUnhandledBack?: () => void;
  /**
   * Activate the shared TV (10-foot) display scale for this document.
   * Default `true`; harmless on desktop (a no-op unless a host or URL signal
   * selects TV). Pass `false` to opt a surface out entirely.
   */
  tvDisplay?: boolean;
}

export interface SpatialNavController {
  /** Stop polling, remove listeners, and clean up all state. */
  dispose(): void;
  /**
   * Register a focus group.
   * @returns A dispose function that unregisters the group.
   */
  registerGroup(
    element: HTMLElement,
    mode: FocusGroupMode,
    options?: FocusGroupOptions,
  ): () => void;
  /** Whether spatial mode is currently active. */
  isActive(): boolean;
  /** Manually enter spatial mode (normally auto-detected via D-pad). */
  enterSpatialMode(): void;
  /** Manually exit spatial mode (normally auto-detected via mouse). */
  exitSpatialMode(): void;
  /**
   * Push a modal scope — constrains all spatial navigation to within
   * `element` (e.g., a dialog).  Auto-focuses the first focusable child.
   * Supports nesting (dialog opens dialog).
   */
  pushScope(element: HTMLElement): void;
  /**
   * Pop the current modal scope, restoring the previous one (or root).
   */
  popScope(): void;
  /** Register a modal scope and remove that exact scope on cleanup. */
  registerScope(element: HTMLElement): () => void;
  /** Innermost focused handler runs first. Return true to consume the action. */
  registerActionHandler(element: HTMLElement, handler: GamepadActionHandler): () => void;
}

export type GamepadActionHandler = (action: GamepadAction) => boolean | void;

// Application ownership is per document, not per component or focus group.
let applicationController: SpatialNavController | undefined;
let applicationOptions: SpatialNavBridgeOptions | undefined;

/** Read the application controller without starting another polling loop. */
export function getSpatialNav(): SpatialNavController | undefined {
  return applicationController;
}

// ---------------------------------------------------------------------------
// Action → spatial nav wiring
// ---------------------------------------------------------------------------

/** Maps navigational GamepadActions to Directions. */
const ACTION_TO_DIRECTION: Partial<Record<GamepadAction, Direction>> = {
  'navigate-up': 'up',
  'navigate-down': 'down',
  'navigate-left': 'left',
  'navigate-right': 'right',
};
const KEY_TO_DIRECTION: Readonly<Record<string, Direction | undefined>> = {
  ArrowUp: 'up',
  ArrowDown: 'down',
  ArrowLeft: 'left',
  ArrowRight: 'right',
};
const NATIVE_ARROW_WIDGETS = 'textarea, select, [contenteditable]:not([contenteditable="false"]), [role="combobox"], [role="listbox"], [role="slider"], [role="spinbutton"], [role="tablist"]';
const NATIVE_ARROW_INPUTS = /^(radio|range|number|date|datetime-local|time|month|week)$/;
const SINGLE_LINE_EDITOR = /^(text|search|email|tel|url|password)$/;

// ---------------------------------------------------------------------------
// initSpatialNav
// ---------------------------------------------------------------------------

/**
 * Initialise gamepad-driven spatial navigation.
 *
 * Call this once in your app's entry point (e.g., `main.tsx`) after
 * `initIframeBridgeChild()`.  It works both inside and outside an iframe.
 *
 * ```ts
 * import { initSpatialNav } from '@vrooli/iframe-bridge/spatial';
 * initSpatialNav();
 * ```
 */
export function initSpatialNav(options?: SpatialNavBridgeOptions): SpatialNavController {
  if (applicationController) {
    // Repeated default initialization is safe. Configuration belongs to the
    // first owner; reject competing configuration instead of ignoring it.
    for (const key of Object.keys(options ?? {}) as (keyof SpatialNavBridgeOptions)[]) {
      if (options![key] !== applicationOptions?.[key]) {
        throw new Error(`Spatial navigation is already initialized with different ${key}`);
      }
    }
    return applicationController;
  }
  const hostRelay = options?.hostRelay ?? true;
  // Shared TV display scale. Every scenario already initializes spatial nav at
  // boot, so this is where the 10-foot layer turns on without per-app wiring.
  const tvDisplay: TvDisplayController | undefined =
    options?.tvDisplay === false ? undefined : initTvDisplay();
  // A television's remote is the only pointer, so unmodified arrows drive
  // focus there by default. The host forwards `display=tv` into embedded owner
  // documents, so an embedded app gets D-pad navigation without its own wiring.
  // An explicit option still wins for a surface that needs different behavior.
  const directionalKeys = options?.directionalKeys ?? tvDisplay?.isTv() ?? false;
  const handlers: { element: HTMLElement; handler: GamepadActionHandler }[] = [];

  const spatialNav = new SpatialNavManager({
    focusableSelector: options?.focusableSelector,
    injectDefaultFocusStyle: options?.injectDefaultFocusStyle,
    rootElement: options?.rootElement,
    getBoundingClientRect: options?.getBoundingClientRect,
    isVisible: options?.isVisible,
  });

  const handleAction = (action: GamepadAction): void => {
    const scope = spatialNav.activeScope;
    // A modal opened by pointer input may not have transferred native focus
    // yet. Its own handler must still receive Back; page handlers cannot.
    const focused = scope && !scope.contains(document.activeElement)
      ? scope : document.activeElement;
    const eligible = handlers.filter(({ element }) =>
      element.isConnected && focused && element.contains(focused) &&
      (!scope || scope.contains(element)),
    ).reverse().sort((a, b) => {
      if (a.element === b.element) return 0;
      if (a.element.contains(b.element)) return 1;
      if (b.element.contains(a.element)) return -1;
      return 0;
    });
    for (const entry of eligible) {
      if (handlers.includes(entry) && entry.handler(action) === true) return;
    }
    // B/back always navigates back — this is the only guaranteed escape on
    // console browsers where the virtual cursor may not be available.
    if (action === 'back') {
      if (!scope && options?.onUnhandledBack) options.onUnhandledBack();
      else spatialNav.goBack();
      return;
    }

    // Any other gamepad action activates spatial mode.
    if (!spatialNav.isActive()) {
      spatialNav.enterSpatialMode();
    }

    const direction = ACTION_TO_DIRECTION[action];

    if (direction) {
      const moved = spatialNav.moveFocus(direction);
      if (!moved && hostRelay) {
        emitShortcutIntent({
          action: `gamepad.${action}`,
          outcome: 'unhandled',
          source: 'programmatic',
        });
      }
      return;
    }

    switch (action) {
      case 'select':
        spatialNav.selectFocused();
        break;
      case 'page-next':
        if (!spatialNav.cycleFocusGroup('next') && hostRelay) {
          emitShortcutIntent({
            action: 'gamepad.page-next',
            outcome: 'unhandled',
            source: 'programmatic',
          });
        }
        break;
      case 'page-prev':
        if (!spatialNav.cycleFocusGroup('prev') && hostRelay) {
          emitShortcutIntent({
            action: 'gamepad.page-prev',
            outcome: 'unhandled',
            source: 'programmatic',
          });
        }
        break;
      case 'menu':
        if (hostRelay) {
          emitShortcutIntent({
            action: 'gamepad.menu',
            outcome: 'unhandled',
            source: 'programmatic',
          });
        }
        break;
    }
  };

  const gamepadInput = new GamepadInputManager({
    deadZone: options?.deadZone,
    repeatInitialDelayMs: options?.repeatInitialDelayMs,
    repeatIntervalMs: options?.repeatIntervalMs,
    getGamepads: options?.getGamepads,
    onAction: handleAction,
  });

  const onDirectionalKey = (event: KeyboardEvent): void => {
    const direction = KEY_TO_DIRECTION[event.key];
    if (!direction || event.defaultPrevented || event.isComposing ||
        event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    if (event.target instanceof Element && event.target.closest(NATIVE_ARROW_WIDGETS)) return;
    if (event.target instanceof HTMLInputElement) {
      const { type, list } = event.target;
      const horizontal = direction === 'left' || direction === 'right';
      if (list || NATIVE_ARROW_INPUTS.test(type) || (horizontal && SINGLE_LINE_EDITOR.test(type))) return;
    }
    spatialNav.enterSpatialMode();
    if (spatialNav.moveFocus(direction)) event.preventDefault();
  };
  if (directionalKeys) document.addEventListener('keydown', onDirectionalKey);

  if (options?.autoActivate !== false) {
    gamepadInput.start();
  }

  let disposed = false;
  const controller: SpatialNavController = {
    dispose() {
      if (disposed) return;
      disposed = true;
      handlers.length = 0;
      if (directionalKeys) document.removeEventListener('keydown', onDirectionalKey);
      tvDisplay?.dispose();
      gamepadInput.dispose();
      spatialNav.dispose();
      if (applicationController === controller) {
        applicationController = undefined;
        applicationOptions = undefined;
      }
    },
    registerGroup(element, mode, groupOptions) {
      return spatialNav.registerGroup(element, mode, groupOptions);
    },
    isActive() {
      return spatialNav.isActive();
    },
    enterSpatialMode() {
      spatialNav.enterSpatialMode();
    },
    exitSpatialMode() {
      spatialNav.exitSpatialMode();
    },
    pushScope(element) {
      spatialNav.pushScope(element);
    },
    popScope() {
      spatialNav.popScope();
    },
    registerScope(element) {
      if (disposed) throw new Error('Spatial navigation has been disposed');
      return spatialNav.pushScope(element);
    },
    registerActionHandler(element, handler) {
      if (disposed) throw new Error('Spatial navigation has been disposed');
      const entry = { element, handler };
      handlers.push(entry);
      return () => {
        const index = handlers.indexOf(entry);
        if (index >= 0) handlers.splice(index, 1);
      };
    },
  };
  applicationOptions = { ...options };
  applicationController = controller;
  return controller;
}
