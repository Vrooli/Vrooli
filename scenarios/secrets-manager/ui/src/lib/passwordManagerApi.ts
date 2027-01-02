import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";

export type VaultItem = {
  use_count?: number;
  id: string;
  vault_id: string;
  type: string;
  name: string;
  username?: string;
  uri?: string;
  folder?: string;
  tags: string[];
  favorite: boolean;
  trashed: boolean;
  // The dial on this login: only_me (default), some_agents or every_agent.
  who?: "only_me" | "some_agents" | "every_agent";
  // True for a login that can send, publish, delete or buy for you, or is a
  // main email, bank or card. It may never be handed to every agent.
  acts_for_you?: boolean;
  revision: number;
  created_at: string;
  updated_at: string;
};

export type ItemHistoryRecord = {
  id: string;
  item_id: string;
  version: number;
  changed_by: string;
  changed_at: string;
};

export type VaultStatus = {
  vault_id: string;
  workspace_id: string;
  status: "locked" | "unlocked";
  passphrase_configured?: boolean;
  passkeys_available?: boolean;
  open?: boolean;
  key_available: boolean;
  supports_recovery: boolean;
};

export type RecoveryStatus = {
  key_available: boolean;
  backup_status: string;
  restore_status: string;
  recovery_epoch: number;
  activation_status?: string;
  stale_capabilities?: string;
  evidence_owner: string;
  recovery_ready: boolean;
  remediation?: string;
  evidence_updated?: string;
  evidence?: Array<{
    kind: string;
    artifact_identity: string;
    source_generation?: string;
    checksum?: string;
    observed_at: string;
    verified: boolean;
    remediation?: string;
  }>;
};

export type ImportPreview = {
  version: number;
  format: string;
  item_count: number;
  duplicate_candidates: string[];
  unsupported_items: string[];
  requires_duplicate_policy: boolean;
};

export type EnrollmentStatus = {
  personal_entry?: "create" | "unlock" | "resume" | "open";
  owner_token_configured: boolean;
  member_configured: boolean;
  passphrase_configured: boolean;
  key_available: boolean;
  workspace_id: string;
  bootstrap_configured: boolean;
  enrolled: boolean;
  role_model: string[];
};

export type Grant = {
  parent_grant_id?: string;
  id: string;
  vault_id: string;
  item_id?: string;
  principal_type: string;
  principal_id: string;
  selector_mode: "current_snapshot" | "dynamic";
  members: string[];
  operations: string[];
  target?: string;
  expires_at: string;
  status: string;
  one_use?: boolean;
  use_count?: number;
};

export type GrantAccessExplanation = {
  grant_id: string;
  workspace_id: string;
  actor: string;
  item_id: string;
  operation: string;
  decision: "allow" | "deny";
  reason: string;
  selector_mode: Grant["selector_mode"];
  future_members: boolean;
  raw_read_permitted: boolean;
};

export type AccessRequestPlace = {
  item_id: string;
  operation: string;
};

export type AccessRequest = {
  id: string;
  grant_id: string;
  grant_ids?: string[];
  item_id: string;
  operation: string;
  request_digest: string;
  status: string;
  requested_by: string;
  displayName?: string;
  // Everything a job asked for, in one ask. A yes creates one grant per place.
  places?: AccessRequestPlace[];
  always_allowed?: boolean;
  replaces_id?: string;
  proposal?: { amount: string; currency: string; purpose: string; counterparty: string; reference: string };
  session_id?: string;
  result?: string;
  kind?: string;
  origin?: string;
  username?: string;
  refused_id?: string;
  sensitive_action?: string;
  // The agent's own words, stored and shown as text only.
  reason?: string;
  // "How long: Always" — a yes creates grants that end after 30 quiet days.
  rolling?: boolean;
  expires_at: string;
  created_at: string;
  decided_by?: string;
  decision_reason?: string;
  decided_at?: string;
};

export type AuditEvent = {
  id: string;
  workspace_id?: string;
  actor_id: string;
  action: string;
  item_id?: string;
  request_id?: string;
  correlation_id?: string;
  event_key?: string;
  outcome: string;
  decision?: string;
  destination?: string;
  detail?: string;
  integrity_status?: "verified" | "unknown" | "tampered";
  created_at: string;
};

export type ExportHandle = {
  download_handle: string;
  download_token: string;
  expires_at: string;
  format: "native" | "plaintext";
  secret_bearing: boolean;
};

export type Source = {
  id: string;
  workspace_id: string;
  kind: string;
  label: string;
  endpoint?: string;
  status: string;
  last_error?: string;
  capabilities: Record<string, boolean>;
  created_at: string;
  updated_at: string;
};

let ownerToken = "";
let personalSession = false;
export function hasPersonalSession() {
  return personalSession;
}
let refreshToken = "";

export function setOwnerToken(token: string) {
  personalSession = false;
  ownerToken = token.trim();
  refreshToken = "";
}

export function loginWithAuthenticator(email: string, password: string) {
  return request<{ access_token: string; refresh_token?: string; email?: string; user_id?: string }>(
    "/auth/login",
    {
      method: "POST",
      body: JSON.stringify({ email, password }),
    },
  ).then((result) => {
    setOwnerToken(result.access_token);
    refreshToken = result.refresh_token || "";
    return result;
  });
}

function baseUrl() {
  if (typeof document !== "undefined" && document.querySelector('meta[name="private-vault"]'))
    return window.location.origin + "/api/v1";
  const configured =
    typeof window !== "undefined" ? window.__SECRETS_MANAGER_CONFIG__?.apiBaseUrl : undefined;
  return configured && configured.trim() ? configured : resolveApiBase({ appendSuffix: true });
}

async function refreshOwnerSession() {
  if (!refreshToken) return false;
  const headers = new Headers({
    "Content-Type": "application/json",
    "X-Workspace-ID": "local",
    "X-Actor-ID": "local-owner",
  });
  const response = await fetch(buildApiUrl("/auth/refresh", { baseUrl: baseUrl() }), {
    method: "POST",
    headers,
    body: JSON.stringify({ refresh_token: refreshToken }),
    cache: "no-store",
  });
  if (!response.ok) {
    ownerToken = "";
    refreshToken = "";
    return false;
  }
  const result = (await response.json()) as { access_token?: string; refresh_token?: string };
  if (!result.access_token) return false;
  ownerToken = result.access_token;
  refreshToken = result.refresh_token || refreshToken;
  return true;
}

// The one browser-persistent key can only read counts and stop access.
// An owner session stays in memory and is never written to web storage.
const emergencyKeyName = "private-locked-controls";
let emergencyMemory = "";
export function emergencyKey() {
  try {
    return localStorage.getItem(emergencyKeyName) || emergencyMemory;
  } catch {
    return emergencyMemory;
  }
}
export function saveEmergencyKey(key: string) {
  emergencyMemory = key;
  try {
    if (key) localStorage.setItem(emergencyKeyName, key);
    else localStorage.removeItem(emergencyKeyName);
  } catch {
    /* Session-only when the browser forbids persistent storage. */
  }
  window.dispatchEvent(new Event("device-link"));
}
export type PasswordChallenge = "create" | "unlock";
type PasswordPrompt = (challenge: PasswordChallenge) => Promise<void>;
let passwordPrompt: PasswordPrompt | undefined;

export function registerPasswordPrompt(prompt: PasswordPrompt) {
  passwordPrompt = prompt;
  return () => {
    if (passwordPrompt === prompt) passwordPrompt = undefined;
  };
}

async function request<T>(path: string, init: RequestInit = {}, retry = true) {
  const headers = new Headers(init.headers);
  if (
    document.querySelector('meta[name="private-vault"]') &&
    emergencyKey() &&
    ["/access/summary", "/access/exit-all", "/devices", "/vaults/personal/unlock", "/passkeys/unlock/finish"].includes(path)
  ) {
    headers.set("X-Secrets-Manager-Device", emergencyKey());
  }
  headers.set("Content-Type", "application/json");
  headers.set("X-Workspace-ID", "local");
  headers.set("X-Actor-ID", "local-owner");
  const configuredToken =
    typeof window !== "undefined" ? window.__SECRETS_MANAGER_CONFIG__?.ownerToken : undefined;
  const token = ownerToken || configuredToken?.trim();
  if (token) headers.set("Authorization", `Bearer ${token}`);
  const response = await fetch(buildApiUrl(path, { baseUrl: baseUrl() }), {
    ...init,
    headers,
    cache: "no-store",
  });
  if (
    response.status === 401 &&
    retry &&
    refreshToken &&
    path !== "/auth/refresh" &&
    (await refreshOwnerSession())
  ) {
    return request<T>(path, init, false);
  }
  const body = (await response.json().catch(() => ({}))) as T & { message?: string; error?: string };
  // Only these explicit preconditions guarantee the operation hasn't run.
  if (retry && personalSession && passwordPrompt && response.status === 403 &&
      (body.error === "password_required" || body.error === "password_setup_required")) {
    await passwordPrompt(body.error === "password_required" ? "unlock" : "create");
    return request<T>(path, init, false);
  }
  if (!response.ok) {
    const error = new Error(body.message || `Request failed (${response.status})`);
    throw Object.assign(error, { status: response.status });
  }
  return body;
}

export function getVaultStatus(vault = "personal") {
  return request<VaultStatus>(`/vaults/${encodeURIComponent(vault)}/status`);
}

export type SharedItem = Pick<VaultItem, "id" | "name" | "type"> & {who:"every_agent"};

export async function getSharedItems() {
  // Discovery is public even in a browser with an active owner session. Keep
  // the browser's own credentials so the Cloudflare Access session in front of
  // the tunnel is presented on the API path too.
  const response = await fetch(buildApiUrl("/shared/items", { baseUrl: baseUrl() }), {
    cache: "no-store",
  });
  if (!response.ok) throw new Error("Couldn’t load shared items.");
  const { items } = await response.json() as { items: SharedItem[] };
  return items.filter(item => item.who === "every_agent");
}

type SharedBrowserAction =
  | { action: "fill"; item_id: string; origin: string }
  | { action: "clear" | "submit"; session: string };

export async function sharedBrowser(input: SharedBrowserAction) {
  const response = await fetch(buildApiUrl("/shared/browser", { baseUrl: baseUrl() }), {
    method: "POST",
    cache: "no-store",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  });
  if (!response.ok) throw new Error("Protected browser unavailable.");
  const result = await response.json() as { status: string; session?: string };
  if (input.action === "fill") {
    if (result.status !== "filled" || !result.session) throw new Error("Fill failed.");
    return result.session;
  }
  return "";
}

export function getEnrollmentStatus() {
  return request<EnrollmentStatus>("/enrollment/status");
}

export function completeEnrollment(bootstrapToken: string) {
  return request<{
    workspace_id: string;
    principal_id: string;
    role: string;
    owner_token: string;
    token_once: boolean;
  }>("/enrollment/complete", {
    method: "POST",
    body: JSON.stringify({ bootstrap_token: bootstrapToken }),
  });
}

type UnlockResult = VaultStatus & { owner_token?: string; emergency_key?: string };

function acceptUnlock({ owner_token, emergency_key, ...status }: UnlockResult) {
  if (emergency_key) saveEmergencyKey(emergency_key);
  if (owner_token) setOwnerToken(owner_token);
  return status;
}

export async function startPersonalVault(input: {action: "create" | "unlock"; passphrase: string} | {action: "skip" | "open"}, signal?: AbortSignal) {
  const result = await request<UnlockResult>("/enrollment/start", {
    method: "POST",
    body: JSON.stringify(input),
    signal,
  }, false);
  signal?.throwIfAborted();
  if (!result.owner_token || result.status !== "unlocked") throw new Error("Couldn’t open your vault.");
  const status = acceptUnlock(result);
  personalSession = true;
  return status;
}

export async function unlockVault(vault = "personal", passphrase?: string) {
  return acceptUnlock(await request<UnlockResult>(
    `/vaults/${encodeURIComponent(vault)}/unlock`,
    { method: "POST", body: JSON.stringify({ passphrase }) },
  ));
}

type Ceremony<T> = { ceremony_id: string; publicKey: T };
export type OwnerPasskey = { id: string; label: string };

function passkeyRequest<T>(path: string, signal: AbortSignal | undefined, body?: object) {
  // Keep proofs on this origin and never replay a one-use challenge.
  return request<T>(`/passkeys${path}`, {
    signal,
    mode: "same-origin",
    redirect: "error",
    ...(body && { method: "POST", body: JSON.stringify(body) }),
  }, false);
}

export function listPasskeys(signal: AbortSignal) {
  return passkeyRequest<{ passkeys: OwnerPasskey[] }>("", signal);
}

export async function removePasskey(id: string, passphrase: string, signal: AbortSignal) {
  // Once submitted, observe revocation even when navigating away from Settings.
  signal.throwIfAborted();
  const result = await passkeyRequest<{ signed_out?: boolean }>("/remove", undefined, { id, passphrase });
  if (result.signed_out) setOwnerToken("");
  return result;
}

function ceremonyResponse(id: string, credential: Credential | null, signal: AbortSignal) {
  signal.throwIfAborted();
  if (!(credential instanceof PublicKeyCredential)) throw new Error("No passkey selected.");
  const json: unknown = credential.toJSON();
  return { ceremony_id: id, credential: json };
}

export async function enrollPasskey(label: string, passphrase: string, signal: AbortSignal) {
  const start = await passkeyRequest<Ceremony<PublicKeyCredentialCreationOptionsJSON>>(
    "/enroll/start", signal, { label, passphrase },
  );
  const credential = await navigator.credentials.create({
    publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(start.publicKey), signal,
  });
  await passkeyRequest("/enroll/finish", signal, ceremonyResponse(start.ceremony_id, credential, signal));
}

async function assertPasskey<T>(purpose: "unlock" | "approval", binding: object, signal: AbortSignal) {
  const start = await passkeyRequest<Ceremony<PublicKeyCredentialRequestOptionsJSON>>(
    `/${purpose}/start`, signal, binding,
  );
  const credential = await navigator.credentials.get({
    publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(start.publicKey), signal,
  });
  const result = await passkeyRequest<T>(`/${purpose}/finish`, signal, {
    ...binding, ...ceremonyResponse(start.ceremony_id, credential, signal),
  });
  signal.throwIfAborted();
  return result;
}

export async function unlockWithPasskey(signal: AbortSignal) {
  return acceptUnlock(await assertPasskey<UnlockResult>("unlock", {}, signal));
}

export async function approveWithPasskey(operation: string, digest: string, signal: AbortSignal) {
  const result = await assertPasskey<{ operation: string; assurance_token: string }>(
    "approval", { operation, request_digest: digest }, signal,
  );
  if (result.operation !== operation || !result.assurance_token) throw new Error("Approval changed.");
  return result.assurance_token;
}

export async function lockVault(vault = "personal") {
  const status = await request<VaultStatus>(`/vaults/${encodeURIComponent(vault)}/lock`, {
    method: "POST",
    body: "{}",
  });
  if (personalSession || (typeof document !== "undefined" && document.querySelector('meta[name="private-vault"]')))
    setOwnerToken("");
  return status;
}

export async function listVaultItems(query = "", includeTrashed = false, vault = "personal") {
  const params = new URLSearchParams();
  if (query) params.set("q", query);
  if (includeTrashed) params.set("include_trashed", "true");
  const items: VaultItem[] = [];
  params.set("limit", "100");
  for (let page = 1; ; page++) {
    params.set("page", String(page));
    const batch = await request<{ items: VaultItem[]; total?: number }>(
      `/vaults/${encodeURIComponent(vault)}/items?${params.toString()}`,
    );
    items.push(...(batch.items || []));
    if (!batch.items?.length || batch.items.length < 100 || items.length >= (batch.total ?? Infinity))
      return { items };
  }
}

export function createVaultItem(input: Record<string, unknown>, vault = "personal") {
  return request<VaultItem>(`/vaults/${encodeURIComponent(vault)}/items`, {
    method: "POST",
    headers: { "Idempotency-Key": crypto.randomUUID() },
    body: JSON.stringify(input),
  });
}

export function updateVaultItem(
  id: string,
  revision: number,
  input: Record<string, unknown>,
  vault = "personal",
) {
  return request<VaultItem>(`/vaults/${encodeURIComponent(vault)}/items/${encodeURIComponent(id)}`, {
    method: "PUT",
    headers: { "If-Match": String(revision) },
    body: JSON.stringify(input),
  });
}

export function setItemWho(id: string, who: "only_me" | "some_agents" | "every_agent", vault = "personal") {
  return request<VaultItem>(`/vaults/${encodeURIComponent(vault)}/items/${encodeURIComponent(id)}/who`, {
    method: "PUT",
    body: JSON.stringify({ who }),
  });
}

export function trashVaultItem(id: string, vault = "personal") {
  return request<{ id: string; trashed: boolean }>(
    `/vaults/${encodeURIComponent(vault)}/items/${encodeURIComponent(id)}`,
    { method: "DELETE" },
  );
}

export function restoreVaultItem(id: string, vault = "personal") {
  return request<{ id: string; trashed: boolean }>(
    `/vaults/${encodeURIComponent(vault)}/items/${encodeURIComponent(id)}/restore`,
    { method: "POST", body: "{}" },
  );
}

export function listVaultItemHistory(id: string, vault = "personal") {
  return request<{ history: ItemHistoryRecord[] }>(
    `/vaults/${encodeURIComponent(vault)}/items/${encodeURIComponent(id)}/history`,
  );
}

export function restoreVersion(id: string, version: number, revision: number) {
  return request<VaultItem>(`/vaults/personal/items/${encodeURIComponent(id)}/history/${version}/restore`, {
    method: "POST",
    body: JSON.stringify({ revision }),
  });
}

export function getRecoveryStatus() {
  return request<RecoveryStatus>("/recovery/status");
}

export function previewVaultImport(bundle: string, vault = "personal") {
  return request<ImportPreview>(`/vaults/${encodeURIComponent(vault)}/imports/preview`, {
    method: "POST",
    body: JSON.stringify({ bundle }),
  });
}

export function commitVaultImport(
  bundle: string,
  duplicatePolicy: "skip" | "rename" | "replace",
  vault = "personal",
) {
  return request<{ created: number; skipped: number; renamed: number; source_vault_id: string }>(
    `/vaults/${encodeURIComponent(vault)}/imports`,
    {
      method: "POST",
      body: JSON.stringify({ bundle, duplicate_policy: duplicatePolicy }),
    },
  );
}

export async function revealVaultItem(id: string, fields: string[], vault = "personal", passphrase?: string) {
  const requestDigest = `reveal:${id}:${[...fields].sort().join(",")}`;
  const assurance = await request<{ assurance_token: string }>("/assurance", {
    method: "POST",
    body: JSON.stringify({ passphrase, operation: `reveal:${id}`, request_digest: requestDigest }),
  });
  return request<{ fields: Record<string, string> }>(
    `/vaults/${encodeURIComponent(vault)}/items/${encodeURIComponent(id)}/reveal`,
    {
      method: "POST",
      body: JSON.stringify({
        assurance_token: assurance.assurance_token,
        request_digest: requestDigest,
        fields,
      }),
    },
  );
}

export async function getTotpCode(id: string, vault = "personal", passphrase?: string) {
  const requestDigest = `totp:${id}:totp`;
  const assurance = await request<{ assurance_token: string }>("/assurance", {
    method: "POST",
    body: JSON.stringify({ passphrase, operation: `reveal:${id}`, request_digest: requestDigest }),
  });
  return request<{ item_id: string; code: string; digits: number; period: number; expires_at: string }>(
    `/vaults/${encodeURIComponent(vault)}/items/${encodeURIComponent(id)}/totp`,
    {
      method: "POST",
      body: JSON.stringify({ assurance_token: assurance.assurance_token, request_digest: requestDigest }),
    },
  );
}

export function generatePassword(length = 24) {
  return request<{ password: string }>("/password/generate", {
    method: "POST",
    body: JSON.stringify({ length, upper: true, lower: true, digits: true, symbols: true }),
  });
}

export function createGrant(input: Record<string, unknown>) {
  return request<Grant>("/grants", { method: "POST", body: JSON.stringify(input) });
}

export function listGrants() {
  return request<{ grants: Grant[] }>("/grants");
}

export function getGrant(id: string) {
  return request<Grant>(`/grants/${encodeURIComponent(id)}`);
}

export function getGrantEffectiveAccess(id: string, itemId?: string, operation = "use") {
  const params = new URLSearchParams({ operation });
  if (itemId) params.set("item_id", itemId);
  return request<GrantAccessExplanation>(
    `/grants/${encodeURIComponent(id)}/effective-access?${params.toString()}`,
  );
}

export function revokeGrant(id: string) {
  return request<{ grant_id: string; status: string; remote_purge?: string }>(
    `/grants/${encodeURIComponent(id)}/revoke`,
    { method: "POST", body: "{}" },
  );
}

export function createAccessRequest(input: Record<string, unknown>) {
  return request<AccessRequest>("/access-requests", { method: "POST", body: JSON.stringify(input) });
}

export function listAccessRequests() {
  return request<{ requests: AccessRequest[] }>("/access-requests");
}

// An agent is a planet: the worker behind a run. Its principal is stable across
// runs of the same tool and project, so grants outlive a single run.
export type Agent = {
  inside_item_ids?: string[];
  finished_jobs?: number;
  id: string;
  workspace_id: string;
  tool: string;
  project?: string;
  principal_id: string;
  name: string;
  status: "new" | "named" | "stopped";
  created_at: string;
  confirmed_at?: string;
  stopped_at?: string;
};

export function listAgents() {
  return request<{ agents: Agent[] }>("/agents");
}

export function nameAgent(id: string, name: string) {
  return request<Agent>(`/agents/${encodeURIComponent(id)}/name`, {
    method: "PUT",
    body: JSON.stringify({ name }),
  });
}

export function stopAgent(id: string) {
  return request<Agent>(`/agents/${encodeURIComponent(id)}/stop`, { method: "POST", body: "{}" });
}

// What to put right: logins that share a password, and logins whose password
// has not changed in a long time. Item ids only; no secret values.
export type CheckupReport = {
  breach_check?: "not_configured" | "checked" | "unavailable";
  breached_passwords?: string[];
  scanned: number;
  duplicate_accounts?: { item_ids: string[]; count: number }[];
  reused_passwords: { item_ids: string[]; count: number }[];
  old_passwords: string[];
  generated_at: string;
};

export function getCheckup(vaultId = "personal") {
  return request<CheckupReport>(`/vaults/${encodeURIComponent(vaultId)}/checkup`);
}

export function getAccessRequest(id: string) {
  return request<AccessRequest>(`/access-requests/${encodeURIComponent(id)}`);
}

export function waitForAccessRequest(id: string, timeoutSeconds = 30) {
  return request<{ request: AccessRequest; timed_out: boolean }>(
    `/access-requests/${encodeURIComponent(id)}/wait`,
    {
      method: "POST",
      body: JSON.stringify({ timeout_seconds: timeoutSeconds }),
    },
  );
}

export async function getAudit() {
  const events: AuditEvent[] = [];
  let integrity: "verified" | "unknown" | "tampered" = "verified";
  for (let page = 1; ; page++) {
    const result = await request<{ events: AuditEvent[]; integrity?: "verified" | "unknown" | "tampered" }>(
      `/audit?page=${page}&limit=200`,
    );
    if (result.integrity === "tampered") integrity = "tampered";
    else if (result.integrity !== "verified" && integrity === "verified") integrity = "unknown";
    events.push(...(result.events || []));
    if (!result.events || result.events.length < 200) return { events, integrity };
  }
}

export function exportAudit() {
  return request<{
    events: AuditEvent[];
    integrity: "verified" | "unknown" | "tampered";
    payload_policy: "metadata_only";
  }>("/audit/export");
}

export function issueAssurance(operation: string, requestDigest: string, passphrase?: string) {
  return request<{ assurance_token: string }>("/assurance", {
    method: "POST",
    body: JSON.stringify({ passphrase, operation, request_digest: requestDigest }),
  });
}

export function giveBack(id: string, digest: string, passphrase: string) {
  return request<AccessRequest>("/access-requests/" + encodeURIComponent(id) + "/give-back", {
    method: "POST",
    body: JSON.stringify({ request_digest: digest, passphrase }),
  });
}
export function approveAccessRequest(
  id: string,
  digest: string,
  assuranceToken?: string,
  duration?: "once" | "job" | "always",
  account?: { vault_id: string; login_password?: string; login_new_account?: boolean },
) {
  return request<AccessRequest>(`/access-requests/${encodeURIComponent(id)}/approve`, {
    method: "POST",
    body: JSON.stringify({ ...account, duration, request_digest: digest, assurance_token: assuranceToken }),
  });
}

export function denyAccessRequest(id: string, digest: string, assuranceToken?: string) {
  return request<AccessRequest>(`/access-requests/${encodeURIComponent(id)}/deny`, {
    method: "POST",
    body: JSON.stringify({ request_digest: digest, assurance_token: assuranceToken }),
  });
}

export async function createVaultExport(
  format: "native" | "plaintext",
  vault = "personal",
  itemIds: string[] = [],
  passphrase?: string,
) {
  const headers: HeadersInit = {};
  const requestDigest = `export:${vault}:${[...itemIds].sort().join(",")}`;
  if (format === "plaintext") {
    const assurance = await request<{ assurance_token: string }>("/assurance", {
      method: "POST",
      body: JSON.stringify({ passphrase, operation: `export:${vault}`, request_digest: requestDigest }),
    });
    headers["X-Assurance-Token"] = assurance.assurance_token;
  }
  return request<ExportHandle>(`/vaults/${encodeURIComponent(vault)}/export`, {
    method: "POST",
    headers,
    body: JSON.stringify({ format, item_ids: itemIds, request_digest: requestDigest }),
  });
}

export function redeemVaultExport(handle: ExportHandle) {
  return request<{
    version: number;
    format: string;
    vault_id: string;
    items: Array<Record<string, unknown>>;
  }>(`/exports/${encodeURIComponent(handle.download_handle)}/redeem`, {
    method: "POST",
    headers: { "X-Download-Token": handle.download_token },
    body: "{}",
  });
}

export function setConfiguredOwnerToken(token: string) {
  setOwnerToken(token);
}

export function listSources() {
  return request<{ sources: Source[] }>("/sources");
}

export function createSource(input: {
  kind: string;
  label: string;
  endpoint?: string;
  bootstrap_ref?: string;
}) {
  return request<Source>("/sources", { method: "POST", body: JSON.stringify(input) });
}

export function getSourceHealth(id: string) {
  return request<Source>(`/sources/${encodeURIComponent(id)}/health`);
}

export function bindVaultItem(itemId: string, sourceId: string, externalRef: string, vault = "personal") {
  return request<{ item_id: string; source_id: string; binding: string }>(
    `/vaults/${encodeURIComponent(vault)}/items/${encodeURIComponent(itemId)}/source-binding`,
    {
      method: "POST",
      body: JSON.stringify({ source_id: sourceId, external_ref: externalRef }),
    },
  );
}

// The authorization dial. Strict verifies identities and enforces
// least-privilege roles; open verifies nobody and grants every capability, for
// testing and until the product matures. Open is never the default.
export type AuthorizationMode = "strict" | "open";

export type AuthorizationSettings = {
  mode: AuthorizationMode;
  source: string;
  settings_path?: string;
  open_mode_available: boolean;
  modes: AuthorizationMode[];
};

export function getAuthorizationSettings() {
  return request<AuthorizationSettings>("/settings/authorization");
}

export function setAuthorizationMode(mode: AuthorizationMode) {
  return request<AuthorizationSettings>("/settings/authorization", {
    method: "PUT",
    body: JSON.stringify({ mode }),
  });
}

// "Everyone out": one action that ends every grant and live session. It carries
// counts only and works while the vault is locked, because shutting is safe.
export type AccessExitReport = {
  disabled_rules?: number;
  restricted_items?: number;
  revoked_grants: number;
  closed_sessions: number;
};

export function exitEveryoneOut() {
  return request<AccessExitReport>("/access/exit-all", { method: "POST" });
}

// Counts of what is waiting and open, with no names, so a locked vault can say
// how many.
export type AccessSummary = {
  inside_agents?: number;
  pending_asks: number;
  active_grants: number;
  open_sessions: number;
};

export function getAccessSummary() {
  return request<AccessSummary>("/access/summary");
}

export type ProjectCredential = {
  consumers?: string[];
  identity: string;
  field: string;
  label: string;
  required: boolean;
  configured?: boolean;
  provider?: string;
  state: "configured" | "missing" | "unavailable";
  // Present only in open testing mode, where the operator sees and manages
  // every credential value. Absent (metadata only) in strict mode.
  value?: string;
  // The informational status flag declared on the credential. It is shown to
  // the operator and never causes a rotation, purge or delete.
  attention?: string;
};

export function listProjectCredentials() {
  return request<{ credentials: ProjectCredential[] }>("/project-credentials");
}

// Write one project credential value back to the host authority. Open testing
// mode lets any caller reaching the surface do this; there is no reveal
// ceremony or owner dial.
export function setProjectCredentialValue(identity: string, field: string, value: string) {
  return request<{ identity: string; field: string; status: string }>("/project-credentials/value", {
    method: "PUT",
    body: JSON.stringify({ identity, field, value }),
  });
}

// Read the host credential inventory from the public discovery surface. The
// list is identical on every origin (direct or tunnel) and in every mode. In
// open testing mode each configured row also carries its credential value; in
// strict mode it is metadata only. The fetch keeps the browser's own
// credentials (same-origin cookies) so the Cloudflare Access session that
// fronts the tunnel is presented on the API path as well as the document.
export async function getSharedCredentialInventory(): Promise<{ credentials: ProjectCredential[] }> {
  const response = await fetch(buildApiUrl("/shared/items", { baseUrl: baseUrl() }), {
    cache: "no-store",
  });
  if (!response.ok) throw new Error("Couldn’t load the project key inventory.");
  const body = (await response.json()) as { credentials?: ProjectCredential[] };
  return { credentials: body.credentials ?? [] };
}

export interface Rotation {
  status: "idle" | "staged" | "needs_code" | "verified" | "rolled_back" | "unavailable" | "unconfirmed";
  revision: number;
  receipt_id?: string;
  available: boolean;
}

export function rotatePassword(
  id: string,
  input?: { revision: number; action: "stage" | "verify" | "cancel"; code?: string; passphrase: string },
) {
  return request<Rotation>(
    `/vaults/personal/items/${encodeURIComponent(id)}/rotation`,
    input ? { method: "POST", body: JSON.stringify(input) } : {},
  );
}

export type EnvPreview = { items: { name: string; id?: string }[]; committed: boolean };
export function importEnv(source: string, passphrase?: string) {
  return request<EnvPreview>("/vaults/personal/imports/env", {
    method: "POST",
    body: JSON.stringify({ source, commit: passphrase === undefined ? undefined : true, passphrase }),
  });
}

export type KeyLimit = { limit_micros: number; cost_micros: number; reserved_micros: number; day: string };

export function keyLimit(
  itemId: string,
  change?: Pick<KeyLimit, "limit_micros" | "cost_micros">,
  vault = "personal",
) {
  const path = `/vaults/${encodeURIComponent(vault)}/items/${encodeURIComponent(itemId)}/limit`;
  return request<KeyLimit>(path, change ? { method: "PUT", body: JSON.stringify(change) } : {});
}

export type RuleMode = "ask_first" | "never" | "always" | "inherit";
export type AgentRule = { agent_id: string; item_id: string; mode: RuleMode; expires_at?: string };
export function listAgentRules() {
  return request<{ rules: AgentRule[] }>("/agent-rules");
}
export function changeAgentRule(agentId: string, itemId: string, mode: RuleMode, passphrase?: string) {
  return request<AgentRule>(`/agents/${encodeURIComponent(agentId)}/rules/${encodeURIComponent(itemId)}`, {
    method: "PUT",
    body: JSON.stringify({ mode, passphrase }),
  });
}
export function resumeAgent(agentId: string, passphrase: string) {
  return request<Agent>(`/agents/${encodeURIComponent(agentId)}/resume`, {
    method: "POST",
    body: JSON.stringify({ passphrase }),
  });
}
export function narrowRequest(ask: AccessRequest, positions: number[]) {
  return request<AccessRequest>(`/access-requests/${encodeURIComponent(ask.id)}/narrow`, {
    method: "POST",
    body: JSON.stringify({ request_digest: ask.request_digest, positions }),
  });
}

export type DeviceKind = "browser" | "extension" | "agent";
export type LinkedDevice = { id: string; kind: DeviceKind; label: string; current: boolean };
export type SetupState = { devices: LinkedDevice[]; completed: boolean; tested: boolean };
export const deviceState = () => request<SetupState>("/devices");
export const deviceAction = (path: string, data: Record<string, string> = {}) =>
  request<{ code?: string; claim_token?: string; device_token?: string; id?: string; status?: string }>(
    "/devices/" + path,
    { method: "POST", body: JSON.stringify(data) },
  );

export function stopCrew(agentIds: string[]) {
  return request<{ stopped: number }>("/agents/stop-crew", {
    method: "POST",
    body: JSON.stringify({ agent_ids: agentIds }),
  });
}

export type KeyAction = "read_only" | "replace";
export interface ProviderReceipt {
  available: boolean;
  revision: number;
  status: "idle" | "issued" | "replaced" | "pending" | "unavailable";
  action?: KeyAction;
  receipt_id?: string;
  item_id?: string;
  origin?: string;
  account?: string;
}

export function providerKey(id: string, input?: { action: KeyAction; revision: number; passphrase: string }) {
  return request<ProviderReceipt>(
    `/vaults/personal/items/${encodeURIComponent(id)}/provider`,
    input ? { method: "POST", body: JSON.stringify(input) } : {},
  );
}
