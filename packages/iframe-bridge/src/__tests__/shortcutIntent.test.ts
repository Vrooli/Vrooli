import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  emitScenarioNavigationIntent,
  emitShortcutIntent,
  HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO,
  parseScenarioNavigationIntent,
} from '../shortcutIntent.js';

describe('emitShortcutIntent', () => {
  const parentDescriptor = Object.getOwnPropertyDescriptor(window, 'parent');

  afterEach(() => {
    if (parentDescriptor) {
      Object.defineProperty(window, 'parent', parentDescriptor);
    }
  });

  it('returns false outside an iframe', () => {
    expect(emitShortcutIntent({ action: 'host.open-global-switcher' })).toBe(false);
  });

  it('posts the normalized protocol payload to the configured parent origin', () => {
    const postMessage = vi.fn();
    Object.defineProperty(window, 'parent', { configurable: true, value: { postMessage } });

    expect(emitShortcutIntent({ action: ' host.open-global-switcher ', chord: 'Ctrl+K' }, { parentOrigin: 'https://host.test' })).toBe(true);
    expect(postMessage).toHaveBeenCalledWith({
      v: 1,
      t: 'SHORTCUT',
      intent: expect.objectContaining({
        action: 'host.open-global-switcher',
        outcome: 'unhandled',
        chord: 'Ctrl+K',
        source: 'keyboard',
        detail: null,
      }),
    }, 'https://host.test');
  });

  it('rejects an empty action without posting', () => {
    const postMessage = vi.fn();
    Object.defineProperty(window, 'parent', { configurable: true, value: { postMessage } });

    expect(emitShortcutIntent({ action: '   ' })).toBe(false);
    expect(postMessage).not.toHaveBeenCalled();
  });
});

describe('scenario navigation intent', () => {
  it('emits a validated scenario ID and app-relative route', () => {
    const postMessage = vi.fn();
    Object.defineProperty(window, 'parent', { configurable: true, value: { postMessage } });

    expect(emitScenarioNavigationIntent({
      scenarioId: 'react-component-library',
      path: '/design?workspace=ws_123&page=pg_home',
    })).toBe(true);
    expect(postMessage).toHaveBeenCalledWith(expect.objectContaining({
      t: 'SHORTCUT',
      intent: expect.objectContaining({
        action: HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO,
        detail: {
          scenarioId: 'react-component-library',
          path: '/design?workspace=ws_123&page=pg_home',
        },
      }),
    }), window.location.origin);
  });

  it.each([
    ['external URL', { scenarioId: 'react-component-library', path: 'https://evil.test/' }],
    ['network path', { scenarioId: 'react-component-library', path: '//evil.test/' }],
    ['backslash path', { scenarioId: 'react-component-library', path: '/\\evil.test/' }],
    ['dot traversal', { scenarioId: 'react-component-library', path: '/../settings' }],
    ['encoded dot traversal', { scenarioId: 'react-component-library', path: '/%2e%2e/settings' }],
    ['invalid scenario ID', { scenarioId: '../planner', path: '/plan' }],
  ])('rejects %s', (_name, intent) => {
    expect(emitScenarioNavigationIntent(intent)).toBe(false);
    expect(parseScenarioNavigationIntent({
      action: HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO,
      detail: intent,
    })).toBeNull();
  });
});
