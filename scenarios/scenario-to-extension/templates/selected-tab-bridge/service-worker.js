const PAIR_PATH = '/api/v1/browser/bridge/pair';
const HEARTBEAT_MS = 20000;
let active = null;
let busy = false;
let pairing;
let lastFailure;

// Permission prompts can close the popup. Bound the wait in the worker so a
// dismissed prompt cannot lock out later attempts or grant a late share.
async function requestOrigins(origins) {
  let timer;
  try {
    return await Promise.race([
      chrome.permissions.request({ origins }),
      new Promise(resolve => { timer = setTimeout(() => resolve(false), 45000); }),
    ]);
  } finally { clearTimeout(timer); }
}

async function withPairingLock(message) {
  if (active) return { error: 'Another tab share is active. Stop sharing first.' };
  if (!isLocalOrConfiguredOrigin(message.origin)) return { error: 'Invalid bridge origin.' };
  // BAS explicitly allows the pinned extension origin on the pairing route.
  // Use ordinary CORS for a verified local request. The one-time code and
  // the approved tab are still checked under the lock before any network I/O.
  const localRequest = message.prepared && localOrigin(message.origin);
  // Site access is granted directly from the popup settings gesture. A
  // normal share must never wait for an optional Chrome permission dialog.
  if (message.acrossSites === true) {
    if (!await tabDeadline(chrome.permissions.contains({ origins: ['http://*/*', 'https://*/*'] }))) {
      return { error: 'Site access changed. Reopen the extension to share this site.' };
    }
  } else if (!localRequest && !await requestOrigins([new URL(message.origin).origin + '/*'])) {
    return { error: 'Bridge host permission was not granted.' };
  }
  if (message.acrossSites || message.direct) {
    const [selected] = await tabDeadline(chrome.tabs.query({ active: true, currentWindow: true }));
    if (selected?.id !== message.tabId || selected.url !== message.tabURL || selected.pendingUrl) {
      return { error: 'The tab changed. Reopen the extension on the page you want to share.' };
    }
  }
  for (let i = 0; busy && i < 100; i++) await new Promise(resolve => setTimeout(resolve, 30));
  if (busy) return { error: 'Finish the Chrome permission prompt, then choose Share this tab.' };
  busy = true;
  if (waitingForRequest) pollController.abort();
  let createdLease;
  try {
    return await pairSelectedTab(message, lease => { createdLease = lease; });
  } catch (error) {
    if (createdLease && active === createdLease) await revoke();
    throw error;
  } finally {
    busy = false;
    if (!active) pollHost();
  }
}

function startPairing(message) {
  if (pairing) {
    const same = ['origin', 'pairingCode', 'source', 'prepared', 'expiresAt', 'tabId', 'tabURL', 'background', 'acrossSites']
      .every(key => message[key] === pairing.message[key]);
    return same ? pairing.result : Promise.resolve({ error: 'Finish sharing the first tab or cancel its permission prompt.' });
  }
  lastFailure = undefined;
  const result = withPairingLock(message).catch(error => ({ error: safeError(error) })).then(reply => {
    if (reply.error && !active) lastFailure = reply.error;
    pairing = undefined;
    return reply;
  });
  pairing = { message, result };
  return result;
}

function localOrigin(value) {
  try {
    const url = new URL(value);
    return url.origin === value && url.protocol === 'http:' && ['localhost', '127.0.0.1'].includes(url.hostname);
  } catch { return false; }
}

const HOST_ALARM = 'host-poll';
const HOST_ORIGINS = ['http://127.0.0.1/*', 'http://localhost/*'];
let pollController;
let waitingForRequest = false;
let retryTimer;
let retryDelay = 1000;

function validHost(host) {
  return localOrigin(host?.source) && localOrigin(host.api) &&
    typeof host.token === 'string' && /^[a-f0-9]{64}$/.test(host.token);
}

function hostPost(host, action, signal, fields = {}) {
  return fetch(host.api + '/api/v1/browser/hosts/' + action, {
    method: 'POST', credentials: 'omit', redirect: 'error', cache: 'no-store',
    headers: { 'Content-Type': 'text/plain' }, body: JSON.stringify({ token: host.token, ...fields }), signal,
  });
}

async function forgetHost(host) {
  clearTimeout(retryTimer);
  pollController?.abort("forgotten");
  await chrome.storage.local.remove('host');
  await chrome.alarms.clear(HOST_ALARM);
  const pending = await pendingRequest();
  if (pending?.fromHost && pending.source === host.source) await clearPending();
}

const agentPermissions = { permissions: ['tabGroups'], origins: ['http://*/*', 'https://*/*'] };

async function changeHost(message) {
  const { host } = await chrome.storage.local.get('host');
  if (message.type === 'SET_AGENT_TABS') {
    if (!validHost(host) || host.registering || host.source !== message.source ||
        typeof message.enabled !== 'boolean' ||
        (message.enabled && !await chrome.permissions.contains(agentPermissions))) return { ok: false };
    pollController?.abort();
    await chrome.storage.local.set({ host: { ...host, agentTabs: message.enabled } });
    // A local setup offer otherwise blocks the first remote poll until expiry.
    const pending = await pendingRequest();
    if (message.enabled && pending?.source === host.source && !pending.fromHost) await clearPending();
    if (!message.enabled && active?.agentTab) await revoke();
    return { ok: true };
  }
  if (message.type === 'FORGET_HOST') {
    if (active?.agentTab && host?.source === message.source) await revoke();
    if (!validHost(host) || host.source !== message.source) return { ok: false };
    await forgetHost(host);
    return { ok: true, removed: host };
  }
  const pending = await pendingRequest();
  const next = { registering: true, source: pending?.source, api: pending?.api, token: pending?.registrationCode };
  if (host || !validHost(next) || next.api !== message.api || next.source !== message.source || pending.code !== message.code ||
      pending.expiresAt !== message.expiresAt || pending.origin !== message.origin) return { ok: false };
  if (message.agentTabs === true) {
    if (!await chrome.permissions.contains(agentPermissions)) return { ok: false };
    next.agentTabs = true;
  }
  await chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' });
  await chrome.alarms.create(HOST_ALARM, { periodInMinutes: 1 });
  await chrome.storage.local.set({ host: next });
  delete pending.registrationCode;
  if (pending.registrationOnly || next.agentTabs) await clearPending();
  else await chrome.storage.session.set({ pending });
  return { ok: true };
}

// Chrome group IDs last only for this browser session. Keep the visual
// group together without looking at or attaching any previous member.
async function groupAgentTab(tab) {
  const { agentGroup } = await chrome.storage.session.get('agentGroup');
  if (Number.isInteger(agentGroup)) {
    const group = await chrome.tabGroups.get(agentGroup).catch(() => null);
    if (group?.windowId === tab.windowId && group?.title === 'Vrooli') {
      return tabDeadline(chrome.tabs.group({ tabIds: [tab.id], groupId: agentGroup }));
    }
  }
  const id = await tabDeadline(chrome.tabs.group({ tabIds: [tab.id] }));
  await tabDeadline(chrome.tabGroups.update(id, { title: 'Vrooli', color: 'cyan' }));
  await chrome.storage.session.set({ agentGroup: id });
  return id;
}

async function deliverRequest(request, host) {
  if (typeof request?.request_id !== 'string' || !/^[!-~]{1,128}$/.test(request.request_id) ||
      !['google-cloud', 'new-tab', 'existing', 'agent-tab'].includes(request.destination) || await pendingRequest()) return;
  const dedicated = host.agentTabs === true && await chrome.permissions.contains(agentPermissions);
  if (request.destination === 'agent-tab' && !dedicated) return;
  const result = await prepare(request, host.source, true);
  if (!result.ok) return;
  if (request.destination === 'existing') return;
  const url = request.destination === 'google-cloud'
    ? 'https://console.cloud.google.com/auth/overview' : host.source + '/chrome-tab.html' + (dedicated ? '#agent' : '');
  if (!dedicated) {
    await chrome.tabs.create({ url });
    return;
  }
  // Only the authenticated host poll reaches here, under the worker lock.
  // Never adopt a tab by title, group membership, active window or caller ID.
  try {
    const created = await tabDeadline(chrome.tabs.create({ url, active: false }));
    if (!Number.isInteger(created.id) || created.incognito || created.active) throw new Error();
    const groupId = await groupAgentTab(created);
    if (!Number.isInteger(groupId) || groupId < 0) throw new Error();
    const pending = await pendingRequest();
    if (!pending?.fromHost || pending.code !== request.pairing_code) throw new Error();
    for (let i = 0; i < 80; i++) {
      const tab = await tabDeadline(chrome.tabs.get(created.id));
      if (tab.groupId !== groupId || tab.active || tab.incognito) throw new Error();
      if (tab.url === url && !tab.pendingUrl) {
        await pairSelectedTab({ prepared: true, source: host.source, origin: pending.origin,
          pairingCode: pending.code, expiresAt: pending.expiresAt, background: true,
          acrossSites: true, tabId: created.id, tabURL: url, tabTitle: 'Vrooli' },
          undefined, groupId);
        const lease = active;
        if (!leaseIsLive(lease) || lease.tabId !== created.id) throw new Error();
        lease.host = host;
        await confirmAgentTab(lease);
        return;
      }
      await new Promise(resolve => setTimeout(resolve, 100));
    }
    throw new Error();
  } catch {
    if (active?.agentTab) await revoke();
    await clearPending();
    lastFailure = 'Could not open an agent tab. Retry in Web Console.';
  }
}

// Reconfirm after a Web Console restart. The registration never leaves the
// extension's loopback endpoint. A forgotten host ends the dedicated lease.
async function confirmAgentTab(lease) {
  if (!leaseIsLive(lease) || !lease.agentTab || !lease.host) return;
  const response = await hostPost(lease.host, 'ready', AbortSignal.timeout(4000),
    { session_id: lease.sessionId }).catch(() => null);
  if (response?.status === 403) await revokeLease(lease);
}

chrome.permissions.onRemoved?.addListener(async () => {
  const lease = active;
  if (lease?.agentTab && !await chrome.permissions.contains(agentPermissions)) await revokeLease(lease);
});

// Chrome may suspend the worker between polls. The alarm recovers a lost timer.
async function pollHost(restore = false) {
  if (pollController) return;
  const controller = new AbortController();
  pollController = controller;
  clearTimeout(retryTimer);
  let retry = true;
  let healthy = false;
  const deadline = setTimeout(() => controller.abort(), 25000);
  try {
    const { host } = await chrome.storage.local.get('host');
    if (!validHost(host)) { retry = false; return; }
    if (restore) await chrome.alarms.create(HOST_ALARM, { periodInMinutes: 1 });
    if (!await chrome.permissions.contains({ origins: HOST_ORIGINS })) return;
    // Only a waiting poll advertises availability. Registration must work
    // while the original one-time local request is still awaiting approval.
    if (!host.registering) {
      const { pending } = await chrome.storage.session.get('pending');
      if (active || pending?.expiresAt > Date.now()) { retry = false; return; }
      if (busy) return;
      waitingForRequest = true;
    }
    const enabled = !host.registering && host.agentTabs === true && await chrome.permissions.contains(agentPermissions);
    const response = await hostPost(host, host.registering ? 'register' : 'poll', controller.signal,
      enabled ? { agent_tabs: true } : {});
    const request = response.status === 200 ? await response.json() : null;
    if (controller.signal.aborted || busy) return;
    busy = true;
    try {
      if (response.status === 403) {
        await forgetHost(host);
        retry = false;
      } else if (response.status === 204) {
        if (host.registering) await chrome.storage.local.set({ host: { ...host, registering: false } });
        healthy = true;
      } else if (response.status === 200 && !host.registering && !active) {
        await deliverRequest(request, host);
        healthy = true;
      }
    } finally { busy = false; }
  } catch {
    // Local console may be offline. Never log the token or response.
  } finally {
    clearTimeout(deadline);
    waitingForRequest = false;
    pollController = null;
    if (retry && controller.signal.reason !== "forgotten") {
      // A completed long poll needs no offline backoff. Renew promptly so
      // launches don't see a disconnected host between healthy requests.
      retryTimer = setTimeout(pollHost, healthy ? 25 : retryDelay);
      retryDelay = healthy ? 1000 : Math.min(60000, retryDelay * 2);
    }
  }
}

chrome.runtime.onStartup.addListener(() => pollHost(true));
chrome.runtime.onInstalled.addListener(() => pollHost(true));

async function clearPending() {
  await chrome.storage.session.remove('pending');
  if (!active) await chrome.action.setBadgeText({ text: '' });
}

async function pendingRequest() {
  const { pending } = await chrome.storage.session.get('pending');
  if (!pending || pending.expiresAt > Date.now()) return pending;
  await clearPending();
}

chrome.alarms.onAlarm.addListener(alarm => {
  if (alarm.name === HOST_ALARM) return pollHost();
  if (alarm.name !== 'pending') return;
  if (busy) {
    // A permission prompt can outlive the pending request.
    chrome.alarms.create('pending', { when: Date.now() + 1000 });
    return;
  }
  busy = true;
  pendingRequest().finally(() => { busy = false; pollHost(); });
});

async function offerRegistration(message, source) {
  const api = message.registration_origin;
  const registrationCode = message.registration_code;
  const expiresAt = Date.parse(message.expires_at);
  if (!validHost({ source, api, token: registrationCode }) ||
      !(expiresAt > Date.now() && expiresAt <= Date.now() + 600000)) return { ok: false };
  const { host } = await chrome.storage.local.get('host');
  if (host) return { ok: host.api === api && host.source === source, remembered: true };
  const pending = await pendingRequest();
  if (pending && (!pending.registrationOnly || pending.source !== source)) return { ok: false };
  await chrome.alarms.create('pending', { when: expiresAt });
  await chrome.storage.session.set({ pending: { source, api, registrationCode, expiresAt, registrationOnly: true } });
  await chrome.action.setBadgeText({ text: '?' });
  return { ok: true };
}

async function prepare(message, source, fromHost = false) {
  const { bridge_origin: origin, pairing_code: code, expires_at: expiry } = message;
  const expiresAt = Date.parse(expiry);
  if (!localOrigin(origin) || typeof code !== 'string' || !/^[!-~]{1,128}$/.test(code) ||
      typeof expiry !== 'string' || !(expiresAt > Date.now() && expiresAt <= Date.now() + 600000)) {
    return { ok: false };
  }
  const pending = await pendingRequest();
  // Web Console rotates the code on retry. Only the original conversation
  // at the original app and bridge origins may replace a pending request.
  const requestId = typeof message.request_id === 'string' && message.request_id.length <= 128 ? message.request_id : '';
  if (pending?.registrationOnly) {
    if (fromHost || pending.source !== source) return { ok: false };
  } else if (pending) {
    if (pending.fromHost || pending.source !== source || pending.origin !== origin) return { ok: false };
    if (pending.code === code && pending.expiresAt === expiresAt) return { ok: true };
    if (!requestId || pending.requestId !== requestId) return { ok: false };
  }
  if (!fromHost && waitingForRequest) pollController.abort();
  await chrome.alarms.create('pending', { when: expiresAt });
  const registrationCode = message.registration_code;
  const next = { source, origin, code, expiresAt, requestId, fromHost };
  if (!fromHost && validHost({ source, api: message.registration_origin, token: registrationCode })) {
    next.api = message.registration_origin;
    next.registrationCode = registrationCode;
  }
  lastFailure = undefined;
  // Survives a worker nap and code consumption, but clears on extension reload.
  await chrome.storage.session.set({ pending: next, preparedBy: { source, requestId } });
  await chrome.action.setBadgeText({ text: '?' });
  return { ok: true };
}

// A connected workspace advertises a destination only. The authenticated
// page requests a real owner grant only after the person chooses Share.
const workspaces = new Map();
let requestedWorkspace;
function localPage(sender) {
  return sender?.tab && sender.frameId === 0 && localOrigin(sender.origin) &&
    sender.url?.startsWith(sender.origin + '/');
}

chrome.runtime.onConnectExternal?.addListener(port => {
  if (port.name !== 'vrooli-tab-share' || !localPage(port.sender)) return port.disconnect();
  const source = port.sender.origin;
  const key = crypto.randomUUID();
  const remove = () => {
    workspaces.delete(key);
    if (requestedWorkspace?.key === key) requestedWorkspace.finish('closed');
  };
  port.onDisconnect.addListener(remove);
  port.onMessage.addListener(message => {
    if (message?.type === 'READY' && typeof message.id === 'string' && /^[a-zA-Z0-9_-]{1,128}$/.test(message.id)) {
      const previous = workspaces.get(key);
      if (previous && previous.id !== message.id) return port.disconnect();
      const label = typeof message.label === 'string' ? message.label.slice(0, 64) : '';
      workspaces.set(key, { key, source, id: message.id, label, port });
      port.postMessage({ type: 'AVAILABLE', id: message.id });
    } else if (requestedWorkspace?.key === key && requestedWorkspace.id === message?.id &&
        message.type === (requestedWorkspace.register ? 'REGISTERED' : 'PREPARED')) {
      requestedWorkspace.finish(message.result);
    }
  });
});

function requestWorkspace(target, register, timeout = 12000) {
  return new Promise(resolve => {
    const finish = result => {
      clearTimeout(timer);
      requestedWorkspace = undefined;
      resolve(result);
    };
    const timer = setTimeout(() => finish('timeout'), timeout);
    requestedWorkspace = { ...target, finish, register };
    try { target.port.postMessage({ type: register ? 'REGISTER' : 'PREPARE', id: target.id }); }
    catch { finish('closed'); }
  });
}

// Old Web Console builds understand PREPARE but silently ignore REGISTER.
// A fresh, inactive conversation tab can supply the same authenticated offer.
// Never reload the user's page, retry a refusal, or reuse an unrelated port.
async function registerWorkspace(target) {
  let helper;
  const url = target.source + '/sessions/' + encodeURIComponent(target.id) + '/messages';
  try {
    let result = await requestWorkspace(target, true, 2500);
    if (result === 'timeout' && workspaces.has(target.key)) {
      helper = await chrome.tabs.create({ url, active: false });
      for (let attempt = 0; attempt < 60; attempt++) {
        const next = Array.from(workspaces.values()).find(item =>
          item.port.sender.tab.id === helper.id && item.source === target.source && item.id === target.id);
        if (next) {
          target = next;
          result = await requestWorkspace(target, true, 5000);
          break;
        }
        await new Promise(resolve => setTimeout(resolve, 150));
      }
    }
    if (result !== 'register') {
      const error = {
        inactive: 'Web Console declined registration. Check your local sign-in.',
        busy: 'A Chrome request is already pending. Finish it and retry.',
        closed: 'Web Console disconnected. Refresh the conversation.',
        timeout: 'Web Console did not respond. Refresh the local conversation.',
      }[result] || 'Could not reach the local Web Console.';
      return { ok: false, error };
    }
    if (busy || active || pairing || !workspaces.has(target.key)) return { ok: false };
    busy = true;
    try {
      const pending = await pendingRequest();
      if (!pending?.registrationOnly || pending.source !== target.source) return { ok: false };
      return await changeHost({ type: 'REMEMBER_HOST', source: target.source, api: pending.api,
        expiresAt: pending.expiresAt, agentTabs: true });
    } finally {
      busy = false;
      pollHost();
    }
  } finally {
    if (helper?.id) {
      const tab = await chrome.tabs.get(helper.id).catch(() => null);
      if (tab && !tab.active && !tab.pendingUrl && tab.url === url) await chrome.tabs.remove(helper.id).catch(() => {});
    }
  }
}

async function shareFromChrome(message) {
  const target = workspaces.get(message.workspace);
  if (!target || active || pairing || requestedWorkspace) return { error: 'Reopen the extension to refresh conversations.' };
  const register = message.type === 'ENABLE_AGENT_TABS';
  if (register && target.source !== message.source) return { ok: false };
  if (register) return registerWorkspace(target);
  const result = await requestWorkspace(target, false);
  if (result !== 'ready') return { error: result === 'inactive' ? 'Send a message in Web Console first.' :
    result === 'denied' ? 'This conversation cannot control Chrome.' : 'Open the conversation in Web Console and retry.' };
  const pending = await pendingRequest();
  if (!pending?.code || pending.fromHost || pending.requestId !== target.id || pending.source !== target.source ||
      workspaces.get(target.key)?.port !== target.port) return { error: 'Conversation changed. Try again.' };
  const reply = await startPairing({ ...message, direct: true, prepared: true, source: target.source,
    pairingCode: pending.code, expiresAt: pending.expiresAt, origin: pending.origin });
  if (reply.ok) {
    try { target.port.postMessage({ type: 'SHARED', id: target.id }); } catch { /* Workspace closed. */ }
  }
  return reply;
}

chrome.runtime.onMessageExternal.addListener((message, sender, respond) => {
  if (!localPage(sender)) return false;
  if (message?.type === 'VROOLI_BRIDGE_STATUS') {
    chrome.storage.local.get('host').then(({ host }) => respond({
      installed: true, version: 1, extensionVersion: chrome.runtime.getManifest().version,
      registration: true, standalone: true,
      agentTabs: host?.source === sender.origin && host.agentTabs === true,
    })).catch(() => respond({}));
    return true;
  }
  if (message?.type === 'VROOLI_BRIDGE_CHECK') {
    chrome.storage.session.get(['preparedBy', 'pending']).then(({ preparedBy, pending }) => {
      const idle = !pending && !active && !busy && !pairing;
      const same = preparedBy?.source === sender.origin && preparedBy.requestId === message.request_id;
      respond({ reset: idle && !preparedBy, failed: idle && same && Boolean(lastFailure) });
    }).catch(() => respond({}));
    return true;
  }
  const offer = message?.type === 'VROOLI_BRIDGE_REGISTER';
  if (requestedWorkspace && (sender.tab.id !== requestedWorkspace.port.sender.tab.id ||
      sender.origin !== requestedWorkspace.source || requestedWorkspace.register !== offer ||
      (!offer && message?.request_id !== requestedWorkspace.id))) { respond({ ok: false }); return false; }
  if ((!offer && message?.type !== 'VROOLI_BRIDGE_PREPARE') || busy || active || pairing) {
    respond({ ok: false });
    return false;
  }
  busy = true;
  (offer ? offerRegistration : prepare)(message, sender.origin).catch(() => ({ ok: false })).finally(() => { busy = false; }).then(respond);
  return true;
});

async function consumeRequest(message) {
  const pending = await pendingRequest();
  if (pending?.registrationOnly) throw new Error("No tab request yet.");
  if (message.prepared && (!pending || pending.origin !== message.origin || pending.source !== message.source ||
      pending.code !== message.pairingCode || pending.expiresAt !== message.expiresAt)) {
    throw new Error('Request changed or expired. Open the extension again.');
  }
  if (pending) await clearPending();
}

// Start the Chrome prompt synchronously on the popup's click message.
// The worker owns the continuation even if the popup closes on focus loss.
let enablingAgentTabs = false;
let agentTabError;
async function enableAgentTabs(message) {
  if (enablingAgentTabs || busy || active || pairing) return { ok: false };
  enablingAgentTabs = true;
  agentTabError = undefined;
  lastFailure = undefined;
  let timer;
  try {
    const granted = await Promise.race([
      // A pre-granted profile can reject request() without a fresh gesture.
      // contains() only accepts both permissions already held by this extension.
      chrome.permissions.request(agentPermissions).catch(() => chrome.permissions.contains(agentPermissions)),
      new Promise(resolve => { timer = setTimeout(() => resolve(false), 45000); }),
    ]);
    if (!granted) {
      return { ok: false, error: 'Chrome needs site and tab group access. Try again and choose Allow.' };
    }
    if (message.type === 'ENABLE_AGENT_TABS') return await shareFromChrome(message);
    if (busy || active || pairing) return { ok: false };
    busy = true;
    try {
      return await changeHost(message);
    } finally {
      busy = false;
      pollHost();
    }
  } finally {
    clearTimeout(timer);
    enablingAgentTabs = false;
  }
}

chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
  if (message?.type === 'ENABLE_AGENT_TABS' ||
      (message?.type === 'SET_AGENT_TABS' && message.enabled === true) ||
      (message?.type === 'REMEMBER_HOST' && message.agentTabs === true)) {
    enableAgentTabs(message).catch(() => ({ ok: false })).then(reply => {
      agentTabError = reply.ok ? undefined : reply.error || 'Open the local Web Console conversation and try again.';
      sendResponse(reply.ok ? reply : { ok: false, error: agentTabError });
    });
    return true;
  }
  if (message?.type === 'SET_AGENT_TABS' || message?.type === 'REMEMBER_HOST' || message?.type === 'FORGET_HOST') {
    if (busy) { sendResponse({ ok: false }); return false; }
    busy = true;
    const permission = message.type === 'REMEMBER_HOST'
      ? requestOrigins(HOST_ORIGINS) : Promise.resolve(true);
    permission.then(allowed => allowed ? changeHost(message) : { ok: false })
      .finally(() => { busy = false; })
      .then(async ({ ok, removed }) => {
        if (removed) {
          const response = await hostPost(removed, 'unregister', AbortSignal.timeout(5000)).catch(() => null);
          sendResponse({ ok, offline: !response?.ok });
          return;
        }
        if (ok) pollHost();
        sendResponse({ ok });
      }).catch(() => sendResponse({ ok: false }));
    return true;
  }
  if (message?.type === 'SHARE_FROM_CHROME') {
    shareFromChrome(message).catch(() => ({ error: 'Could not start sharing. Try again.' })).then(sendResponse);
    return true;
  }
  if (message?.type === 'SELECTED_TAB_STATUS') {
    const sharing = leaseIsLive(active);
    sendResponse(sharing ? { sharing, ...(active.agentTab ? { agentTab: true } : {}), connected: Boolean(active.heartbeat && active.socket?.readyState === WebSocket.OPEN), expiresAt: active.expiresAt } : { sharing, enablingAgentTabs, agentTabError, pairing: Boolean(pairing || (requestedWorkspace && !requestedWorkspace.register)), error: lastFailure,
      workspaces: Array.from(workspaces.values(), ({key, source, label}) => ({key, source, label})) });
    return false;
  }
  if (message?.type === 'PAIR_SELECTED_TAB') {
    startPairing(message).then(sendResponse);
    return true;
  }
  if (message?.type === 'REVOKE_SELECTED_TAB') {
    revoke().then(sendResponse).catch(error => sendResponse({ error: safeError(error) }));
    return true;
  }
});

chrome.tabs.onUpdated.addListener((tabId, changeInfo) => {
  if (!active || tabId !== active.tabId) return;
  if (active.agentTab && changeInfo.groupId !== undefined && changeInfo.groupId !== active.groupId) return revoke();
  if (!changeInfo.url) return;
  active.previewFrame = null;
  if (!withinShare(active, changeInfo.url)) {
    send({ type: 'scope_violation', tabId, observedURL: changeInfo.url });
    revoke();
  }
});

chrome.tabs.onActivated.addListener(info => {
  if (active && !active.background && info.tabId !== active.tabId) revoke();
});

chrome.debugger?.onDetach?.addListener((target, reason) => {
  if (reason === "canceled_by_user" && active?.agentTab && target.tabId === active.tabId) revoke();
});

chrome.tabs.onRemoved.addListener(id => {
  if (active?.tabId === id) revoke();
});

function withinShare(lease, url) {
  return isAllowed(lease.profile, url) && (!lease.site || new URL(url).origin === lease.site);
}

async function sharedTab(lease) {
  if (!leaseIsLive(lease)) return null;
  try {
    // A scope check can arrive while Chrome is committing a navigation.
    // Never observe or act on an intermediate document.
    for (let attempt = 0; attempt <= 30 && leaseIsLive(lease); attempt++) {
      const tab = lease.background
        ? await chrome.tabs.get(lease.tabId)
        : (await chrome.tabs.query({ active: true, currentWindow: true }))[0];
      if (tab?.id !== lease.tabId || !leaseIsLive(lease)) return null;
      if (lease.agentTab && tab.groupId !== lease.groupId) return null;
      if (!tab.pendingUrl) return withinShare(lease, tab.url) ? tab : null;
      if (!withinShare(lease, tab.pendingUrl)) return null;
      await new Promise(resolve => setTimeout(resolve, 100));
    }
    return null;
  } catch {
    return null;
  }
}

async function pairSelectedTab(message, onLeaseCreated = () => {}, groupId) {
  const { origin, pairingCode, tabId, tabURL, tabTitle, background } = message;
  if (active) throw new Error('Another tab share is active. Revoke it before sharing a different tab.');
  if (!Number.isInteger(tabId) || !/^https?:\/\//i.test(tabURL) || !isLocalOrConfiguredOrigin(origin)) throw new Error('Invalid selected tab or bridge origin.');
  await consumeRequest(message);
  const response = await fetch(`${origin}${PAIR_PATH}`, {
    signal: AbortSignal.timeout(15000), mode: 'cors', credentials: 'omit',
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ pairing_code: pairingCode, tab: { id: tabId, url: tabURL, title: tabTitle } }),
    cache: 'no-store',
    redirect: "error",
  }).catch(() => { throw new Error('Bridge unreachable. Choose Connect Chrome again in Web Console.'); });
  if (!response.ok) throw new Error(`Pairing declined (${response.status}). Choose Connect Chrome again in Web Console.`);
  const grant = await response.json();
  if (!grant.session_id || !grant.websocket_url || !grant.lease_receipt || !grant.permission_profile || !grant.expires_at) throw new Error('Vrooli returned an incomplete tab grant.');
  const expiresAt = Date.parse(grant.expires_at);
  if (!Number.isFinite(expiresAt) || expiresAt <= Date.now()) throw new Error('Vrooli returned an expired tab grant.');
  if (!['ws:', 'wss:'].includes(new URL(grant.websocket_url).protocol) || new URL(grant.websocket_url).origin !== origin.replace(/^http/, 'ws')) throw new Error('Vrooli returned a websocket outside the approved origin.');
  if (!isAllowed(grant.permission_profile, tabURL)) throw new Error('The selected tab is outside the granted URL scope.');
  const agentTab = Number.isInteger(groupId) && groupId >= 0;
  if (agentTab) {
    const tab = await chrome.tabs.get(tabId);
    if (tab.groupId !== groupId || tab.url !== tabURL || tab.pendingUrl || tab.active ||
        !await chrome.permissions.contains(agentPermissions)) throw new Error('Agent tab changed.');
  }
  active = { tabId, agentTab, groupId, site: message.acrossSites === true ? null : new URL(tabURL).origin, background: background === true, origin, socket: null, websocketURL: grant.websocket_url, profile: grant.permission_profile, sessionId: grant.session_id, leaseReceipt: grant.lease_receipt, expiresAt, heartbeat: null, reconnectAttempts: 0, reconnectTimer: null, revoking: false, commandQueue: Promise.resolve() };
  const lease = active;
  onLeaseCreated(lease);
  lease.expiryTimer = setTimeout(() => {
    if (active === lease && Date.now() >= lease.expiresAt) revoke();
  }, Math.max(0, lease.expiresAt - Date.now()));
  await connectActiveSocket(true);
  if (message.prepared && localOrigin(message.source)) chrome.storage.local.set({ lastConsole: message.source }).catch(() => {});
  active.heartbeat = setInterval(() => {
    if (!leaseIsLive(lease)) return;
    send({ type: 'heartbeat', session_id: lease.sessionId });
    if (lease.agentTab) void confirmAgentTab(lease);
  }, HEARTBEAT_MS);
  return { ok: true, sessionId: active.sessionId };
}

async function handleCommand(event, lease = active) {
	if (active !== lease) return;
	if (!leaseIsLive(lease)) return revokeLease(lease);
  let command;
  try { command = JSON.parse(event.data); } catch { return send({ type: 'error', error: 'invalid_json' }); }
  if (command.type === 'lease_accepted' || command.type === 'lease_denied') return;
  if (command.type === 'revoke') return revoke();
  if (command.type === 'scope_violation') return revoke();
  if (command.type === 'handoff') {
    lease.role = 'observe';
    return send({ type: 'handoff_complete', request_id: command.request_id, role: lease.role });
  }
  if (command.type === 'scope_check') {
    const tab = await sharedTab(lease);
    if (!leaseIsLive(lease) || tab?.id !== lease.tabId || !isAllowed(lease.profile, tab.url || '')) return revokeLease(lease);
    return send({ type: 'scope_checked', request_id: command.request_id, url: tab.url });
  }
  if (command.type === 'extension_inventory') return reportExtensionInventory(command.request_id, lease);
  if (command.type === 'preview') return preview(command.request_id, lease);
  if (command.type === 'observe') return observe(command.request_id, lease);
  if (command.type === 'act') return act(command, lease);
  send({ type: 'error', request_id: command.request_id, error: 'unsupported_operation' });
}

async function reportExtensionInventory(requestId, lease = active) {
  if (!leaseIsLive(lease)) return revokeLease(lease);
  const extensionIDs = lease.profile.extension_ids || [];
  if (!lease.profile.extension_access || extensionIDs.length === 0) {
    return send({ type: 'denied', request_id: requestId, reason: 'extension_inventory_not_allowed' });
  }
  const selected = await sharedTab(lease);
  if (!leaseIsLive(lease) || selected?.id !== lease.tabId || !isAllowed(lease.profile, selected.url || '')) return revokeLease(lease);
  let inventory;
  try {
    inventory = await chrome.management.getAll();
  } catch (error) {
    return send({ type: 'error', request_id: requestId, error: safeError(error) });
  }
  if (!leaseIsLive(lease)) return revokeLease(lease);
  const rechecked = await sharedTab(lease);
  if (!leaseIsLive(lease) || rechecked?.id !== lease.tabId || !isAllowed(lease.profile, rechecked.url || '')) return revokeLease(lease);
  const allowedExtensionIDs = new Set(extensionIDs);
  const extensions = inventory.filter(item => item.id !== chrome.runtime.id && item.type === 'extension' && allowedExtensionIDs.has(item.id)).map(item => ({
    id: item.id,
    name: item.name,
    version: item.version || '',
    enabled: item.enabled,
    permissions: item.enabled ? (item.permissions || []) : [],
    hostPermissions: item.enabled ? (item.hostPermissions || []) : [],
    permission_evidence: {
      status: item.enabled ? 'effective' : 'unavailable',
      source: 'chrome.management.getAll',
      scope: item.enabled ? 'grant_set_only' : 'unavailable',
      per_tab_site_access: 'not_measured',
    },
  }));
  if (!leaseIsLive(lease)) return revokeLease(lease);
  return send({ type: 'extension_inventory', request_id: requestId, observed_at: new Date().toISOString(), extensions });
}

async function observe(requestId, lease = active) {
	if (active !== lease) return;
	if (!leaseIsLive(lease)) return revokeLease(lease);
  if (!lease.profile.view) return send({ type: 'denied', request_id: requestId, reason: 'view_disabled' });
  const tab = await sharedTab(lease);
  if (!leaseIsLive(lease) || tab?.id !== lease.tabId || !isAllowed(lease.profile, tab.url || '')) return revokeLease(lease);
  const [{ result }] = await chrome.scripting.executeScript({ target: { tabId: lease.tabId }, args: [tab.url],
    func: expected => location.href === expected ? { title: document.title, url: location.href, text: document.body?.innerText?.slice(0, 20000) || '' } : null });
  if (!leaseIsLive(lease)) return;
  if (!result || result.url !== tab.url) return send({ type: 'error', request_id: requestId, error: 'page_changed' });
  send({ type: 'observed', request_id: requestId, selected_tab: result });
}

// This function runs in the document identified when the frame was requested.
function applyPreviewInput(action, pageWidth, pageHeight) {
  const { type, value, x = 0, y = 0, viewport_width: width, viewport_height: height } = action;
  if (location.href !== action.url || innerWidth !== pageWidth || innerHeight !== pageHeight) return false;
  if (type === 'pointer_click') {
    const clientX = x * innerWidth / width;
    const clientY = y * innerHeight / height;
    const target = document.elementFromPoint(clientX, clientY);
    if (!target || target.closest('iframe,input[type=password],input[type=file]')) return false;
    target.focus?.({ preventScroll: true });
    target.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, clientX, clientY, view: window }));
    return true;
  }
  const field = document.activeElement;
  if (!field || field.matches('iframe,input[type=password],input[type=file]')) return false;
  const editable = field.matches('textarea,input:is([type=text],[type=email],[type=search],[type=url],[type=tel],:not([type]))') || field.isContentEditable;
  if (type === 'insert_text') return editable && document.execCommand('insertText', false, value);
  const event = { key: value, bubbles: true, cancelable: true };
  if (field.dispatchEvent(new KeyboardEvent('keydown', event)) && field === document.activeElement) {
    if (value === 'Backspace' && editable) document.execCommand('delete');
    if (value === 'Enter') {
      if (field.matches('input') && field.form) field.form.requestSubmit();
      else if (editable) document.execCommand('insertLineBreak');
      else if (field.matches('button,a[href]')) field.click();
    }
    if (value === 'Tab') {
      const items = [...document.querySelectorAll('input,textarea,select,button,a[href],[tabindex],[contenteditable]')]
        .filter(node => node.tabIndex >= 0 && !node.disabled && node.getClientRects().length);
      items[(items.indexOf(field) + 1) % items.length]?.focus();
    }
    if (editable && value.startsWith('Arrow')) {
      const forward = value === 'ArrowRight' || value === 'ArrowDown';
      window.getSelection()?.modify('move', forward ? 'forward' : 'backward', ['ArrowLeft', 'ArrowRight'].includes(value) ? 'character' : 'line');
    }
  }
  field.dispatchEvent(new KeyboardEvent('keyup', event));
  return true;
}

async function act(command, lease = active) {
	if (active !== lease) return;
	if (!leaseIsLive(lease)) return revokeLease(lease);
  const profile = lease.profile;
  if (!profile?.control || profile.effect === 'observe' || lease.role === 'observe') return send({ type: 'denied', request_id: command.request_id, reason: 'control_disabled' });
  const tab = await sharedTab(lease);
  if (!leaseIsLive(lease) || tab?.id !== lease.tabId || !isAllowed(profile, tab.url || '')) return revokeLease(lease);
  const kind = command.action?.type;
  const action = command.action;
  const live = ['pointer_click', 'insert_text', 'press_key', 'history'].includes(kind) ||
    (kind === 'scroll' && (action.url || action.viewport_width || action.viewport_height));
  const target = { tabId: lease.tabId };
  if (live) {
    const frame = lease.previewFrame;
    const { x = 0, y = 0, value } = action;
    if (!frame || action.url !== tab.url || action.url !== frame.url ||
        action.viewport_width !== frame.width || action.viewport_height !== frame.height ||
        !Number.isInteger(x) || !Number.isInteger(y) || x < 0 || y < 0 || x >= frame.width || y >= frame.height ||
        (kind === 'insert_text' && (typeof value !== 'string' || !value || value.length > 4096)) ||
        (kind === 'press_key' && !['Enter', 'Escape', 'Backspace', 'Tab', 'ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight'].includes(value))) {
      return send({ type: 'denied', request_id: command.request_id, reason: 'invalid_preview_input' });
    }
    target.documentIds = [frame.documentId];
  }
  if (kind === 'history') {
    const deny = () => send({ type: 'denied', request_id: command.request_id, reason: 'navigation_unavailable' });
    if (!['go-back', 'go-forward', 'reload'].includes(action.value)) return deny();
    // Chrome's tabs.goBack/goForward cannot check the destination before moving.
    // Resolve a scoped same-origin entry and bind traversal to its exact key.
    const args = [tab.url, action.value];
    try {
      const [lookup] = await chrome.scripting.executeScript({
        target, args, func: (url, op) => {
          if (location.href !== url) return null;
          const delta = op === 'go-back' ? -1 : op === 'go-forward' ? 1 : 0;
          const entry = navigation.entries()[navigation.currentEntry.index + delta];
          return entry && { key: entry.key, url: entry.url };
        },
      });
      const entry = lookup?.result;
      if (!entry?.key || !isAllowed(profile, entry.url)) return deny();
      if (!leaseIsLive(lease)) return revokeLease(lease);
      const [response] = await chrome.scripting.executeScript({
        target, args: [...args, entry], func: (url, op, expected) => {
          if (location.href !== url) return false;
          const entry = navigation.entries().find(item => item.key === expected.key);
          if (!entry || entry.url !== expected.url) return false;
          if (op === 'reload') location.reload();
          else navigation.traverseTo(entry.key);
          return true;
        },
      });
      if (!response?.result) return deny();
      lease.previewFrame = null;
    } catch {
      if (leaseIsLive(lease)) return deny();
      return;
    }
  } else if (live && kind !== 'scroll') {
    const [response] = await chrome.scripting.executeScript({ target, func: applyPreviewInput, args: [action, lease.previewFrame.pageWidth, lease.previewFrame.pageHeight] });
    if (response?.result !== true) return send({ type: 'denied', request_id: command.request_id, reason: 'input_unavailable' });
  } else if (kind === 'navigate') {
    if (!isAllowed(profile, command.action.url)) return send({ type: 'denied', request_id: command.request_id, reason: 'url_scope' });
    if (!leaseIsLive(lease)) return revokeLease(lease);
    lease.previewFrame = null;
    try {
      await chrome.tabs.update(lease.tabId, { url: command.action.url });
    } catch {
      if (leaseIsLive(lease)) send({ type: 'denied', request_id: command.request_id, reason: 'navigation_unavailable' });
      return;
    }
  } else if (kind === 'scroll') {
    const { x = 0, y = 0, delta_x: dx = 0, delta_y: dy = 0 } = command.action;
    if (![x, y, dx, dy].every(n => Number.isInteger(n) && Math.abs(n) <= 10000) ||
        x < 0 || y < 0 || (!dx && !dy)) {
      return send({ type: 'denied', request_id: command.request_id, reason: 'scroll_invalid' });
    }
    const [response] = await chrome.scripting.executeScript({
      target,
      args: [x, y, dx, dy, tab.url, action.viewport_width || 0, action.viewport_height || 0, lease.previewFrame?.pageWidth || 0, lease.previewFrame?.pageHeight || 0],
      func: (x, y, dx, dy, expectedURL, width, height, pageWidth, pageHeight) => {
        if (location.href !== expectedURL) return false;
        if (width && height) {
          if (innerWidth !== pageWidth || innerHeight !== pageHeight) return false;
          x *= innerWidth / width;
          y *= innerHeight / height;
        }
        let element = document.elementFromPoint(x, y);
        if (!element) return false;
        while (element && element !== document.scrollingElement) {
          const style = getComputedStyle(element);
          const scrollable = /^(auto|scroll|overlay)$/;
          if ((dy && scrollable.test(style.overflowY) && element.scrollHeight > element.clientHeight) ||
              (dx && scrollable.test(style.overflowX) && element.scrollWidth > element.clientWidth)) break;
          element = element.parentElement;
        }
        (element || window).scrollBy({ left: dx, top: dy, behavior: 'instant' });
        return true;
      },
    });
    if (response?.result !== true) return send({ type: 'denied', request_id: command.request_id, reason: 'scroll_target_unavailable' });
  } else if (kind === 'click' || kind === 'type') {
    const selector = String(command.action.selector || '');
    if (!selector || selector.length > 2048) return send({ type: 'denied', request_id: command.request_id, reason: 'selector_invalid' });
    if (!leaseIsLive(lease)) return revokeLease(lease);
    const result = await chrome.scripting.executeScript({
      target: { tabId: lease.tabId },
      func: (selector, kind, value, expected) => {
        if (location.href !== expected) return { ok: false, reason: 'page_changed' };
        const element = document.querySelector(selector);
        if (!element) return { ok: false, reason: 'element_not_found' };
        if (kind === 'click') { element.click(); return { ok: true }; }
        if (element instanceof HTMLInputElement && element.type === 'password') return { ok: false, reason: 'credential_authority_required' };
        if (!(element instanceof HTMLInputElement || element instanceof HTMLTextAreaElement || element.isContentEditable)) return { ok: false, reason: 'element_not_editable' };
        if (element instanceof HTMLInputElement || element instanceof HTMLTextAreaElement) {
          const setter = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(element), 'value')?.set;
          setter?.call(element, String(value ?? ''));
        } else element.textContent = String(value ?? '');
        element.dispatchEvent(new Event('input', { bubbles: true }));
        element.dispatchEvent(new Event('change', { bubbles: true }));
        return { ok: true };
      },
      args: [selector, kind, String(command.action.value ?? '').slice(0, 100000), tab.url],
    });
    if (!result[0]?.result?.ok) return send({ type: 'denied', request_id: command.request_id, reason: result[0]?.result?.reason || 'action_failed' });
  } else return send({ type: 'denied', request_id: command.request_id, reason: 'unsupported_action' });
  if (!leaseIsLive(lease)) return;
  send({ type: 'action_complete', request_id: command.request_id });
}

function leaseIsLive(lease) {
  return !!lease && active === lease && !lease.revoking && Date.now() < lease.expiresAt;
}

function revokeLease(lease) {
  if (active === lease) return revoke();
}

async function revoke() {
  if (!active) return { ok: true };
  active.revoking = true;
  send({ type: 'revoke' });
  const socket = active.socket;
  clearActive(false);
  socket?.close(1000, 'user revoked tab share');
  return { ok: true };
}

function send(value) {
  const lease = active;
  if (!lease) return false;
  if (value.type !== 'revoke' && Date.now() >= lease.expiresAt) {
    revoke();
    return false;
  }
  if (lease.socket?.readyState === WebSocket.OPEN) {
    lease.socket.send(JSON.stringify(value));
    return true;
  }
  return false;
}

function clearActive(notify = true) {
  if (!active) return;
  if (notify) send({ type: 'revoke' });
  stopPreview(active);
  clearInterval(active.heartbeat);
  clearTimeout(active.reconnectTimer);
  clearTimeout(active.expiryTimer);
  active = null;
  pollHost();
  chrome.action?.setBadgeText({ text: '' });
}

async function tabDeadline(operation) {
  let timer;
  try {
    return await Promise.race([operation, new Promise((_, reject) => {
      timer = setTimeout(() => reject(new Error('Chrome could not verify the tab. Reload the page and choose Connect Chrome.')), 5000);
    })]);
  } finally { clearTimeout(timer); }
}

async function connectActiveSocket(allowChallenge = false) {
  const current = active;
  if (!current || current.revoking || Date.now() >= current.expiresAt) return clearActive(false);
  const selected = await tabDeadline(sharedTab(current));
  if (!selected || selected.id !== current.tabId || !isAllowed(current.profile, selected.url || '')) {
    await revoke();
    throw new Error('The selected tab changed or left the permitted URL scope.');
  }
  const [proof] = await tabDeadline(chrome.scripting.executeScript({
    target: { tabId: current.tabId },
    func: () => location.origin,
  }));
  if (!leaseIsLive(current) || !proof?.documentId || proof.result !== new URL(selected.url).origin) {
    throw new Error('The selected document changed during pairing.');
  }
  let accepted = false;
  const socket = new WebSocket(current.websocketURL, ['vrooli-browser-bridge-v1']);
  current.socket = socket;
  socket.addEventListener('message', event => {
    let message;
    try { message = JSON.parse(event.data); } catch { message = null; }
    if (!accepted || current.socket !== socket) return;
    if (message?.type === 'revoke' || message?.type === 'scope_violation') {
      if (active === current) revoke();
      return;
    }
    if (active !== current) return;
    current.commandQueue = current.commandQueue.then(() => handleCommand(event, current)).catch(async () => {
      if (active === current) await revoke();
    });
  });
  socket.addEventListener('close', () => accepted && onSocketClosed(socket));
  try {
    await new Promise((resolve, reject) => {
      const timeout = setTimeout(() => reject(new Error('Timed out connecting to the Vrooli bridge socket.')), 5000);
      socket.addEventListener('open', () => { clearTimeout(timeout); resolve(); }, { once: true });
      socket.addEventListener('error', () => { clearTimeout(timeout); reject(new Error('Could not connect to the Vrooli bridge socket.')); }, { once: true });
    });
    if (active !== current || current.revoking || Date.now() >= current.expiresAt) {
      socket.close(1000, 'tab share revoked during connection');
      throw new Error('The selected-tab share was revoked before the lease could connect.');
    }
    const reconnect = await new Promise((resolve, reject) => {
      const timeout = setTimeout(() => reject(new Error('Vrooli did not acknowledge the tab lease.')), 5000);
      const confirmLease = event => {
        let message;
        try { message = JSON.parse(event.data); } catch { return; }
        if (message.type === 'lease_accepted') {
          clearTimeout(timeout);
          socket.removeEventListener('message', confirmLease);
          accepted = true;
          resolve(false);
        } else if (message.type === 'reconnect_required' && allowChallenge) {
          clearTimeout(timeout);
          socket.removeEventListener('message', confirmLease);
          current.socket = null;
          socket.close(1000, 'confirm selected document');
          resolve(true);
        } else if (message.type === 'lease_denied' || message.type === 'reconnect_required') {
          clearTimeout(timeout);
          socket.removeEventListener('message', confirmLease);
          reject(new Error('Vrooli denied the selected-tab lease.'));
        }
      };
      socket.addEventListener('message', confirmLease);
      socket.send(JSON.stringify({ type: 'lease', lease_receipt: current.leaseReceipt, tab_id: String(current.tabId), document_id: proof.documentId, origin: proof.result }));
    });
    if (active !== current || current.revoking || Date.now() >= current.expiresAt) {
      socket.close(1000, 'tab share revoked during lease confirmation');
      throw new Error('The selected-tab share was revoked before the lease was confirmed.');
    }
    if (reconnect) return connectActiveSocket();
    current.reconnectAttempts = 0;
    chrome.action?.setBadgeText({ text: 'ON' });
  } catch (error) {
    if (active === current && current.socket === socket) current.socket = null;
    socket.close(1000, 'bridge handshake failed');
    throw error;
  }
}

function onSocketClosed(socket) {
  if (!active || active.socket !== socket || active.revoking) return;
  stopPreview(active);
  active.socket = null;
  chrome.action?.setBadgeText({ text: '…' });
  if (Date.now() >= active.expiresAt || active.reconnectAttempts >= 5) return clearActive(false);
  const delay = Math.min(1000 * 2 ** active.reconnectAttempts, 10000);
  active.reconnectAttempts++;
  active.reconnectTimer = setTimeout(() => {
    connectActiveSocket().catch(() => onReconnectFailed());
  }, delay);
}

function onReconnectFailed() {
  if (!active || active.revoking) return;
  if (active.reconnectAttempts >= 5 || Date.now() >= active.expiresAt) return clearActive(false);
  const delay = Math.min(1000 * 2 ** active.reconnectAttempts, 10000);
  active.reconnectAttempts++;
  active.reconnectTimer = setTimeout(() => connectActiveSocket().catch(onReconnectFailed), delay);
}

function isAllowed(profile, raw) {
  let candidate;
  try { candidate = new URL(raw); } catch { return false; }
  if (!['https:', 'http:'].includes(candidate.protocol) || candidate.username || candidate.password) return false;
  if ((profile.url_deny || []).some(pattern => matches(pattern, candidate))) return false;
  return (profile.url_allow || []).some(pattern => matches(pattern, candidate));
}

function matches(pattern, candidate) {
  const rule = /^(https?):\/\/([^/]+)(\/.*)?$/i.exec(pattern.trim());
  if (!rule || `${rule[1].toLowerCase()}:` !== candidate.protocol) return false;
  if (rule[2] === "*" && (!rule[3] || rule[3] === "/*")) return true;
  // Match BAS origin rules, including explicit ports and scheme-wide grants.
  let allowed;
  try { allowed = new URL(pattern.trim()); } catch { return false; }
  const hostPattern = allowed.hostname.toLowerCase();
  if ((hostPattern !== '*' || /:\d+$/.test(rule[2])) && allowed.port !== candidate.port) return false;
  const host = candidate.hostname.toLowerCase();
  if (hostPattern.startsWith('*.')) {
    const suffix = hostPattern.slice(1);
    if (!host.endsWith(suffix) || host === suffix.slice(1)) return false;
  } else if (hostPattern !== '*' && host !== hostPattern) return false;
  const path = rule[3] || '/*';
  if (path === '/*') return true;
  return candidate.pathname.startsWith(path.endsWith('*') ? path.slice(0, -1) : path);
}

function isLocalOrConfiguredOrigin(raw) {
  try {
    const value = new URL(raw);
    return value.protocol === 'https:' || (value.protocol === 'http:' && ['localhost', '127.0.0.1', '[::1]'].includes(value.hostname));
  } catch { return false; }
}

function safeError(error) { return error instanceof Error ? error.message : 'unknown bridge error'; }

// Opening a new Chrome capture for each frame can repeatedly bring the tab
// forward. Keep one capture per share while the viewer requests frames.
function stopPreview(lease) {
  lease.capturing = false;
  lease.previewFrame = null;
  if (lease.agentTab === true) {
    lease.debuggerReady?.then(target => chrome.debugger.detach(target)).catch(() => {});
    lease.debuggerReady = null;
    return;
  }
  if (chrome.offscreen) chrome.offscreen.closeDocument().catch(() => {});
}

// A newly created background tab has no user activation for tabCapture.
// Keep one attachment per lease. stopPreview also handles revoke during attach.
async function agentScreenshot(lease) {
  const target = { tabId: lease.tabId };
  lease.debuggerReady ??= chrome.debugger.attach(target, '1.3').then(() => target);
  const ready = lease.debuggerReady;
  await ready;
  if (!leaseIsLive(lease) || ready !== lease.debuggerReady) return;
  const { data } = await chrome.debugger.sendCommand(target, 'Page.captureScreenshot', {
    format: 'jpeg', quality: 85, captureBeyondViewport: false,
  });
  if (!leaseIsLive(lease) || ready !== lease.debuggerReady) return;
  const bytes = Uint8Array.from(atob(data), c => c.charCodeAt(0));
  const frame = await createImageBitmap(new Blob([bytes], { type: 'image/jpeg' }));
  try {
    const scale = Math.min(1, 1280 / Math.max(frame.width, frame.height));
    const width = Math.round(frame.width * scale);
    const height = Math.round(frame.height * scale);
    let encoded = data;
    if (scale < 1) {
      const canvas = new OffscreenCanvas(width, height);
      canvas.getContext('2d').drawImage(frame, 0, 0, width, height);
      const blob = await canvas.convertToBlob({ type: 'image/jpeg', quality: 0.72 });
      const jpeg = new Uint8Array(await blob.arrayBuffer());
      let binary = '';
      for (let i = 0; i < jpeg.length; i += 32768) {
        binary += String.fromCharCode(...jpeg.subarray(i, i + 32768));
      }
      encoded = btoa(binary);
    }
    if (encoded.length > 1398100) return;
    return { data: encoded, width, height, media_type: 'image/jpeg', captured_at: new Date().toISOString() };
  } finally {
    frame.close();
  }
}

// A window screenshot can race a tab switch. Bind capture to the approved ID.
async function preview(requestId, lease) {
  if (!lease.profile.view) return send({ type: 'denied', request_id: requestId, reason: 'view_disabled' });
  const selected = async () => {
    const tab = await sharedTab(lease);
    if (!leaseIsLive(lease) || tab?.id !== lease.tabId || tab.pendingUrl || !isAllowed(lease.profile, tab.url || '')) return null;
    return tab.url;
  };
  const url = await selected();
  if (!url) return revokeLease(lease);
  // A redirect can commit between any two awaits. Discard its predecessor's
  // pixels and document binding, but keep the same approved capture stream.
  const stillCurrent = async () => {
    const latest = await selected();
    if (!latest) { revokeLease(lease); return false; }
    if (latest === url) return true;
    lease.previewFrame = null;
    send({ type: 'error', request_id: requestId, error: 'page_changed' });
    return false;
  };
  try {
    if (lease.agentTab !== true && !await chrome.offscreen.hasDocument()) {
      lease.capturing = false;
      await chrome.offscreen.createDocument({
        url: 'preview.html', reasons: ['USER_MEDIA'], justification: 'Show an approved snapshot of the shared tab in the run pane.',
      });
    }
    if (!await stillCurrent()) return;
    const [proof] = await chrome.scripting.executeScript({
      target: { tabId: lease.tabId },
      func: () => ({ origin: location.origin, pageWidth: innerWidth, pageHeight: innerHeight }),
    });
    if (!leaseIsLive(lease)) return;
    if (!proof?.documentId || proof.result?.origin !== new URL(url).origin) throw new Error('Page changed');
    // Video encoders round dimensions independently of the CSS viewport.
    // Compare the live page against its captured CSS size, never the JPEG ratio.
    const { pageWidth, pageHeight } = proof.result;
    if (!(pageWidth > 0 && pageHeight > 0)) throw new Error('Page has no viewport');
    let screenshot;
    if (lease.agentTab === true) {
      screenshot = await agentScreenshot(lease);
      if (!leaseIsLive(lease)) return;
      const [current] = await chrome.scripting.executeScript({
        target: { tabId: lease.tabId, documentIds: [proof.documentId] },
        func: () => location.href,
      });
      if (current?.documentId !== proof.documentId || current.result !== url) throw new Error('Page changed');
    } else {
      const streamId = lease.capturing ? undefined :
        await chrome.tabCapture.getMediaStreamId({ targetTabId: lease.tabId });
      if (!leaseIsLive(lease)) return;
      screenshot = await chrome.runtime.sendMessage({
        type: 'TAB_SNAPSHOT', streamId, sessionId: lease.sessionId, expiresAt: lease.expiresAt,
      });
    }
    if (!screenshot?.data) throw new Error('No frame');
    lease.capturing = true;
    if (!await stillCurrent()) return;
    lease.previewFrame = { documentId: proof.documentId, pageWidth, pageHeight, url, width: screenshot.width, height: screenshot.height };
    send({ type: 'previewed', request_id: requestId, selected_tab: { url, screenshot, preview_source: [proof.documentId, pageWidth, pageHeight].join("/") } });
  } catch {
    if (leaseIsLive(lease)) {
      if (!await stillCurrent()) return;
      stopPreview(lease);
      send({ type: 'error', request_id: requestId, error: 'preview_unavailable' });
    }
  }
}
