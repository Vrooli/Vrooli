// DOC: docs/internal/SEAMS.md#ui-and-api-contract-seam
import { buildRootUrl, buildUrl as buildApiUrl } from '../../lib/api-client';
import type { APIError, ErrorCode, ErrorDetail, RecoveryAction } from '../../types';
import { isAbortError } from '../utils/errors';
import { isRecord } from '../utils/typeGuards';
import { gate } from '../signIn/gate';
import { SignInFirst } from '../signIn/SignInFirst';
import { ApiErrorException } from './ApiErrorException';
import { applyRemoteSubject, remoteSubjectQuery } from './remoteSubject';

/** What a call may say besides the browser's own options. */
export interface ApiRequest extends RequestInit {
  /** The app asks for this by itself on every page, so it never opens the sign-in. */
  background?: boolean;
}

/** Merge a base header record with an optional `HeadersInit` into a plain object. */
function mergeHeaders(base: Record<string, string>, extra?: HeadersInit): Record<string, string> {
  const merged: Record<string, string> = { ...base };
  if (!extra) return merged;
  if (extra instanceof Headers) {
    extra.forEach((value, key) => { merged[key] = value; });
  } else if (Array.isArray(extra)) {
    for (const [key, value] of extra) merged[key] = value;
  } else {
    Object.assign(merged, extra);
  }
  return merged;
}

function asRecord(value: unknown): Record<string, unknown> | undefined {
  return isRecord(value) ? value : undefined;
}

function isErrorCode(value: unknown): value is ErrorCode {
  switch (value) {
    case 'validation':
    case 'unauthorized':
    case 'forbidden':
    case 'not_found':
    case 'conflict':
    case 'cooldown':
    case 'unavailable':
    case 'internal':
    case 'network':
      return true;
    default:
      return false;
  }
}

function isRecoveryAction(value: unknown): value is RecoveryAction {
  switch (value) {
    case 'fix_input':
    case 'authenticate':
    case 'wait':
    case 'check_config':
    case 'contact_admin':
    case 'none':
      return true;
    default:
      return false;
  }
}

function readErrorDetail(value: unknown): ErrorDetail | undefined {
  const record = asRecord(value);
  if (!record || !isErrorCode(record.code) || typeof record.message !== 'string' || typeof record.retryable !== 'boolean') {
    return undefined;
  }
  if (record.recovery !== undefined && !isRecoveryAction(record.recovery)) return undefined;
  if (record.retry_after_seconds !== undefined && (typeof record.retry_after_seconds !== 'number' || !Number.isFinite(record.retry_after_seconds))) return undefined;
  if (record.field !== undefined && typeof record.field !== 'string') return undefined;
  if (record.request_id !== undefined && typeof record.request_id !== 'string') return undefined;

  return {
    code: record.code,
    message: record.message,
    retryable: record.retryable,
    ...(typeof record.retry_after_seconds === 'number' ? { retry_after_seconds: record.retry_after_seconds } : {}),
    ...(typeof record.field === 'string' ? { field: record.field } : {}),
    ...(isRecoveryAction(record.recovery) ? { recovery: record.recovery } : {}),
    ...(typeof record.request_id === 'string' ? { request_id: record.request_id } : {}),
  };
}

/** Parse an error response into a normalized APIError. */
async function parseErrorResponse(response: Response): Promise<APIError> {
  const errorText = await response.text();
  try {
    const parsed: unknown = JSON.parse(errorText);
    const record = asRecord(parsed);
    if (!record) throw new TypeError('Error response must be an object');
    // Unified format: { error: { code, message, retryable, ... } }
    const detail = readErrorDetail(record.error);
    if (detail) {
      return {
        error: detail.message,
        detail,
        timestamp: new Date().toISOString(),
      };
    }
    // Legacy or unexpected JSON — use what we can.
    return {
      error: typeof record.error === 'string' ? record.error : response.statusText,
      timestamp: new Date().toISOString(),
    };
  } catch {
    return {
      error: `HTTP ${response.status}: ${response.statusText}`,
      timestamp: new Date().toISOString(),
    };
  }
}

/** Build a network-error APIError (fetch itself threw). */
function networkError(): APIError {
  return {
    error: 'Unable to reach the server. Check your connection.',
    detail: { code: 'network', message: 'Unable to reach the server. Check your connection.', retryable: true, recovery: 'wait' },
    timestamp: new Date().toISOString(),
  };
}

type DesktopAuthWindow = Window & {
  desktop?: {
    auth?: {
      getAccessToken?: () => Promise<string | null>;
      getLocalSessionToken?: () => Promise<string | null>;
    };
  };
};

function headersHave(headers: HeadersInit | undefined, name: string): boolean {
  if (!headers) return false;
  const target = name.toLowerCase();
  try {
    const normalized = new Headers(headers);
    return normalized.has(target);
  } catch {
    return false;
  }
}

async function withDesktopAuth(url: string, options?: RequestInit): Promise<RequestInit | undefined> {
  if (typeof window === 'undefined') return options;
  const auth = (window as DesktopAuthWindow).desktop?.auth;
  if (!auth) return options;
  let token: string | null | undefined;
  try {
    token = await auth.getAccessToken?.();
  } catch {
    token = undefined;
  }
  const hasAuthorization = headersHave(options?.headers, 'Authorization');
  const headers = new Headers(options?.headers);
  if (token && !hasAuthorization) headers.set('Authorization', 'Bearer ' + token);
  if (!headersHave(options?.headers, 'X-Vrooli-Local-Session')) {
    try {
      const parsed = new URL(url, window.location.origin);
      if (parsed.origin === window.location.origin) {
        const local = await auth.getLocalSessionToken?.();
        if (local) headers.set('X-Vrooli-Local-Session', local);
      }
    } catch {
      // Leave the request without a local-session header.
    }
  }
  if ([...headers.keys()].length === 0) return options;
  return { ...options, headers };
}

/** `fetch` with this app's own proof of who is asking, for a client that makes its own requests. */
export const authorizedFetch: typeof fetch = async (input, init) => {
  const url = input instanceof Request ? input.url : String(input);
  return fetch(input, await withDesktopAuth(url, init));
};

function sentOptions(options?: ApiRequest): RequestInit | undefined {
  if (options?.background === undefined) return options;
  const { background: _, ...sent } = options;
  return sent;
}

/** Execute the transport phase shared by both JSON and protobuf requests. */
async function fetchSuccessfulResponse(url: string, asked: ApiRequest | undefined, options: RequestInit | undefined): Promise<Response> {
  let response: Response | undefined;
  try {
    response = await gate.pass({
      send: async () => fetch(url, await withDesktopAuth(url, options)),
      changes: !['GET', 'HEAD'].includes((asked?.method ?? 'GET').toUpperCase()),
      background: asked?.background,
      signal: asked?.signal,
    });
  } catch (err) {
    if (isAbortError(err)) throw err;
    throw new ApiErrorException(networkError());
  }
  if (!response) throw new SignInFirst();
  if (!response.ok) throw new ApiErrorException(await parseErrorResponse(response));
  return response;
}

/** Decode the response-body phase and normalize malformed JSON consistently. */
async function readJsonResponse(response: Response): Promise<unknown> {
  try {
    const json: unknown = await response.json();
    return json;
  } catch {
    throw new ApiErrorException({
      error: 'Invalid response from server',
      detail: { code: 'internal', message: 'Failed to parse server response', retryable: false },
      timestamp: new Date().toISOString(),
    });
  }
}

function invalidResponseFormat(): ApiErrorException {
  return new ApiErrorException({
    error: 'Invalid response format',
    detail: { code: 'internal', message: 'Failed to decode server response', retryable: false },
    timestamp: new Date().toISOString(),
  });
}

/**
 * Shared fetch utility that handles:
 * - Prepending the API base URL
 * - JSON response parsing
 * - Error normalization into APIError
 * - Optional AbortSignal forwarding
 *
 * Supply a parser when the caller needs a typed response. Without one, the
 * JSON body remains unknown and must be validated by its consumer.
 */
export function apiFetch(path: string, options?: ApiRequest): Promise<unknown>;
export function apiFetch<T>(path: string, parser: (data: unknown) => T, options?: ApiRequest): Promise<T>;
export async function apiFetch<T>(
  path: string,
  parserOrOptions?: ((data: unknown) => T) | ApiRequest,
  options?: ApiRequest,
): Promise<T | unknown> {
  const parser = typeof parserOrOptions === 'function' ? parserOrOptions : undefined;
  const requestOptions = typeof parserOrOptions === 'function' ? options : parserOrOptions;
  const url = buildApiUrl(applyRemoteSubject(path));
  const response = await fetchSuccessfulResponse(url, requestOptions, sentOptions(requestOptions));
  const json = await readJsonResponse(response);
  if (!parser) return json;
  try {
    return parser(json);
  } catch {
    throw invalidResponseFormat();
  }
}

// Connect's binary codec is opt-in per generated contract. The REST relay
// always keeps the JSON parser, along with the node and binding in its URL.
interface ProtoParser<T> {
  (data: unknown): T;
  binary?: {
    encode: (body: Record<string, unknown>) => Uint8Array;
    decode: (bytes: Uint8Array) => T;
  };
}

export async function protoFetch<T>(
  path: string,
  parser: ProtoParser<T>,
  options?: ApiRequest,
): Promise<T> {
  const connectCall = buildConnectCall(path, options);
  const binary = connectCall && parser.binary;
  const url = connectCall ? buildRootUrl(connectCall.procedure + remoteSubjectQuery(path)) : buildApiUrl(applyRemoteSubject(path));
  const requestOptions: RequestInit = {
    ...sentOptions(options),
    method: connectCall ? 'POST' : options?.method,
    body: connectCall && binary ? new Uint8Array(binary.encode(connectCall.body))
      : connectCall ? JSON.stringify(connectCall.body) : options?.body,
    headers: mergeHeaders({ 'Content-Type': binary ? 'application/proto' : 'application/json' }, options?.headers),
  };
  const response = await fetchSuccessfulResponse(url, options, requestOptions);
  if (binary) {
    const bytes = await response.arrayBuffer();
    try {
      return binary.decode(new Uint8Array(bytes));
    } catch {
      throw invalidResponseFormat();
    }
  }
  const json = await readJsonResponse(response);
  try {
    return parser(connectCall?.unwrap(json) ?? json);
  } catch {
    throw invalidResponseFormat();
  }
}

interface ConnectCall {
  procedure: string;
  body: Record<string, unknown>;
  unwrap(data: unknown): unknown;
}

const identity = (data: unknown): unknown => data;
const field = (name: string) => (data: unknown): unknown => asRecord(data)?.[name];

function readJSONBody(options?: RequestInit): Record<string, unknown> {
  const body = options?.body;
  if (typeof body !== 'string' || body.trim() === '') return {};
  try {
    const parsed: unknown = JSON.parse(body);
    return asRecord(parsed) ?? {};
  } catch {
    return {};
  }
}

function secondsFromWindow(value: string | null): number | undefined {
  if (!value) return undefined;
  const numeric = Number(value);
  if (Number.isFinite(numeric) && numeric > 0) return Math.floor(numeric);
  const match = value.match(/^(\d+)(ms|s|m|h)$/);
  if (!match) return undefined;
  const amount = Number(match[1]);
  if (!Number.isFinite(amount) || amount <= 0) return undefined;
  switch (match[2]) {
    case 'ms':
      return Math.max(1, Math.ceil(amount / 1000));
    case 's':
      return amount;
    case 'm':
      return amount * 60;
    case 'h':
      return amount * 3600;
    default:
      return undefined;
  }
}

function boolParam(value: string | null): boolean {
  return value === '1' || value === 'true';
}

function intParam(value: string | null): number | undefined {
  if (!value) return undefined;
  const parsed = Number(value);
  return Number.isFinite(parsed) && parsed > 0 ? Math.floor(parsed) : undefined;
}

function buildConnectCall(rawPath: string, options?: RequestInit): ConnectCall | null {
  const url = new URL(rawPath, 'http://system-monitor.local');
  const path = url.pathname.replace(/^\/api\/v1/, '');
  const body = readJSONBody(options);
  const method = (options?.method ?? 'GET').toUpperCase();

  const metrics = '/vrooli.system_monitor.v1.metrics.MetricsService';
  const deviceGraph = '/vrooli.system_monitor.v1.devicegraph.DeviceGraphService';
  const settings = '/vrooli.system_monitor.v1.settings.SettingsService';
  const reports = '/vrooli.system_monitor.v1.reports.ReportsService';
  const capacity = '/vrooli.system_monitor.v1.capacity.CapacityService';
  const investigations = '/vrooli.system_monitor.v1.investigations.InvestigationsService';
  const scripts = '/vrooli.system_monitor.v1.scripts.ScriptsService';
  const alerts = '/vrooli.system_monitor.v1.alerts.AlertsService';

  switch (path) {
    case '/metrics/current':
      if (url.searchParams.has('node')) return null;
      return { procedure: `${metrics}/GetCurrentMetrics`, body: { fresh: boolParam(url.searchParams.get('fresh')) }, unwrap: field('metrics') };
    case '/metrics/devices':
      if (url.searchParams.has('node')) return null;
      return { procedure: `${deviceGraph}/GetDeviceGraph`, body: {}, unwrap: field('graph') };
    case '/metrics/detailed':
      if (url.searchParams.has('node')) return null;
      return { procedure: `${metrics}/GetDetailedMetrics`, body: {}, unwrap: field('metrics') };
    case '/metrics/processes':
      if (url.searchParams.has('node')) return null;
      return { procedure: `${metrics}/GetProcessMonitor`, body: {}, unwrap: field('data') };
    case '/metrics/infrastructure':
      if (url.searchParams.has('node')) return null;
      return { procedure: `${metrics}/GetInfrastructureMonitor`, body: {}, unwrap: field('data') };
    case '/metrics/disk/details':
      if (url.searchParams.has('node')) return null;
      return {
        procedure: `${metrics}/GetDiskDetail`,
        body: {
          mount: url.searchParams.get('mount') ?? '',
          depth: intParam(url.searchParams.get('depth')),
          limit: intParam(url.searchParams.get('limit')),
          includeFiles: boolParam(url.searchParams.get('include_files')),
          ...(boolParam(url.searchParams.get('volumes_only')) && { volumesOnly: true }),
        },
        unwrap: field('data'),
      };
    case '/metrics/timeline': {
      if (url.searchParams.has('node')) return null;
      const view = url.searchParams.get('view');
      return {
        procedure: `${metrics}/GetMetricsTimeline`,
        body: {
          windowSeconds: intParam(url.searchParams.get('window')),
          sampleIntervalSeconds: intParam(url.searchParams.get('interval')),
          ...(view === 'fleet' ? { fleetSummary: true } : {}),
          ...(view === 'chart' || view === 'network' ? { chartSummary: true } : {}),
          ...(view === 'network' ? { includeInterfaceRates: true } : {}),
        },
        unwrap: field('timeline'),
      };
    }
    case '/metrics/processes/timeline':
      return {
        procedure: `${metrics}/GetProcessTimeline`,
        body: {
          windowSeconds: secondsFromWindow(url.searchParams.get('window')),
          ...(url.searchParams.has('rank') ? { rank: url.searchParams.get('rank') } : {}),
          ...(url.searchParams.has('start_utc') ? { startUtc: url.searchParams.get('start_utc') } : {}),
          ...(url.searchParams.has('end_utc') ? { endUtc: url.searchParams.get('end_utc') } : {}),
          owner: url.searchParams.get('owner') ?? '',
          top: intParam(url.searchParams.get('top')),
        },
        unwrap: field('timeline'),
      };
    case '/settings':
      if (method === 'PUT' || method === 'POST') {
        return { procedure: `${settings}/UpdateSettings`, body: { settings: body }, unwrap: identity };
      }
      return { procedure: `${settings}/GetSettings`, body: {}, unwrap: identity };
    case '/settings/reset':
      return { procedure: `${settings}/ResetSettings`, body: {}, unwrap: identity };
    case '/maintenance/state':
      if (method === 'POST' || method === 'PUT') {
        return { procedure: `${settings}/SetMaintenanceState`, body, unwrap: identity };
      }
      return { procedure: `${settings}/GetMaintenanceState`, body: {}, unwrap: identity };
    case '/alerts':
      return {
        procedure: `${alerts}/ListAlerts`,
        body: {
          status: url.searchParams.get('status') ?? '',
          includeEvents: boolParam(url.searchParams.get('include_events')),
          limit: intParam(url.searchParams.get('limit')),
        },
        unwrap: identity,
      };
    case '/reports':
      return { procedure: `${reports}/ListReports`, body: {}, unwrap: identity };
    case '/reports/generate':
      return { procedure: `${reports}/GenerateReport`, body, unwrap: identity };
    case '/capacity/overview':
      return { procedure: `${capacity}/GetCapacityOverview`, body: {}, unwrap: identity };
    case '/capacity/reconcile':
      return { procedure: `${capacity}/ReconcileCapacity`, body: {}, unwrap: identity };
    case '/capacity/usage':
      return {
        procedure: `${capacity}/GetCapacityUsage`,
        body: {
          pool: url.searchParams.get('pool') ?? '', days: intParam(url.searchParams.get('days')),
          ...(boolParam(url.searchParams.get('include_recent')) ? { includeRecent: true } : {}),
        },
        unwrap: identity,
      };
    case '/capacity/queue':
      return { procedure: `${capacity}/GetCapacityQueue`, body: {}, unwrap: identity };
    case '/capacity/footprints':
      return { procedure: `${capacity}/GetCapacityFootprints`, body: { resource: url.searchParams.get('resource') ?? '' }, unwrap: identity };
    case '/capacity/consumers':
      return {
        procedure: `${capacity}/GetCapacityConsumers`,
        body: {
          sort: url.searchParams.get('sort') ?? '', limit: intParam(url.searchParams.get('limit')),
          ...(boolParam(url.searchParams.get('include_rankings')) ? { includeRankings: true } : {}),
        },
        unwrap: identity,
      };
    case '/capacity/policy':
      if (method === 'POST' || method === 'PUT') {
        return { procedure: `${capacity}/SetCapacityPolicy`, body, unwrap: identity };
      }
      return { procedure: `${capacity}/GetCapacityPolicy`, body: {}, unwrap: identity };
    case '/investigations':
      return { procedure: `${investigations}/ListInvestigations`, body: { limit: intParam(url.searchParams.get('limit')) }, unwrap: field('investigations') };
    case '/investigations/latest':
    case '/investigations/agent/current':
      return { procedure: `${investigations}/GetLatestInvestigation`, body: {}, unwrap: field('investigation') };
    case '/investigations/trigger':
    case '/investigations/agent/spawn':
      return {
        procedure: `${investigations}/TriggerInvestigation`,
        body: {
          autoFix: Boolean(body.autoFix ?? body.auto_fix),
          note: typeof body.note === 'string' ? body.note : '',
        },
        unwrap: identity,
      };
    case '/investigations/cooldown':
      return { procedure: `${investigations}/GetCooldownStatus`, body: {}, unwrap: identity };
    case '/investigations/cooldown/reset':
      return { procedure: `${investigations}/ResetCooldown`, body: {}, unwrap: identity };
    case '/investigations/cooldown/period':
      return {
        procedure: `${investigations}/UpdateCooldownPeriod`,
        body: { cooldownPeriodSeconds: Number(body.cooldownPeriodSeconds ?? body.cooldown_period_seconds ?? 0) },
        unwrap: identity,
      };
    case '/investigations/scripts':
      return { procedure: `${scripts}/ListScripts`, body: {}, unwrap: identity };
    default:
      break;
  }

  const acknowledgment = path.match(/^\/alerts\/([^/]+)\/acknowledge$/);
  if (method === 'POST' && acknowledgment?.[1]) {
    return { procedure: `${alerts}/AcknowledgeAlert`, body: { id: decodeURIComponent(acknowledgment[1]) }, unwrap: identity };
  }
  let match = path.match(/^\/reports\/([^/]+)$/);
  if (match?.[1]) {
    return { procedure: `${reports}/GetReport`, body: { id: decodeURIComponent(match[1]) }, unwrap: identity };
  }
  match = path.match(/^\/investigations\/agent\/([^/]+)\/status$/);
  if (match?.[1]) {
    return { procedure: `${investigations}/GetInvestigation`, body: { id: decodeURIComponent(match[1]) }, unwrap: field('investigation') };
  }
  match = path.match(/^\/investigations\/agent\/([^/]+)\/stop$/);
  if (match?.[1]) {
    return { procedure: `${investigations}/StopAgent`, body: { id: decodeURIComponent(match[1]) }, unwrap: identity };
  }
  match = path.match(/^\/investigations\/scripts\/([^/]+)$/);
  if (match?.[1]) {
    if (method === 'PUT') {
      return { procedure: `${scripts}/UpdateScript`, body: { id: decodeURIComponent(match[1]), content: body.content ?? '' }, unwrap: identity };
    }
    return { procedure: `${scripts}/GetScript`, body: { id: decodeURIComponent(match[1]) }, unwrap: identity };
  }
  match = path.match(/^\/investigations\/scripts\/([^/]+)\/execute$/);
  if (match?.[1]) {
    return { procedure: `${scripts}/ExecuteScript`, body: { id: decodeURIComponent(match[1]), content: body.content }, unwrap: identity };
  }

  return null;
}

/** Type guard: returns true when `err` is shaped like an APIError. */
export function isApiError(err: unknown): err is APIError {
  const record = asRecord(err);
  return Boolean(record && typeof record.error === 'string'
    && (record.detail === undefined || readErrorDetail(record.detail) !== undefined)
    && (record.timestamp === undefined || typeof record.timestamp === 'string'));
}

/** Extract a human-readable message from any thrown value. */
export function extractErrorMessage(err: unknown, fallback = 'An unknown error occurred'): string {
  if (isApiError(err)) return err.error;
  if (err instanceof Error) return err.message;
  return fallback;
}

/** Normalize any thrown value into an APIError. */
export function toApiError(err: unknown): APIError {
  if (isApiError(err)) return err;
  if (isAbortError(err)) throw err;
  // Standard JS errors are NOT network errors — preserve their message
  if (err instanceof Error) {
    return {
      error: err.message,
      detail: { code: 'internal', message: err.message, retryable: false },
      timestamp: new Date().toISOString(),
    };
  }
  return networkError();
}
