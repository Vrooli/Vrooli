import { mergeWithPreset } from '../browser-profile/presets';
import type { Page, Request } from 'playwright-core';
import { BrowserNetworkMode as Mode } from '@vrooli/proto-types/browser-automation-studio/v1/base/browser_profile_pb';
import type { SessionSpec } from '../types/session';
import { InvalidInstructionError } from '../utils';
import { requireAnonymousSession } from './simulation';
import { accessibility } from './journey-audit';
import { type Click, observeInput } from './journey-input';

export interface JourneyCapture {
  console: boolean;
  network: boolean;
  interactions: boolean;
  checkpoints?: string[];
}

interface Step {
  node_id: string;
  warnings: number;
  console_errors: number;
  exceptions: number;
  requests: number;
  pending_requests: number;
  failed: number;
  expected_offline: number;
  http: number[];
  focus_moves: number;
  focus_returns: number;
  focus_order?: number[];
  retry?: boolean;
  axe?: Awaited<ReturnType<typeof accessibility>>;
}
export interface Observation {
  execution_id: string;
  incomplete?: boolean;
  pointer_missing?: boolean;
  steps: Step[];
  clicks: (Click & { node_id: string; segment: number })[];
}
export function validateJourney(spec: SessionSpec): JourneyCapture | undefined {
  const options = spec.journey;
  if (options === undefined) return;
  requireAnonymousSession(spec);
  if (
    !options ||
    Object.keys(options).some(
      (k) => !['console', 'network', 'interactions', 'checkpoints'].includes(k)
    ) ||
    [options.console, options.network, options.interactions].some((v) => typeof v !== 'boolean') ||
    (options.checkpoints !== undefined &&
      (!Array.isArray(options.checkpoints) ||
        options.checkpoints.length < 1 ||
        options.checkpoints.length > 3 ||
        new Set(options.checkpoints).size !== options.checkpoints.length ||
        options.checkpoints.some(
          (v) => typeof v !== 'string' || !/^[a-zA-Z0-9._:-]{1,128}$/.test(v)
        )))
  ) {
    throw new InvalidInstructionError('Invalid observation settings');
  }
  return options;
}

// The authenticated lease owns the whole observation window. Counts attach to
// the active step, including activity between instructions. No log contents,
// addresses, headers, response bodies or credential values leave this observer.
export async function observeJourney(page: Page, spec: SessionSpec, options: JourneyCapture) {
  const result: Observation = { execution_id: spec.execution_id, steps: [], clicks: [] };
  let active: Step | undefined;
  const simulation = spec.browser_profile?.simulation;
  let offline = simulation?.network === Mode.OFFLINE;
  const remaining = new Set(options.checkpoints);
  let finished = false;
  let beforeClicks = 0;
  const incomplete = () => {
    if (!finished) result.incomplete = true;
  };
  page.context().on('page', incomplete);
  page.on('crash', incomplete);
  const cdp =
    options.console || options.interactions ? await page.context().newCDPSession(page) : undefined;
  if (options.console && cdp) {
    // Browser resource diagnostics are already classified by the network
    // observer. Only count console calls, never retain their arguments.
    cdp.on('Runtime.consoleAPICalled', ({ type }) => {
      if (!active) return;
      if (type === 'warning') active.warnings++;
      if (type === 'error' || type === 'assert') active.console_errors++;
    });
    page.on('pageerror', () => {
      if (active) active.exceptions++;
    });
  }
  if (options.network) {
    // Attribute late responses to the step that issued each request. A
    // request awaiting headers at close is unmeasured, never a success.
    const disconnected = new WeakSet<Request>();
    const issued = new WeakMap<Request, Step>();
    const answered = new WeakSet<Request>();
    page.on('request', (request) => {
      if (!active) return;
      issued.set(request, active);
      active.requests++;
      active.pending_requests++;
      if (offline) disconnected.add(request);
    });
    page.on('response', (response) => {
      const request = response.request(),
        step = issued.get(request);
      if (finished || !step || answered.has(request)) return;
      answered.add(request);
      step.pending_requests--;
      if (response.status() < 400) return;
      if (step.http.length < 32) step.http.push(response.status());
      else incomplete();
    });
    page.on('requestfailed', (request) => {
      const step = issued.get(request);
      if (finished || !step) return;
      if (!answered.has(request)) step.pending_requests--;
      if (
        (offline || disconnected.has(request)) &&
        request.failure()?.errorText === 'net::ERR_INTERNET_DISCONNECTED'
      )
        step.expected_offline++;
      else step.failed++;
    });
  }
  await cdp?.send('Runtime.enable');
  if (options.interactions && cdp) {
    const behavior = mergeWithPreset(spec.browser_profile).behavior;
    const direct = behavior.mouse_movement_style === 'linear' && !behavior.mouse_jitter_amount;
    const missing = () => {
      if (!finished) result.pointer_missing = true;
    };
    await observeInput(
      cdp,
      (event, segment) => {
        if (!active) return;
        if ('focus' in event) {
          active.focus_moves++;
          active.focus_order ??= [];
          if (active.focus_order.length < 32) active.focus_order.push(event.order);
          if (event.focus) active.focus_returns++;
        } else if (result.clicks.length < 256) {
          result.clicks.push({
            ...event,
            segment,
            node_id: active.node_id,
            ...(direct ? {} : { samples: 0, travel: 0, overshoot: undefined }),
          });
        } else missing();
      },
      missing
    ).catch(missing);
  }
  return {
    begin(current: Page, node_id: string, attempt: number) {
      active = undefined;
      if (finished || page !== current || page.isClosed() || result.steps.length >= 512) {
        incomplete();
        return;
      }
      if (simulation?.network === Mode.INTERRUPT) {
        if (node_id === simulation.offline_node_id) offline = true;
        if (node_id === simulation.online_node_id) offline = false;
      }
      beforeClicks = result.clicks.length;
      active = {
        node_id,
        ...(options.network && attempt > 1 ? { retry: true } : {}),
        warnings: 0,
        console_errors: 0,
        exceptions: 0,
        requests: 0,
        pending_requests: 0,
        failed: 0,
        expected_offline: 0,
        http: [],
        focus_moves: 0,
        focus_returns: 0,
      };
      result.steps.push(active);
    },
    async checkpoint(current: Page, expectsClick: boolean) {
      if (expectsClick && options.interactions && beforeClicks === result.clicks.length)
        result.pointer_missing = true;
      if (!active || finished || current !== page || !remaining.delete(active.node_id)) return;
      const step = active;
      const axe = await accessibility(page);
      if (!finished && axe) step.axe = axe;
    },
    finish() {
      active = undefined;
      finished = true;
      return result;
    },
  };
}
export type JourneyObserver = Awaited<ReturnType<typeof observeJourney>>;
