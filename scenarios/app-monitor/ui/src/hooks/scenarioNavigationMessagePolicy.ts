import { HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO, type BridgeShortcutIntent } from '@vrooli/iframe-bridge';

/** Host scenario navigation is reserved for scenario previews served by this host origin. */
export function isTrustedScenarioNavigationMessage(
  intent: BridgeShortcutIntent | null | undefined,
  messageOrigin: string,
  hostOrigin: string,
): boolean {
  return intent?.action !== HOST_SHORTCUT_ACTION_NAVIGATE_SCENARIO || messageOrigin === hostOrigin;
}
