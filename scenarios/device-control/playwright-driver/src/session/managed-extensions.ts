import { isProtectedSession } from './protected-purpose';
import { isWorkspaceTarget } from './workspace-scope';
import { createHash, createPublicKey } from 'node:crypto';
import { realpath, readFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { basename, isAbsolute, join, relative, resolve, sep } from 'node:path';
import type { SessionState } from '../types/session';

const stagingRoot = resolve(tmpdir(), 'vrooli-bas-managed-extensions');

export interface ManagedExtensionArtifact {
  extension_id: string;
  artifact_ref: string;
  artifact_sha256: string;
  manifest_sha256: string;
  version: string;
  permissions: string[];
  host_permissions: string[];
  permission_probe?: 'chrome.permissions.getAll.v1';
}

export interface ManagedExtensionInventoryArtifact {
  directory_path: string;
  artifact: ManagedExtensionArtifact;
}

export interface ManagedExtensionInventoryEntry {
  id: string;
  name: string;
  version: string;
  enabled: boolean;
  path: string;
  /** Present only when a driver owner has an explicit effective-grant source. */
  permissions?: string[];
  /** Present only when a driver owner has an explicit effective-grant source. */
  host_permissions?: string[];
  permission_evidence?:
    | { status: 'unavailable'; source: 'chromium.Extensions.getExtensions'; scope: 'unavailable'; per_tab_site_access: 'not_measured' }
    | { status: 'effective'; source: 'chrome.permissions.getAll.v1'; scope: 'grant_set_only'; per_tab_site_access: 'not_measured'; observed_at: string };
}

interface ExtensionManifest {
  manifest_version: number;
  name: string;
  version: string;
  key: string;
  permissions?: string[];
  optional_permissions?: string[];
  host_permissions?: string[];
  optional_host_permissions?: string[];
}

interface ExtensionCDPSession {
  // Extensions.* is experimental and not in every pinned Playwright protocol
  // schema; keep that boundary explicit while using the session owner's CDP.
  send<T = Record<string, unknown>>(method: string, params?: Record<string, unknown>): Promise<T>;
  detach(): Promise<void>;
  on?(event: string, listener: (payload: unknown) => void): void;
  off?(event: string, listener: (payload: unknown) => void): void;
}

interface BrowserWithCDP {
  newBrowserCDPSession(): Promise<ExtensionCDPSession>;
}

interface CDPExtensionInfo {
  id: string;
  name: string;
  version: string;
  path: string;
  enabled: boolean;
  // Chromium Extensions.getExtensions currently omits these. Preserve them if
  // a future owner API supplies live grants; never synthesize them from manifest.
  permissions?: string[];
  host_permissions?: string[];
}

function uniqueSorted(values: unknown): string[] {
  if (!Array.isArray(values) || !values.every((value) => typeof value === 'string')) {
    throw new Error('extension manifest permission list is invalid');
  }
  return [...new Set(values.map((value) => value.trim()).filter(Boolean))].sort();
}

function chromeExtensionId(encodedKey: string): string {
  const der = Buffer.from(encodedKey, 'base64');
  if (der.length === 0 || der.toString('base64') !== encodedKey) {
    throw new Error('extension manifest key is not canonical base64');
  }
  const publicKey = createPublicKey({ key: der, format: 'der', type: 'spki' });
  if (publicKey.asymmetricKeyType !== 'rsa') throw new Error('extension manifest key must be RSA');
  const digest = createHash('sha256').update(der).digest();
  const alphabet = 'abcdefghijklmnop';
  let result = '';
  for (const byte of digest.subarray(0, 16)) {
    result += alphabet.charAt(byte >> 4) + alphabet.charAt(byte & 0x0f);
  }
  return result;
}

async function verifyStagedManifest(
  directory: string,
  artifact: ManagedExtensionArtifact
): Promise<ExtensionManifest> {
  if (!isAbsolute(directory)) throw new Error('extension staging directory must be absolute');
  const resolved = await realpath(directory);
  if (resolved !== resolve(directory)) throw new Error('extension staging directory must not contain symlinked path components');
  const relativeToRoot = relative(stagingRoot, resolved);
  if (!relativeToRoot || relativeToRoot.startsWith(`..${sep}`) || relativeToRoot === '..' || isAbsolute(relativeToRoot)) {
    throw new Error('extension staging directory is outside the BAS managed extension store');
  }
  if (!basename(relativeToRoot.split(sep)[0] ?? '').match(/^[a-f0-9]{64}$/)) {
    throw new Error('extension staging directory does not use a digest-scoped owner directory');
  }
  if (relativeToRoot.split(sep)[0] !== artifact.artifact_sha256) {
    throw new Error('extension staging directory does not match the verified artifact digest');
  }
  const manifestBytes = await readFile(join(resolved, 'manifest.json'));
  const digest = createHash('sha256').update(manifestBytes).digest('hex');
  if (digest !== artifact.manifest_sha256) throw new Error('staged extension manifest digest mismatch');
  const manifest = JSON.parse(manifestBytes.toString('utf8')) as ExtensionManifest;
  if (
    manifest.manifest_version !== 3 ||
    typeof manifest.name !== 'string' ||
    typeof manifest.version !== 'string' ||
    typeof manifest.key !== 'string' ||
    manifest.version !== artifact.version ||
    chromeExtensionId(manifest.key) !== artifact.extension_id
  ) {
    throw new Error('staged extension manifest does not match the verified artifact identity');
  }
  const permissions = uniqueSorted([
    ...uniqueSorted(manifest.permissions ?? []),
    ...uniqueSorted(manifest.optional_permissions ?? []),
  ]);
  const hostPermissions = uniqueSorted([
    ...uniqueSorted(manifest.host_permissions ?? []),
    ...uniqueSorted(manifest.optional_host_permissions ?? []),
  ]);
  if (
    JSON.stringify(permissions) !== JSON.stringify([...artifact.permissions].sort()) ||
    JSON.stringify(hostPermissions) !== JSON.stringify([...artifact.host_permissions].sort())
  ) {
    throw new Error('staged extension manifest permission set differs from its verified receipt');
  }
  return manifest;
}

function requireManagedExtensionSession(
  session: SessionState,
  capability: 'extension_install' | 'extension_load' | 'extension_access' = 'extension_install',
  approvalClass: 'install' | 'lifecycle' | 'read' = 'lifecycle'
): void {
  if (session.externalTarget || session.spec.app_target) {
    throw new Error('extensions are unsupported on externally controlled browser targets');
  }
  if (session.spec.permission_profile?.[capability] !== true) {
    throw new Error(`${capability} capability was not admitted for this BAS session`);
  }
  const approval = session.spec.permission_profile?.approval ?? 'none';
  if (approval === 'every_action' || (approval === 'safety_pass' && approvalClass === 'install')) {
    throw new Error('managed extension route requires an approval receipt that this driver route does not support');
  }
  if (session.phase !== 'ready' || session.instructionInFlight) {
    throw new Error('BAS session is busy and cannot perform an extension operation');
  }
}

function requireArtifactPermissions(session: SessionState, artifact: ManagedExtensionArtifact): void {
  const allowlist = session.spec.permission_profile?.extension_permissions;
  const approved = allowlist?.[artifact.extension_id];
  if (!approved) throw new Error('extension ID is not allowlisted by this BAS session');
  for (const permission of [...artifact.permissions, ...artifact.host_permissions]) {
    if (!approved.includes(permission)) {
      throw new Error(`extension permission is not admitted by this BAS session: ${permission}`);
    }
  }
}

async function openExtensionCDP(session: SessionState): Promise<ExtensionCDPSession> {
  const browser = session.browser as unknown as BrowserWithCDP;
  if (typeof browser.newBrowserCDPSession !== 'function') {
    throw new Error('browser-level CDP is unavailable for this BAS session');
  }
  return browser.newBrowserCDPSession();
}

async function getInstalledExtensions(cdp: ExtensionCDPSession): Promise<CDPExtensionInfo[]> {
  const response = await cdp.send<{ extensions?: CDPExtensionInfo[] }>('Extensions.getExtensions');
  if (!Array.isArray(response.extensions)) throw new Error('browser extension inventory is unavailable');
  return response.extensions;
}

interface PermissionReport {
  protocol: string;
  extension_id: string;
  version: string;
  permissions: string[];
  host_permissions: string[];
  observed_at: string;
  source: string;
}

async function evaluateExtensionTarget(cdp: ExtensionCDPSession, targetSessionId: string, expression: string): Promise<unknown> {
  const response = await targetCommand<{ result?: { value?: unknown } }>(cdp, targetSessionId, 'Runtime.evaluate', {
    expression, awaitPromise: true, returnByValue: true,
  });
  if (response.result?.value === undefined) throw new Error('Extension worker evaluation failed');
  return response.result.value;
}

function targetCommand<T>(cdp: ExtensionCDPSession, targetSessionId: string, method: string, params = {}): Promise<T> {
  return new Promise((resolve, reject) => {
    if (!cdp.on || !cdp.off) {
      reject(new Error('CDP event listeners are unavailable'));
      return;
    }
    const listener = (payload: unknown): void => {
      const event = payload as { sessionId?: string; message?: string };
      if (event?.sessionId !== targetSessionId || typeof event.message !== 'string') return;
      let message: { id?: number; result?: T & { exceptionDetails?: unknown }; error?: unknown };
      try {
        message = JSON.parse(event.message) as typeof message;
      } catch {
        return;
      }
      if (message.id !== 1) return;
      clearTimeout(timer);
      cdp.off?.('Target.receivedMessageFromTarget', listener);
      if (message.error || !message.result || message.result.exceptionDetails) {
        reject(new Error('Extension target command failed'));
        return;
      }
      resolve(message.result);
    };
    const timer = setTimeout(() => {
      cdp.off?.('Target.receivedMessageFromTarget', listener);
      reject(new Error('Extension target command timed out'));
    }, 5000);
    cdp.on('Target.receivedMessageFromTarget', listener);
    void cdp.send('Target.sendMessageToTarget', {
      sessionId: targetSessionId,
      message: JSON.stringify({ id: 1, method, params }),
    }).catch((error: unknown) => {
      clearTimeout(timer);
      cdp.off?.('Target.receivedMessageFromTarget', listener);
      reject(error);
    });
  });
}

type WorkerTarget = { targetId: string; type: string; url: string };

// Chrome may replace the initial worker while enabling incognito access.
// Wait for a stable target before attaching to the extension.
export async function waitForExtensionWorker(
  id: string,
  list: () => Promise<{ targetInfos?: WorkerTarget[] }>
): Promise<WorkerTarget | undefined> {
  let previous: WorkerTarget | undefined;
  for (let attempt = 0; attempt < 8; attempt++) {
    const targets = await list();
    const worker = targets.targetInfos?.find((target) =>
      target.type === 'service_worker' && target.url.startsWith(`chrome-extension://${id}/`));
    if (worker && previous?.targetId === worker.targetId) return worker;
    previous = worker;
    if (attempt < 7) await new Promise(resolve => setTimeout(resolve, 250));
  }
  return undefined;
}

async function readArtifactPermissionReport(
  session: SessionState,
  directory: string,
  artifact: ManagedExtensionArtifact
): Promise<{ permissions: string[]; host_permissions: string[]; observed_at: string } | undefined> {
  if (artifact.permission_probe !== 'chrome.permissions.getAll.v1') return undefined;
  const manifest = await verifyStagedManifest(directory, artifact);
  const profile = session.spec.permission_profile;
  if (!profile || !profile.extension_permissions?.[artifact.extension_id]) return undefined;
  const cdp = await openExtensionCDP(session);
  let targetSessionId = '';
  try {
    // Evaluate inside the extension's own service worker. Top-level navigation
    // to chrome-extension:// from an ordinary page is blocked by Chrome even
    // for an extension that ships a web-accessible report page.
    const worker = await waitForExtensionWorker(artifact.extension_id, () => cdp.send('Target.getTargets'));
    if (!worker) return undefined;
    const attached = await cdp.send<{ sessionId?: string }>('Target.attachToTarget', { targetId: worker.targetId, flatten: false });
    if (!attached.sessionId) return undefined;
    targetSessionId = attached.sessionId;
    const expression = `(async () => {
      const manifest = chrome.runtime.getManifest();
      const grants = await chrome.permissions.getAll();
      return {
        status: 'ready',
        text: JSON.stringify({
          protocol: 'vrooli.extension-permissions.v1',
          extension_id: chrome.runtime.id,
          version: manifest.version,
          permissions: grants.permissions || [],
          host_permissions: grants.origins || [],
          observed_at: new Date().toISOString(),
          source: 'chrome.permissions.getAll'
        })
      };
    })()`;
    const element = await evaluateExtensionTarget(cdp, targetSessionId, expression) as { status?: string; text?: string };
    if (!element || element.status !== 'ready' || typeof element.text !== 'string' || element.text.length === 0 || element.text.length > 16_384) return undefined;
    const report = JSON.parse(element.text) as Partial<PermissionReport>;
    if (
      report.protocol !== 'vrooli.extension-permissions.v1' ||
      report.extension_id !== artifact.extension_id ||
      report.version !== manifest.version ||
      report.source !== 'chrome.permissions.getAll' ||
      typeof report.observed_at !== 'string'
    ) return undefined;
    const observedAtMs = Date.parse(report.observed_at);
    const ageMs = Date.now() - observedAtMs;
    if (!Number.isFinite(observedAtMs) || ageMs < -5000 || ageMs > 60_000) return undefined;
    const permissions = uniqueSorted(report.permissions);
    const hostPermissions = uniqueSorted(report.host_permissions);
    const declaredPermissions = new Set(artifact.permissions);
    const declaredHosts = new Set(artifact.host_permissions);
    if (
      permissions.some((permission) => !declaredPermissions.has(permission)) ||
      hostPermissions.some((permission) => !declaredHosts.has(permission)) ||
      permissions.some((permission) => !profile.extension_permissions?.[artifact.extension_id]?.includes(permission)) ||
      hostPermissions.some((permission) => !profile.extension_permissions?.[artifact.extension_id]?.includes(permission))
    ) return undefined;
    return { permissions, host_permissions: hostPermissions, observed_at: new Date(observedAtMs).toISOString() };
  } catch {
    return undefined;
  } finally {
    if (targetSessionId) {
      await cdp.send('Target.detachFromTarget', { sessionId: targetSessionId }).catch(() => undefined);
    }
    await cdp.detach().catch(() => undefined);
  }
}

function requireExtensionAdmission(session: SessionState, artifact: ManagedExtensionArtifact, operation: 'install' | 'action'): void {
  if (session.spec.workspace_extensions) {
    if (!isWorkspaceTarget(session) || session.spec.permission_profile || session.spec.app_target ||
        session.externalTarget || session.spec.browser_backend !== 'managed' || session.phase !== 'ready' ||
        session.instructionInFlight || !artifact.artifact_sha256 ||
        session.spec.workspace_extensions[artifact.extension_id] !== artifact.artifact_sha256) {
      throw new Error('Extension is not pinned for this managed workspace');
    }
  } else {
    requireManagedExtensionSession(session, operation === 'install' ? 'extension_install' : 'extension_access', 'install');
    requireArtifactPermissions(session, artifact);
  }
}

export async function installManagedExtension(
  session: SessionState,
  directory: string,
  artifact: ManagedExtensionArtifact
): Promise<ManagedExtensionInventoryEntry> {
  requireExtensionAdmission(session, artifact, 'install');
  const manifest = await verifyStagedManifest(directory, artifact);
  const cdp = await openExtensionCDP(session);
  try {
    const result = await cdp.send<{ id?: string }>('Extensions.loadUnpacked', {
      path: resolve(directory),
      enableInIncognito: true,
    });
    if (result.id !== artifact.extension_id) throw new Error('browser installed an unexpected extension id');
    const installed = (await getInstalledExtensions(cdp)).find((extension) => extension.id === result.id);
    if (!installed?.enabled || installed.version !== artifact.version) {
      throw new Error('browser did not report the verified extension as enabled');
    }
    return { ...installed, path: resolve(directory), name: manifest.name };
  } finally {
    await cdp.detach().catch(() => undefined);
  }
}

export async function loadManagedExtension(
  session: SessionState,
  directory: string,
  artifact: ManagedExtensionArtifact
): Promise<ManagedExtensionInventoryEntry> {
  requireManagedExtensionSession(session, 'extension_load');
  requireArtifactPermissions(session, artifact);
  const manifest = await verifyStagedManifest(directory, artifact);
  const cdp = await openExtensionCDP(session);
  try {
    const existing = (await getInstalledExtensions(cdp)).find((extension) => extension.id === artifact.extension_id);
    if (existing) {
      if (!existing.enabled || existing.version !== artifact.version || resolve(existing.path) !== resolve(directory)) {
        throw new Error('installed extension does not match the requested verified artifact');
      }
      return { ...existing, path: resolve(directory), name: manifest.name };
    }
    const result = await cdp.send<{ id?: string }>('Extensions.loadUnpacked', {
      path: resolve(directory),
      enableInIncognito: true,
    });
    if (result.id !== artifact.extension_id) throw new Error('browser loaded an unexpected extension id');
    const installed = (await getInstalledExtensions(cdp)).find((extension) => extension.id === result.id);
    if (!installed?.enabled || installed.version !== artifact.version) {
      throw new Error('browser did not report the verified extension as enabled');
    }
    return { ...installed, path: resolve(directory), name: manifest.name };
  } finally {
    await cdp.detach().catch(() => undefined);
  }
}

export async function reloadManagedExtension(
  session: SessionState,
  directory: string,
  artifact: ManagedExtensionArtifact
): Promise<ManagedExtensionInventoryEntry> {
  requireManagedExtensionSession(session, 'extension_load');
  requireArtifactPermissions(session, artifact);
  const manifest = await verifyStagedManifest(directory, artifact);
  const cdp = await openExtensionCDP(session);
  try {
    const before = (await getInstalledExtensions(cdp)).find((extension) => extension.id === artifact.extension_id);
    if (!before || !before.enabled || resolve(before.path) !== resolve(directory)) {
      throw new Error('verified extension is not installed from the expected artifact directory');
    }
    await cdp.send('Extensions.uninstall', { id: artifact.extension_id });
    const installed = await cdp.send<{ id?: string }>('Extensions.loadUnpacked', {
      path: resolve(directory),
      enableInIncognito: true,
    });
    if (installed.id !== artifact.extension_id) throw new Error('reloaded extension id does not match the artifact');
    const after = (await getInstalledExtensions(cdp)).find((extension) => extension.id === installed.id);
    if (!after?.enabled || after.version !== artifact.version) {
      throw new Error('browser did not report the verified extension as enabled after reload');
    }
    return { ...after, path: resolve(directory), name: manifest.name };
  } finally {
    await cdp.detach().catch(() => undefined);
  }
}

export async function unloadManagedExtension(
  session: SessionState,
  directory: string,
  artifact: ManagedExtensionArtifact
): Promise<void> {
  requireManagedExtensionSession(session, 'extension_load');
  requireArtifactPermissions(session, artifact);
  await verifyStagedManifest(directory, artifact);
  const cdp = await openExtensionCDP(session);
  try {
    const installed = (await getInstalledExtensions(cdp)).find((extension) => extension.id === artifact.extension_id);
    if (!installed || resolve(installed.path) !== resolve(directory)) {
      throw new Error('refusing to unload an extension from a different artifact directory');
    }
    await cdp.send('Extensions.uninstall', { id: artifact.extension_id });
    if ((await getInstalledExtensions(cdp)).some((extension) => extension.id === artifact.extension_id)) {
      throw new Error('browser still reports the extension after uninstall');
    }
  } finally {
    await cdp.detach().catch(() => undefined);
  }
}

async function verifiedInstallation(cdp: ExtensionCDPSession, directory: string, artifact: ManagedExtensionArtifact): Promise<CDPExtensionInfo> {
  const installed = (await getInstalledExtensions(cdp)).find((extension) => extension.id === artifact.extension_id);
  if (
    !installed?.enabled ||
    installed.version !== artifact.version ||
    resolve(installed.path) !== resolve(directory)
  ) {
    throw new Error('browser extension inventory does not match the verified installed artifact');
  }
  return installed;
}

export async function validateManagedExtension(
  session: SessionState,
  directory: string,
  artifact: ManagedExtensionArtifact
): Promise<ManagedExtensionInventoryEntry> {
  requireManagedExtensionSession(session, 'extension_load');
  requireArtifactPermissions(session, artifact);
  const manifest = await verifyStagedManifest(directory, artifact);
  const cdp = await openExtensionCDP(session);
  try {
    const installed = await verifiedInstallation(cdp, directory, artifact);
    return { ...installed, path: resolve(directory), name: manifest.name };
  } finally {
    await cdp.detach().catch(() => undefined);
  }
}

export async function inventoryManagedExtensions(
  session: SessionState,
  inventoryArtifacts: ManagedExtensionInventoryArtifact[] = [],
  requestSessionID = session.id,
  requestProfileID = session.spec.permission_profile?.profile_id ?? ''
): Promise<ManagedExtensionInventoryEntry[]> {
  requireManagedExtensionSession(session, 'extension_access', 'read');
  const allowlist = session.spec.permission_profile?.extension_permissions;
  if (!allowlist || Object.keys(allowlist).length === 0) {
    throw new Error('extension inventory requires an explicit extension ID allowlist');
  }
  if (requestSessionID !== session.id || !requestProfileID || requestProfileID !== session.spec.permission_profile?.profile_id) {
    throw new Error('extension inventory request does not match this session and admitted profile');
  }
  const artifactsByID = new Map<string, ManagedExtensionInventoryArtifact>();
  for (const candidate of inventoryArtifacts) {
    if (!candidate || !candidate.artifact || artifactsByID.has(candidate.artifact.extension_id)) {
      throw new Error('extension inventory artifact set is invalid or ambiguous');
    }
    requireArtifactPermissions(session, candidate.artifact);
    await verifyStagedManifest(candidate.directory_path, candidate.artifact);
    artifactsByID.set(candidate.artifact.extension_id, candidate);
  }
  const cdp = await openExtensionCDP(session);
  try {
    const entries: ManagedExtensionInventoryEntry[] = [];
    for (const extension of await getInstalledExtensions(cdp)) {
      if (!allowlist[extension.id]) continue;
      const candidate = artifactsByID.get(extension.id);
      const exactArtifact = Boolean(candidate && extension.enabled && extension.version === candidate.artifact.version && resolve(extension.path) === resolve(candidate.directory_path));
      const report = exactArtifact && candidate
        ? await readArtifactPermissionReport(session, candidate.directory_path, candidate.artifact)
        : undefined;
      entries.push({
        ...extension,
        // Effective permissions come only from the artifact-owned same-session
        // extension page. Extensions.getExtensions alone never supplies grants.
        permissions: report?.permissions,
        host_permissions: report?.host_permissions,
        permission_evidence: report
          ? { status: 'effective', source: 'chrome.permissions.getAll.v1', scope: 'grant_set_only', per_tab_site_access: 'not_measured', observed_at: report.observed_at }
          : { status: 'unavailable', source: 'chromium.Extensions.getExtensions', scope: 'unavailable', per_tab_site_access: 'not_measured' },
        path: extension.path.startsWith(stagingRoot) ? extension.path : '',
      });
    }
    return entries;
  } finally {
    await cdp.detach().catch(() => undefined);
  }
}

export async function runManagedExtensionAction(
  session: SessionState, directory: string, artifact: ManagedExtensionArtifact,
  action: unknown, args: unknown = {}, ownerPopup = false,
): Promise<unknown> {
  if (isProtectedSession(session) || session.spec.browser_backend !== 'managed' ||
      (!session.spec.workspace_extensions && session.spec.permission_profile?.effect !== 'act')) {
    throw new Error('Extension actions require an ordinary managed browser with action authority');
  }
  requireExtensionAdmission(session, artifact, 'action');
  if (typeof action !== 'string' || !/^[A-Za-z][A-Za-z0-9_.-]{0,63}$/.test(action) ||
      !args || typeof args !== 'object' || Array.isArray(args)) {
    throw new Error('Invalid extension action request');
  }
  await verifyStagedManifest(directory, artifact);
  const cdp = await openExtensionCDP(session);
  let workerSession: string | undefined;
  try {
    await verifiedInstallation(cdp, directory, artifact);
    if (action.startsWith('popup_')) {
      if (!ownerPopup) throw new Error('Popup controls require owner access');
      return await controlPopup(session, cdp, artifact.extension_id, action, args as Record<string, unknown>);
    }
    const worker = await waitForExtensionWorker(artifact.extension_id, () => cdp.send('Target.getTargets'));
    if (!worker) throw new Error('Extension service worker unavailable');
    const attached = await cdp.send<{ sessionId?: string }>('Target.attachToTarget', { targetId: worker.targetId, flatten: false });
    workerSession = attached.sessionId;
    if (!workerSession) throw new Error('Cannot attach to extension worker');
    const before = action === 'open_popup' ? await popupTargets(cdp, artifact.extension_id) : undefined;
    await session.page.bringToFront();
    // Encode input as JSON data, including keys such as __proto__. The caller
    // cannot supply an expression, a worker target, or the browser tab ID.
    const data = JSON.stringify(JSON.stringify({ action, args }));
    const expression = `(async () => {
      const { action, args } = JSON.parse(${data});
      const [tab] = await chrome.tabs.query({ active: true, lastFocusedWindow: true });
      if (!tab?.id) return { error: 'No active extension tab' };
      const popupURL = await chrome.action?.getPopup({});
      const popup = Boolean(popupURL);
      if (action === 'open_popup') {
        if (!popup) return { error: 'Extension has no popup' };
        await chrome.action.openPopup();
        return { popupURL, result: { opened: true } };
      }
      const handler = globalThis.vrooliExtensionAction;
      const declaration = typeof handler === 'function'
        ? await handler({ action: 'discover', args: {}, tabId: tab.id }) : { actions: [] };
      const actions = declaration?.actions;
      if (!Array.isArray(actions) || !actions.every(name => typeof name === 'string' &&
          /^[A-Za-z][A-Za-z0-9_.-]{0,63}$/.test(name) && !name.startsWith('popup_') && !['discover','open_popup'].includes(name))) {
        return { error: 'Invalid extension action declaration' };
      }
      if (action === 'discover') return { result: { actions, popup } };
      if (!actions.includes(action)) return { error: 'Undeclared extension action' };
      return { result: (await handler({ action, args, tabId: tab.id })) ?? null };
    })()`;
    const response = await evaluateExtensionTarget(cdp, workerSession, expression) as { error?: string; result?: unknown; popupURL?: string };
    if (response.error) throw new Error(response.error);
    if (before) {
      const opened = (await popupTargets(cdp, artifact.extension_id)).filter(target =>
        target.url === response.popupURL && !before.some(previous => previous.targetId === target.targetId));
      if (!opened[0] || opened.length !== 1) throw new Error('Cannot identify the newly opened extension popup');
      popups.set(session, opened[0]);
    }
    return response.result;
  } finally {
    if (workerSession) await cdp.send('Target.detachFromTarget', { sessionId: workerSession }).catch(() => undefined);
    await cdp.detach().catch(() => undefined);
  }
}

// Native popup pages live outside the Playwright context. Bind only the
// newly created target and never change the session page or accept a target ID.
const popups = new WeakMap<SessionState, WorkerTarget>();

async function popupTargets(cdp: ExtensionCDPSession, id: string): Promise<WorkerTarget[]> {
  const targets = await cdp.send<{ targetInfos: WorkerTarget[] }>('Target.getTargets');
  return targets.targetInfos.filter(target => target.type === 'page' && target.url.startsWith(`chrome-extension://${id}/`));
}

const popupKeys: Record<string, number> = {
  Backspace: 8, Tab: 9, Enter: 13, Escape: 27, End: 35, Home: 36,
  ArrowLeft: 37, ArrowUp: 38, ArrowRight: 39, ArrowDown: 40, Delete: 46,
};

async function controlPopup(
  session: SessionState, cdp: ExtensionCDPSession, id: string, action: string, args: Record<string, unknown>,
): Promise<{ closed: true } | { image_base64: string; width: number; height: number }> {
  const popup = popups.get(session);
  if (!popup || !(await popupTargets(cdp, id)).some(t => t.targetId === popup.targetId)) {
    throw new Error('Extension popup is no longer open');
  }
  const targetId = popup.targetId;
  if (action === 'popup_close') {
    await cdp.send('Target.closeTarget', { targetId });
    popups.delete(session);
    return { closed: true };
  }
  const { sessionId } = await cdp.send<{ sessionId: string }>('Target.attachToTarget', { targetId, flatten: false });
  try {
    const command = <T>(method: string, params = {}): Promise<T> => targetCommand<T>(cdp, sessionId, method, params);
    const { x, y, text, key } = args;
    switch (action) {
      case 'popup_frame': break;
      case 'popup_click':
        if (typeof x !== 'number' || typeof y !== 'number' || x < 0 || y < 0 || x > 800 || y > 600) {
          throw new Error('Invalid popup coordinates');
        }
        for (const type of ['mousePressed', 'mouseReleased']) {
          await command('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: 1 });
        }
        break;
      case 'popup_text':
        if (typeof text !== 'string' || text.length > 4096) throw new Error('Invalid popup input');
        await command('Input.insertText', { text });
        break;
      case 'popup_key':
        if (typeof key !== 'string' || !Object.hasOwn(popupKeys, key)) throw new Error('Unsupported popup key');
        for (const type of ['rawKeyDown', 'keyUp']) {
          await command('Input.dispatchKeyEvent', { type, key, code: key, windowsVirtualKeyCode: popupKeys[key] });
        }
        break;
      default: throw new Error('Unknown popup operation');
    }
    const { cssLayoutViewport } = await command<{ cssLayoutViewport: { clientWidth: number; clientHeight: number } }>('Page.getLayoutMetrics');
    const { data } = await command<{ data: string }>('Page.captureScreenshot', { format: 'png' });
    return { image_base64: data, width: cssLayoutViewport.clientWidth, height: cssLayoutViewport.clientHeight };
  } finally {
    await cdp.send('Target.detachFromTarget', { sessionId }).catch(() => undefined);
  }
}
