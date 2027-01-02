import { describe, expect, it } from 'vitest';
import {
  HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO,
  HOST_SHORTCUT_ACTION_OPEN_GLOBAL_SWITCHER,
} from '@vrooli/iframe-bridge';
import { isTrustedScenarioNavigationMessage } from './scenarioNavigationMessagePolicy';

describe('isTrustedScenarioNavigationMessage', () => {
  it('accepts scenario navigation intents from the same-origin scenario proxy', () => {
    expect(isTrustedScenarioNavigationMessage(
      { action: HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO },
      'http://localhost:3000',
      'http://localhost:3000',
    )).toBe(true);
  });

  it('rejects scenario navigation intents from an external preview origin', () => {
    expect(isTrustedScenarioNavigationMessage(
      { action: HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO },
      'https://example.org',
      'http://localhost:3000',
    )).toBe(false);
  });

  it('preserves other existing shortcut intents across preview origins', () => {
    expect(isTrustedScenarioNavigationMessage(
      { action: HOST_SHORTCUT_ACTION_OPEN_GLOBAL_SWITCHER },
      'https://example.org',
      'http://localhost:3000',
    )).toBe(true);
  });
});
