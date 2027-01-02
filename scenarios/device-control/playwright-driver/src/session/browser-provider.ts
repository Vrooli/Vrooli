import { isWorkspaceTarget } from './workspace-scope';
import type { Browser } from 'playwright-core';
import type { SessionSpec } from '../types';
import { InvalidInstructionError } from '../utils/errors';
import type { BrowserManager } from './browser-manager';

// Hosted endpoints are short-lived provider credentials. Only the session
// admission call receives them. Never retain them in session state or errors.
export function resolveBrowserProvider(input: SessionSpec) {
  const { hosted_endpoint: endpoint, browser_backend: backend = 'managed', ...common } = input;
  const spec = { ...common, browser_backend: backend };
  if (spec.workspace_extensions !== undefined && (
    backend !== 'managed' || !isWorkspaceTarget({ spec }) || spec.reuse_mode !== 'fresh' ||
    spec.permission_profile || spec.app_target || !spec.workspace_extensions ||
    Object.keys(spec.workspace_extensions).length === 0 ||
    Object.entries(spec.workspace_extensions).some(([id, digest]) =>
      !/^[a-p]{32}$/.test(id) || typeof digest !== 'string' || !/^[a-f0-9]{64}$/.test(digest))
  )) throw new InvalidInstructionError('Pinned workspace extensions require a private managed target');
  if (!['managed', 'installed', 'browserbase'].includes(backend)) {
    throw new InvalidInstructionError('Unsupported browser backend');
  }
  if (backend !== 'browserbase' && endpoint !== undefined) {
    throw new InvalidInstructionError('Unexpected hosted browser endpoint');
  }
  if (backend !== 'managed') {
    if (spec.reuse_mode !== 'fresh') {
      throw new InvalidInstructionError('Non-managed sessions require a fresh isolated browser context');
    }
    if (spec.browser_profile || spec.app_target) {
      throw new InvalidInstructionError(
        'Non-managed sessions do not support managed identity profiles or external app targets'
      );
    }
    if (
      spec.storage_state !== undefined ||
      (spec.permissions?.length ?? 0) > 0 ||
      spec.fake_media !== undefined ||
      spec.audio_device_evidence === true ||
      spec.audio_playback_pause_ms !== undefined ||
      spec.audio_playback_start_delay_ms !== undefined ||
      spec.audio_playback_defer_start === true
    ) {
      throw new InvalidInstructionError(
        'Non-managed sessions do not accept restored browser state, direct permission grants, or managed audio settings'
      );
    }
  }
  if (backend !== 'browserbase') return { spec };

  if (!endpoint || !trustedEndpoint(endpoint) ||
      spec.permission_profile || spec.session_profile_version || spec.base_url ||
      spec.labels?.purpose !== 'hosted-browser-target') {
    throw new InvalidInstructionError('Invalid hosted browser admission');
  }

  const connect = async (manager: BrowserManager): Promise<Browser> => {
    try {
      return await manager.connectOverCDP(endpoint);
    } catch {
      // Playwright errors may contain the full URL, including the bearer key.
      throw new Error('Hosted browser connection failed');
    }
  };
  return { spec, connect };
}

function trustedEndpoint(value: string): boolean {
  try {
    const url = new URL(value);
    return url.protocol === 'wss:' && url.hostname.endsWith('.browserbase.com') &&
      !url.username && !url.password && !url.port;
  } catch {
    return false;
  }
}
