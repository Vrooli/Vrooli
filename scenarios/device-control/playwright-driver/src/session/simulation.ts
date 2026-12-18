import type { BrowserContext, Page } from 'playwright-core';
import { BrowserNetworkMode as Mode } from '@vrooli/proto-types/browser-automation-studio/v1/base/browser_profile_pb';
import type { SessionSpec } from '../types/session';
import type { SimulationSettings } from '../types/browser-profile';
import { InvalidInstructionError } from '../utils';

const boundary = /^[a-zA-Z0-9._:-]{1,128}$/;

export function requireAnonymousSession(spec: SessionSpec): void {
  const profile = spec.browser_profile;
  if (
    spec.labels?.mode !== 'execution' ||
    spec.reuse_mode !== 'fresh' ||
    spec.browser_backend !== 'managed' ||
    spec.storage_state ||
    spec.session_profile_version ||
    spec.permission_profile ||
    spec.hosted_endpoint ||
    spec.app_target ||
    spec.validation_context ||
    spec.fake_media ||
    spec.audio_device_evidence ||
    spec.required_capabilities?.tabs ||
    profile?.proxy ||
    Object.keys(profile?.extra_headers ?? {}).length
  ) {
    throw new InvalidInstructionError('Observation requires a fresh anonymous managed browser');
  }
}

/** Validate before allocating a context. No attached account, device, grant or socket. */
export function validateSimulation(spec: SessionSpec): SimulationSettings | undefined {
  const profile = spec.browser_profile;
  const request = profile?.simulation;
  if (request === undefined) return;
  requireAnonymousSession(spec);
  if (
    !request ||
    ![Mode.ONLINE, Mode.SLOW_3G, Mode.HIGH_LATENCY, Mode.OFFLINE, Mode.INTERRUPT].includes(
      request.network
    ) ||
    ![0, 1, 4, 6].includes(request.cpu_slowdown ?? 0) ||
    Object.keys(request).some(
      (key) => !['network', 'cpu_slowdown', 'offline_node_id', 'online_node_id'].includes(key)
    )
  ) {
    throw new InvalidInstructionError('Unsupported network or CPU setting');
  }
  const { offline_node_id: off, online_node_id: on } = request;
  if (
    request.network === Mode.INTERRUPT
      ? typeof off !== 'string' ||
        typeof on !== 'string' ||
        !boundary.test(off) ||
        !boundary.test(on) ||
        off === on
      : off !== undefined || on !== undefined
  ) {
    throw new InvalidInstructionError('Choose distinct browser steps to disconnect and reconnect');
  }
  return request;
}

/**
 * Runs on an execution's one fresh Chromium page. Chromium owns the CDP
 * overrides for the life of this target. No host settings, request interception,
 * injected page code or changes to the control/evidence channel.
 */
export async function installSimulation(
  context: BrowserContext,
  page: Page,
  request: SimulationSettings
): Promise<RunSimulation> {
  const slow = request.network === Mode.SLOW_3G;
  const throttle = slow || request.network === Mode.HIGH_LATENCY;
  const rate = request.cpu_slowdown ?? 1;
  if (throttle || rate > 1) {
    const cdp = await context.newCDPSession(page);
    if (rate > 1) await cdp.send('Emulation.setCPUThrottlingRate', { rate });
    if (throttle) {
      const conditions = {
        latency: slow ? 400 : 800,
        downloadThroughput: slow ? 50000 : -1,
        uploadThroughput: slow ? 50000 : -1,
      };
      const { ruleIds } = await cdp.send('Network.emulateNetworkConditionsByRule', {
        matchedNetworkConditions: [{ urlPattern: '', ...conditions }],
      });
      if (ruleIds.length !== 1) throw new Error('Chromium did not install the network condition');
      await cdp.send('Network.overrideNetworkState', { offline: false, ...conditions });
    }
  }
  if (request.network === Mode.OFFLINE) await context.setOffline(true);

  let state: 'initial' | 'offline' | 'restored' = 'initial';
  return async (active: Page, node: string) => {
    if (active !== page || page.isClosed()) return false;
    if (request.network !== Mode.INTERRUPT) return true;
    try {
      if (node === request.offline_node_id) {
        if (state === 'restored') return false;
        if (state === 'initial') await context.setOffline(true);
        state = 'offline';
      } else if (node === request.online_node_id) {
        if (state === 'initial') return false;
        if (state === 'offline') await context.setOffline(false);
        state = 'restored';
      }
      return true;
    } catch {
      // The instruction has not yet run. Preserve a precise, terminal receipt.
      return false;
    }
  };
}

export type RunSimulation = (page: Page, nodeId: string) => Promise<boolean>;
