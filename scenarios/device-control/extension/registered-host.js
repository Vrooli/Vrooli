// The user can remember a loopback Web Console. Only its authenticated poll
// may open a new dedicated tab. Existing tabs always need a separate gesture.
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
  await forgetReturn();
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

// Chrome clears extension session storage on reload and can renumber groups
// after restart. Resolve the visual destination before choosing a window.
// Group metadata never grants access to its members.
const agentGroupStyle = { title: 'Vrooli', color: 'cyan' };

async function createAgentTab(url) {
  const groups = await tabDeadline(chrome.tabGroups.query(agentGroupStyle));
  // Legacy installations may have duplicates. Pick consistently without
  // moving, closing or inspecting any of their existing tabs.
  const group = groups.filter(g => !g.shared && g.id >= 0 && g.windowId >= 0)
    .sort((a, b) => a.id - b.id)[0];
  const created = await tabDeadline(chrome.tabs.create({
    url, active: false, ...(group ? { windowId: group.windowId } : {}),
  }));
  if (!Number.isInteger(created.id) || created.incognito || created.active) throw new Error();
  const groupId = await tabDeadline(chrome.tabs.group({
    tabIds: [created.id], ...(group ? { groupId: group.id } : {}),
  }));
  if (!Number.isInteger(groupId) || groupId < 0 || (group && groupId !== group.id)) throw new Error();
  if (!group) await tabDeadline(chrome.tabGroups.update(groupId, agentGroupStyle));
  return { created, groupId };
}

async function deliverRequest(request, host) {
  if (await recordingInProgress()) return;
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
    const { created, groupId } = await createAgentTab(url);
    const pending = await pendingRequest();
    if (!pending?.fromHost || pending.code !== request.pairing_code) throw new Error();
    for (let i = 0; i < 80; i++) {
      const tab = await tabDeadline(chrome.tabs.get(created.id));
      if (tab.groupId !== groupId || tab.active || tab.incognito) throw new Error();
      if (tab.url === url && !tab.pendingUrl) {
        await pairSelectedTab({ prepared: true, source: host.source, origin: pending.origin,
          pairingCode: pending.code, expiresAt: pending.expiresAt, background: true,
          acrossSites: true, tabId: created.id, tabURL: url },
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
  if (!lease || lease.site) return;
  const needed = lease.agentTab ? agentPermissions : { origins: agentPermissions.origins };
  if (!await chrome.permissions.contains(needed).catch(() => false)) await revokeLease(lease);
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
      if (active || pending?.expiresAt > Date.now() || await recordingInProgress()) { retry = false; return; }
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
        if (request?.destination === 'resume') {
          // Wake after releasing the host poll lock.
          setTimeout(() => checkReturn(host.source, request.request_id), 0);
        } else await deliverRequest(request, host);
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
