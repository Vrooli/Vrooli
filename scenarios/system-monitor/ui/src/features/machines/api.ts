import type { Machine, MachineBridge } from '../../types';
import { isRecord } from '../../shared/utils/typeGuards';
import { apiFetch } from '../../shared/api/apiFetch';

function requiredString(record: Record<string, unknown>, field: string): string {
  const value = record[field];
  if (typeof value !== 'string') throw new TypeError(`machine.${field} must be a string`);
  return value;
}

function requiredBoolean(record: Record<string, unknown>, field: string): boolean {
  const value = record[field];
  if (typeof value !== 'boolean') throw new TypeError(`machine.${field} must be a boolean`);
  return value;
}

function optionalString(record: Record<string, unknown>, field: string): string | undefined {
  const value = record[field];
  if (value === undefined || value === null) return undefined;
  if (typeof value !== 'string') throw new TypeError(`machine.${field} must be a string`);
  return value;
}

function parseGrantLevel(value: unknown): Machine['grant_level'] {
  if (value === undefined || value === null) return undefined;
  if (value !== 'none' && value !== 'read' && value !== 'operate' && value !== 'full') {
    throw new TypeError('machine.grant_level is invalid');
  }
  return value;
}

function parseScopes(value: unknown): string[] | undefined {
  if (value === undefined || value === null) return undefined;
  if (!Array.isArray(value) || !value.every(scope => typeof scope === 'string')) {
    throw new TypeError('machine.scopes must be a string array');
  }
  return value;
}

function parseReadiness(value: unknown) {
  if (value === undefined || value === null) return undefined;
  if (!Array.isArray(value)) throw new TypeError('machine.readiness must be an array');
  return value.map(item => {
    if (!isRecord(item) || typeof item['identity'] !== 'string' || typeof item['passed'] !== 'boolean') {
      throw new TypeError('machine readiness entry is malformed');
    }
    if (item['detail'] !== undefined && typeof item['detail'] !== 'string') throw new TypeError('machine readiness detail must be a string');
    if (item['recovery_action'] !== undefined && typeof item['recovery_action'] !== 'string') throw new TypeError('machine recovery action must be a string');
    return {
      identity: item['identity'],
      passed: item['passed'],
      detail: typeof item['detail'] === 'string' ? item['detail'] : undefined,
      recovery_action: typeof item['recovery_action'] === 'string' ? item['recovery_action'] : undefined,
    };
  });
}

function parseHeartbeatAge(value: unknown): number | undefined {
  if (value === undefined || value === null) return undefined;
  if (typeof value !== 'number' || !Number.isFinite(value)) {
    throw new TypeError('machine.heartbeat_age_seconds must be a finite number');
  }
  return value;
}

function parseBridge(value: unknown): MachineBridge {
  if (!isRecord(value)) throw new TypeError('machine.bridge must be an object');
  const age = parseHeartbeatAge(value['heartbeat_age_seconds']);
  const level = parseGrantLevel(value['grant_level']);
  const scopes = parseScopes(value['scopes']);
  const readiness = parseReadiness(value['readiness']);
  const bridge: MachineBridge = {
    id: requiredString(value, 'id'),
    name: requiredString(value, 'name'),
    online: requiredBoolean(value, 'online'),
    heartbeat_fresh: requiredBoolean(value, 'heartbeat_fresh'),
    dispatchable: requiredBoolean(value, 'dispatchable'),
    status: requiredString(value, 'status'),
    read_access: requiredBoolean(value, 'read_access'),
  };
  if (age !== undefined) bridge.heartbeat_age_seconds = age;
  if (level !== undefined) bridge.grant_level = level;
  const grant = optionalString(value, 'grant');
  if (grant !== undefined) bridge.grant = grant;
  if (scopes !== undefined) bridge.scopes = scopes;
  if (readiness !== undefined) bridge.readiness = readiness;
  return bridge;
}

// A missing or malformed financial projection must not disable monitoring.
function rental(value: unknown): Machine['rental'] {
  if (!isRecord(value)) return;
  const { provider, region, monthly_minor, currency, tax_basis, price_observed_at, cleanup_due_at } = value;
  if ((provider !== 'hetzner' && provider !== 'digitalocean' && provider !== 'adopted-vps') ||
    typeof monthly_minor !== 'number' || !Number.isSafeInteger(monthly_minor) || monthly_minor <= 0 ||
    typeof currency !== 'string' || !/^[A-Z]{3}$/.test(currency) ||
    (tax_basis !== 'pre-tax' && tax_basis !== 'tax-inclusive') ||
    typeof price_observed_at !== 'string' || !Number.isFinite(Date.parse(price_observed_at)) ||
    Date.parse(price_observed_at) > Date.now()) return;
  const terms = { monthly_minor, currency, price_observed_at };
  if (provider === 'adopted-vps') return { ...terms, provider, tax_basis };
  if (typeof cleanup_due_at !== 'string' || !Number.isFinite(Date.parse(cleanup_due_at))) return;
  return { ...terms, provider, tax_basis, cleanup_due_at, region: typeof region === 'string' ? region : undefined };
}

function parseMachine(value: unknown): Machine {
  if (!isRecord(value)) throw new TypeError('machine must be an object');
  const level = parseGrantLevel(value['grant_level']);
  const heartbeatAge = parseHeartbeatAge(value['heartbeat_age_seconds']);
  const scopes = parseScopes(value['scopes']);
  const readiness = parseReadiness(value['readiness']);
  const terms = value.rental_unavailable === true ? undefined : rental(value.rental);

  const machine: Machine = {
    id: requiredString(value, 'id'),
    remote_unavailable: value.remote_unavailable === true || undefined,
    rental: terms,
    rental_unavailable: value.rental_unavailable === true || (value.rental != null && !terms) || undefined,
    name: requiredString(value, 'name'),
    os: optionalString(value, 'os'),
    arch: optionalString(value, 'arch'),
    online: requiredBoolean(value, 'online'),
    heartbeat_fresh: requiredBoolean(value, 'heartbeat_fresh'),
    heartbeat_age_seconds: heartbeatAge,
    dispatchable: requiredBoolean(value, 'dispatchable'),
    status: requiredString(value, 'status'),
    comparison_binding: optionalString(value, 'comparison_binding'),
    grant_level: level,
    grant: optionalString(value, 'grant'),
    scopes,
    readiness,
  };
  const readAccess = value['read_access'];
  if (readAccess !== undefined && readAccess !== null) {
    if (typeof readAccess !== 'boolean') throw new TypeError('machine.read_access must be a boolean');
    machine.read_access = readAccess;
  }
  if (value['bridge'] !== undefined && value['bridge'] !== null) {
    machine.bridge = parseBridge(value['bridge']);
  }
  return machine;
}

export function parseMachineList(value: unknown): Machine[] {
  if (!Array.isArray(value)) throw new TypeError('machines response must be an array');
  const machines = value.map(parseMachine);
  if (new Set(machines.map(m => m.id)).size !== machines.length) {
    throw new TypeError('machine inventory contains duplicate IDs');
  }
  return machines;
}

export function fetchMachines(signal?: AbortSignal, fleet = false): Promise<Machine[]> {
  return apiFetch(fleet ? '/machines?view=fleet' : '/machines', parseMachineList, { signal, cache: 'no-store' });
}

export interface PairingRequestSummary {
  id: string;
  name: string;
  os?: string;
  arch?: string;
  endpoint?: string;
  confirmation_words: string[];
  key_fingerprint?: string;
  created_at?: string;
}

export interface PairingPreset {
  name: string;
  description?: string;
  scopes: string[];
  grant_level?: 'none' | 'read' | 'operate' | 'full';
  elevated?: boolean;
  withholds?: string[];
}

export interface MachineConnectState {
  bridge_available: boolean;
  enrollment_available: boolean;
  error?: string;
  local?: MachineBridge;
  pending_requests: PairingRequestSummary[];
  presets: PairingPreset[];
}

export interface PairingCode {
  code: string;
  control_plane_public_key: string;
  expires_at?: string;
  preset: string;
  scopes: string[];
}

export interface PairingDecisionResult {
  node_id?: string;
  approved: boolean;
}

export interface GrantAccessResult {
  id: string;
  read_access: boolean;
  grant_level: string;
  grant: string;
  scopes: string[];
}

export interface MachineUpdateResult extends GrantAccessResult {
  name: string;
}

export interface MachineForgetResult {
  id: string;
  removed: boolean;
}

function parsePreset(value: unknown): PairingPreset {
  if (!isRecord(value) || typeof value['name'] !== 'string') throw new TypeError('pairing preset is malformed');
  const scopes = value['scopes'];
  const withholds = value['withholds'];
  if (!Array.isArray(scopes) || !scopes.every(scope => typeof scope === 'string')) throw new TypeError('pairing preset scopes are malformed');
  if (withholds !== undefined && withholds !== null && (!Array.isArray(withholds) || !withholds.every(scope => typeof scope === 'string'))) {
    throw new TypeError('pairing preset withholds are malformed');
  }
  const level = parseGrantLevel(value['grant_level']);
  const elevated = value['elevated'];
  if (elevated !== undefined && elevated !== null && typeof elevated !== 'boolean') {
    throw new TypeError('pairing preset elevated flag is malformed');
  }
  return {
    name: value['name'],
    description: typeof value['description'] === 'string' ? value['description'] : undefined,
    scopes,
    grant_level: level,
    elevated: elevated === true ? true : level === 'operate' || level === 'full' ? true : undefined,
    withholds: Array.isArray(withholds) ? withholds : undefined,
  };
}

function parseRequest(value: unknown): PairingRequestSummary {
  if (!isRecord(value) || typeof value['id'] !== 'string') throw new TypeError('pairing request is malformed');
  const words = value['confirmation_words'];
  if (!Array.isArray(words) || !words.every(word => typeof word === 'string')) throw new TypeError('pairing request words are malformed');
  return {
    id: value['id'],
    name: typeof value['name'] === 'string' ? value['name'] : value['id'],
    os: typeof value['os'] === 'string' ? value['os'] : undefined,
    arch: typeof value['arch'] === 'string' ? value['arch'] : undefined,
    endpoint: typeof value['endpoint'] === 'string' ? value['endpoint'] : undefined,
    confirmation_words: words,
    key_fingerprint: typeof value['key_fingerprint'] === 'string' ? value['key_fingerprint'] : undefined,
    created_at: typeof value['created_at'] === 'string' ? value['created_at'] : undefined,
  };
}

function parseConnectState(value: unknown): MachineConnectState {
  if (!isRecord(value)) throw new TypeError('machine connection state must be an object');
  if (typeof value['bridge_available'] !== 'boolean' || typeof value['enrollment_available'] !== 'boolean') {
    throw new TypeError('machine connection availability must be boolean');
  }
  const requests = value['pending_requests'];
  const presets = value['presets'];
  if (!Array.isArray(requests) || !Array.isArray(presets)) throw new TypeError('machine connection lists are malformed');
  return {
    bridge_available: value['bridge_available'],
    enrollment_available: value['enrollment_available'],
    error: typeof value['error'] === 'string' ? value['error'] : undefined,
    local: value['local'] !== undefined && value['local'] !== null ? parseBridge(value['local']) : undefined,
    pending_requests: requests.map(parseRequest),
    presets: presets.map(parsePreset),
  };
}

function parsePairingCode(value: unknown): PairingCode {
  if (!isRecord(value) || typeof value['code'] !== 'string' || typeof value['control_plane_public_key'] !== 'string' || typeof value['preset'] !== 'string') {
    throw new TypeError('pairing code response is malformed');
  }
  const scopes = value['scopes'];
  if (!Array.isArray(scopes) || !scopes.every(scope => typeof scope === 'string')) throw new TypeError('pairing code scopes are malformed');
  return {
    code: value['code'],
    control_plane_public_key: value['control_plane_public_key'],
    expires_at: typeof value['expires_at'] === 'string' ? value['expires_at'] : undefined,
    preset: value['preset'],
    scopes,
  };
}

function parseDecision(value: unknown): PairingDecisionResult {
  if (!isRecord(value) || typeof value['approved'] !== 'boolean') throw new TypeError('pairing decision response is malformed');
  return {
    node_id: typeof value['node_id'] === 'string' ? value['node_id'] : undefined,
    approved: value['approved'],
  };
}

function parseGrantAccess(value: unknown): GrantAccessResult {
  if (!isRecord(value) || typeof value['id'] !== 'string' || typeof value['read_access'] !== 'boolean' ||
      typeof value['grant_level'] !== 'string' || typeof value['grant'] !== 'string') {
    throw new TypeError('machine access response is malformed');
  }
  const scopes = value['scopes'];
  if (!Array.isArray(scopes) || !scopes.every(scope => typeof scope === 'string')) throw new TypeError('machine access scopes are malformed');
  return {
    id: value['id'], read_access: value['read_access'], grant_level: value['grant_level'],
    grant: value['grant'], scopes,
  };
}

export function fetchMachineConnect(signal?: AbortSignal): Promise<MachineConnectState> {
  return apiFetch('/machines/connect', parseConnectState, { signal, cache: 'no-store' });
}

export function issueMachinePairingCode(input: { name: string; preset: string }): Promise<PairingCode> {
  return apiFetch('/machines/connect/pairing-code', parsePairingCode, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  });
}

export function decideMachinePairingRequest(id: string, input: { approve: boolean; preset?: string; confirmation_words?: string[] }): Promise<PairingDecisionResult> {
  return apiFetch(`/machines/connect/requests/${encodeURIComponent(id)}/decision`, parseDecision, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  });
}

function parseMachineUpdate(value: unknown): MachineUpdateResult {
  if (!isRecord(value) || typeof value['name'] !== 'string') throw new TypeError('machine update response is malformed');
  return { ...parseGrantAccess(value), name: value['name'] };
}

function parseForgetMachine(value: unknown): MachineForgetResult {
  if (!isRecord(value) || typeof value['id'] !== 'string' || typeof value['removed'] !== 'boolean') {
    throw new TypeError('machine removal response is malformed');
  }
  return { id: value['id'], removed: value['removed'] };
}

export function grantMachineMonitorAccess(id: string): Promise<GrantAccessResult> {
  return apiFetch(`/machines/${encodeURIComponent(id)}/monitor-access`, parseGrantAccess, { method: 'POST' });
}

export function renameMachine(id: string, name: string): Promise<MachineUpdateResult> {
  return apiFetch(`/machines/${encodeURIComponent(id)}/rename`, parseMachineUpdate, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name }),
  });
}

export function applyMachinePermissions(id: string, input: { preset: string; confirm?: boolean }): Promise<MachineUpdateResult> {
  return apiFetch(`/machines/${encodeURIComponent(id)}/permissions`, parseMachineUpdate, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  });
}

export function forgetMachine(id: string, confirmName: string): Promise<MachineForgetResult> {
  return apiFetch(`/machines/${encodeURIComponent(id)}/forget`, parseForgetMachine, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ confirm_name: confirmName }),
  });
}
