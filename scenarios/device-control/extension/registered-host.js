// The user can remember a loopback Web Console. Its authenticated poll may
// open a new dedicated tab. tabGroups and site access are required manifest
// permissions, so this needs no Chrome permission prompt. An existing tab is
// still only shared through the tab the owner confirms.
const HOST_ALARM = 'host-poll';
const HOST_ORIGINS = ['http://127.0.0.1/*', 'http://localhost/*'];
let pollController;
// Older hosts reject unknown JSON fields. Negotiate per registration and
// drop the opt-in on downgrade or when the worker is restarted.
let inventoryHostToken;
let waitingForRequest = false;
let reloadScheduled = false;
let retryTimer;
let retryDelay = 1000;

function validHost(host) {
  return localOrigin(host?.source) && localOrigin(host.api) &&
    typeof host.token === 'string' && /^[a-f0-9]{64}$/.test(host.token);
}

function hostPost(host, action, signal, fields = {}) {
  return fetch(host.api + '/api/v1/browser/hosts/' + action, {
    method: 'POST', credentials: 'omit', redirect: 'error', cache: 'no-store',
    headers: { 'Content-Type': 'text/plain' },
    body: JSON.stringify({ token: host.token, ...fields }), signal,
  });
}

async function forgetHost(host) {
  await forgetReturn();
  clearTimeout(retryTimer);
  reloadScheduled = false;
  pollController?.abort("forgotten");
  await chrome.storage.local.remove(['host', 'reloadRequestId', 'studioReload']);
  await chrome.alarms.clear(HOST_ALARM);
  const pending = await pendingRequest();
  if (pending?.fromHost && pending.source === host.source) await clearPending();
}

const agentPermissions = { permissions: ['tabGroups'], origins: ['http://*/*', 'https://*/*'] };

async function changeHost(message) {
  const { host } = await chrome.storage.local.get('host');
  if (message.type === 'SET_AGENT_TABS') {
    if (typeof message.source !== 'string' || typeof message.enabled !== 'boolean' ||
        (message.enabled && !await chrome.permissions.contains(agentPermissions))) return { ok: false };
    const matched = validHost(host) && !host.registering && host.source === message.source;
    const pending = await pendingRequest();
    const localPending = Boolean(pending && !pending.fromHost && pending.source === message.source);
    if (!matched && !localPending) return { ok: false };
    if (matched) {
      pollController?.abort();
      await chrome.storage.local.set({ host: { ...host, agentTabs: message.enabled }, agentTabsAllowed: message.enabled });
      // A local setup offer otherwise blocks the first remote poll until expiry.
      if (message.enabled && pending?.source === host.source && !pending.fromHost) await clearPending();
      if (!message.enabled && active?.agentTab) await revoke();
    } else {
      // Device Control can use the same extension-wide opt-in without a host.
      await chrome.storage.local.set({ agentTabsAllowed: message.enabled });
    }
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
  await chrome.storage.local.set({ host: next, ...(message.agentTabs === true ? { agentTabsAllowed: true } : {}) });
  delete pending.registrationCode;
  if (pending.registrationOnly || next.agentTabs) await clearPending();
  else await chrome.storage.session.set({ pending });
  return { ok: true };
}

// Chrome clears extension session storage on reload and can renumber groups
// after restart. Resolve the visual destination before choosing a window.
// Group metadata never grants access to its members.
const agentGroupStyle = { title: 'Vrooli', color: 'cyan' };

// Dedicated agent tabs are bookkept across worker restarts so they can be
// reused and eventually retired. Only tabs this extension created are tracked;
// group membership alone never makes a tab eligible. A focused, pinned or
// handed-off tab is removed from this registry and belongs to the person.
const agentTabStoreKey = 'agentTabs';
const agentTabSweepAlarm = 'agent-tab-retention';
const agentTabRetention = {
  maxIdle: 4,
  idleMs: 24 * 60 * 60 * 1000,
  leasedGraceMs: 2 * 60 * 1000,
  sweepMinutes: 60,
};
let agentTabBookkeeping = Promise.resolve();

function withAgentTabs(operation) {
  const run = agentTabBookkeeping.then(async () => {
    const stored = await chrome.storage.local.get(agentTabStoreKey);
    const raw = stored?.[agentTabStoreKey];
    const tabs = raw && typeof raw === 'object' && !Array.isArray(raw) ? raw : {};
    const changed = await operation(tabs);
    if (changed !== false) await chrome.storage.local.set({ [agentTabStoreKey]: tabs });
    return tabs;
  });
  agentTabBookkeeping = run.catch(() => {});
  return run;
}

function agentTabEntry(tabId) {
  return Number.isInteger(tabId) ? String(tabId) : null;
}

function scheduleAgentTabSweep() {
  try {
    const when = Date.now() + agentTabRetention.sweepMinutes * 60 * 1000;
    void chrome.alarms.create(agentTabSweepAlarm, { when, periodInMinutes: agentTabRetention.sweepMinutes });
  } catch { /* Chrome may not allow alarms during teardown. */ }
}

async function trackAgentTab(tabId, groupId, source, expiresAt) {
  const key = agentTabEntry(tabId);
  if (!key || !Number.isInteger(groupId) || groupId < 0) return;
  const now = Date.now();
  await withAgentTabs(tabs => {
    tabs[key] = {
      tabId, groupId,
      source: typeof source === 'string' && localOrigin(source) ? source : undefined,
      state: 'pending', createdAt: now, lastUsedAt: now,
      expiresAt: Number.isFinite(expiresAt) && expiresAt > now ? expiresAt : now + 5 * 60 * 1000,
    };
  });
  scheduleAgentTabSweep();
}

async function markAgentTabLeased(tabId, groupId, source) {
  const key = agentTabEntry(tabId);
  if (!key) return;
  const now = Date.now();
  await withAgentTabs(tabs => {
    const previous = tabs[key] || {};
    tabs[key] = {
      ...previous, tabId,
      groupId: Number.isInteger(groupId) && groupId >= 0 ? groupId : previous.groupId,
      source: typeof source === 'string' && localOrigin(source) ? source : previous.source,
      state: 'leased', lastUsedAt: now,
      expiresAt: undefined,
    };
  });
  scheduleAgentTabSweep();
}

async function touchAgentTabLease(tabId) {
  const key = agentTabEntry(tabId);
  if (!key) return;
  await withAgentTabs(tabs => {
    if (!tabs[key] || tabs[key].state !== 'leased') return false;
    tabs[key].lastUsedAt = Date.now();
  });
}

async function forgetAgentTab(tabId) {
  const key = agentTabEntry(tabId);
  if (!key) return;
  await withAgentTabs(tabs => {
    if (!(key in tabs)) return false;
    delete tabs[key];
  });
}

async function markAgentTabIdle(tabId) {
  const key = agentTabEntry(tabId);
  if (!key) return;
  const now = Date.now();
  await withAgentTabs(tabs => {
    const current = tabs[key];
    if (!current || current.state !== 'leased' && current.state !== 'pending') return false;
    tabs[key] = { ...current, state: 'idle', idleSince: now, lastUsedAt: now, expiresAt: undefined };
  });
  scheduleAgentTabSweep();
}

// Remove a tab from extension bookkeeping when ownership moved to the person.
// The tab is deliberately left open and is never closed or reused by the agent.
async function releaseAgentTabToOwner(tabId) {
  await forgetAgentTab(tabId);
}

function agentTabSafeToManage(tab, entry) {
  return Boolean(tab && entry && tab.id === entry.tabId && !tab.active && !tab.pinned && !tab.incognito &&
    Number.isInteger(entry.groupId) && entry.groupId >= 0 && tab.groupId === entry.groupId &&
    active?.tabId !== tab.id);
}

// Sweep pending requests that expired, idle tabs beyond the small retention
// window, and leases orphaned by a service-worker restart. Never touch a tab
// the person focused, pinned or took over.
async function sweepAgentTabs() {
  const now = Date.now();
  const toRemove = [];
  await withAgentTabs(async tabs => {
    let changed = false;
    const idle = [];
    for (const [key, entry] of Object.entries(tabs)) {
      const tabId = Number.isInteger(entry?.tabId) ? entry.tabId : Number(key);
      const tab = Number.isInteger(tabId) ? await chrome.tabs.get(tabId).catch(() => null) : null;
      if (!tab || tab.id !== tabId) {
        delete tabs[key];
        changed = true;
        continue;
      }
      if (entry.state === 'leased') {
        const live = active?.agentTab && (active.tabId === tabId || active.rootTabId === tabId);
        if (live) continue;
        if (now - (entry.lastUsedAt || 0) < agentTabRetention.leasedGraceMs) continue;
        entry.state = 'idle';
        entry.idleSince = entry.lastUsedAt || now;
        delete entry.expiresAt;
        changed = true;
      }
      if (!agentTabSafeToManage(tab, entry)) {
        // Ownership moved to the person or the tab left the managed group.
        delete tabs[key];
        changed = true;
        continue;
      }
      if (entry.protected) {
        delete tabs[key];
        changed = true;
        continue;
      }
      if (entry.state === 'pending') {
        if (Number.isFinite(entry.expiresAt) && entry.expiresAt <= now) {
          toRemove.push({ tab, key, entry });
          delete tabs[key];
          changed = true;
        }
        continue;
      }
      if (entry.state === 'idle') {
        const since = Number.isFinite(entry.idleSince) ? entry.idleSince : (entry.lastUsedAt || entry.createdAt || 0);
        if (!Number.isFinite(entry.idleSince)) { entry.idleSince = since; changed = true; }
        if (since + agentTabRetention.idleMs <= now) {
          toRemove.push({ tab, key, entry });
          delete tabs[key];
          changed = true;
          continue;
        }
        idle.push({ key, entry, tab, since });
      }
    }
    idle.sort((a, b) => b.since - a.since);
    for (const candidate of idle.slice(agentTabRetention.maxIdle)) {
      toRemove.push(candidate);
      delete tabs[candidate.key];
      changed = true;
    }
    return changed;
  });
  for (const candidate of toRemove) {
    await chrome.tabs.remove(candidate.tab.id).catch(() => {});
  }
}

// Claim one untouched background tab this extension created earlier. It is
// navigated to the fresh handoff page before a new lease can pair, so no page
// content or references from the previous run cross into the new run.
async function claimReusableAgentTab(source, expiresAt) {
  let claimed;
  const now = Date.now();
  await withAgentTabs(async tabs => {
    const candidates = [];
    for (const [key, entry] of Object.entries(tabs)) {
      if (!entry || entry.state !== 'idle' || entry.protected) continue;
      if (!Number.isInteger(entry.tabId)) continue;
      candidates.push({ key, entry });
    }
    candidates.sort((a, b) => {
      const aSource = a.entry.source === source ? 1 : 0;
      const bSource = b.entry.source === source ? 1 : 0;
      if (aSource !== bSource) return bSource - aSource;
      return (b.entry.lastUsedAt || b.entry.createdAt || 0) - (a.entry.lastUsedAt || a.entry.createdAt || 0);
    });
    for (const { key, entry } of candidates) {
      const tab = await chrome.tabs.get(entry.tabId).catch(() => null);
      if (!agentTabSafeToManage(tab, entry)) {
        delete tabs[key];
        continue;
      }
      entry.state = 'pending';
      entry.lastUsedAt = now;
      entry.expiresAt = Number.isFinite(expiresAt) && expiresAt > now ? expiresAt : now + 5 * 60 * 1000;
      claimed = { tabId: entry.tabId, groupId: entry.groupId };
      return true;
    }
    return false;
  });
  if (claimed) scheduleAgentTabSweep();
  return claimed || null;
}

async function waitForAgentTab(tabId, groupId, url) {
  for (let i = 0; i < 250; i++) {
    const tab = await tabDeadline(chrome.tabs.get(tabId));
    if (tab.groupId !== groupId || tab.active || tab.incognito) throw new Error();
    if (tab.url === url && !tab.pendingUrl) return tab;
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  throw new Error();
}

async function openAgentTabForPairing(url, source, expiresAt) {
  const reused = await claimReusableAgentTab(source, expiresAt).catch(() => null);
  if (reused) {
    try {
      await tabDeadline(chrome.tabs.update(reused.tabId, { url }));
      await waitForAgentTab(reused.tabId, reused.groupId, url);
      return { created: { id: reused.tabId }, groupId: reused.groupId, reused: true };
    } catch {
      await markAgentTabIdle(reused.tabId).catch(() => {});
    }
  }
  return createAgentTab(url, source, expiresAt);
}

const pendingTabKey = 'pendingTabs';
const pendingShareKey = 'pendingShare';

function pendingKey(source, requestId) {
  return source + '|' + requestId;
}

async function readPendingTabs() {
  const stored = await chrome.storage.session.get(pendingTabKey);
  const tabs = stored?.[pendingTabKey] && typeof stored[pendingTabKey] === 'object' ? stored[pendingTabKey] : {};
  const now = Date.now();
  let changed = false;
  for (const [key, entry] of Object.entries(tabs)) {
    if (!entry || !(entry.expiresAt > now)) {
      delete tabs[key];
      changed = true;
    }
  }
  if (changed) await chrome.storage.session.set({ [pendingTabKey]: tabs });
  return tabs;
}

async function pendingTabFor(source, requestId, allowFallback = false) {
  const tabs = await readPendingTabs();
  const exact = tabs[pendingKey(source, requestId)];
  if (exact || !allowFallback) return exact;
  const matches = Object.values(tabs).filter(entry => entry?.source === source);
  return matches.length === 1 ? matches[0] : undefined;
}

async function savePendingTab(host, requestId, tabId, groupId, destination, expiresAt) {
  const tabs = await readPendingTabs();
  const expiry = Number.isFinite(expiresAt) && expiresAt > Date.now() ? expiresAt : Date.now() + 8 * 3600 * 1000;
  tabs[pendingKey(host.source, requestId)] = {
    source: host.source, requestId, tabId,
    groupId: Number.isInteger(groupId) ? groupId : null,
    destination, expiresAt: expiry,
  };
  await chrome.storage.session.set({ [pendingTabKey]: tabs });
}

async function removePendingTab(source, requestId) {
  const tabs = await readPendingTabs();
  const key = pendingKey(source, requestId);
  if (!(key in tabs)) return;
  delete tabs[key];
  await chrome.storage.session.set({ [pendingTabKey]: tabs });
}

async function removePendingTabByTabId(tabId) {
  const tabs = await readPendingTabs();
  let changed = false;
  for (const [key, entry] of Object.entries(tabs)) {
    if (entry?.tabId === tabId) {
      delete tabs[key];
      changed = true;
    }
  }
  if (changed) await chrome.storage.session.set({ [pendingTabKey]: tabs });
}

async function sendPendingReady(host, requestId) {
  if (!validHost(host)) return;
  await hostPost(host, 'pending', AbortSignal.timeout(4000), { request_id: requestId }).catch(() => null);
}

// Report the safe-to-display open tabs for an existing-tab request. The owner
// picks one in Web Console; nothing is shared until they choose.
async function reportTabs(host, requestId) {
  try {
    const tabs = await tabDeadline(chrome.tabs.query({}));
    const list = [];
    for (const tab of tabs) {
      if (!Number.isInteger(tab.id) || tab.incognito || !tab.url || !/^https?:\/\//i.test(tab.url) || credentialAddress(tab.url)) continue;
      // Chrome already resolved each tab's icon. Pass it through when it is a
      // loadable URL (data: or http(s):) so Web Console shows the real favicon
      // without a third-party lookup. Fall back to the page URL's icon in the UI.
      const icon = typeof tab.favIconUrl === 'string' && /^(data:image\/|https?:)/i.test(tab.favIconUrl)
        ? tab.favIconUrl.slice(0, 4096) : '';
      list.push({ id: tab.id, title: String(tab.title || '').slice(0, 200), url: tab.url.slice(0, 2048), active: tab.active === true,
        ...(icon ? { fav_icon: icon } : {}) });
      if (list.length >= 500) break;
    }
    await hostPost(host, 'tabs', AbortSignal.timeout(4000), { request_id: requestId, tabs: list }).catch(() => null);
  } catch {
    // Host offline; the popup path still works.
  }
}

// Share the exact tab the owner selected remotely. Mirrors pendingShareTab but
// takes the tab id from the authenticated host request rather than a popup.
// The owner explicitly chose a listed tab to close in Web Console. Close only
// the exact non-incognito HTTP(S) tab currently on the safe list.
async function closeRequestedTab(request) {
  if (!Number.isInteger(request.tab_id) || request.tab_id <= 0) return;
  const tab = await chrome.tabs.get(request.tab_id).catch(() => null);
  if (!tab || tab.id !== request.tab_id || tab.incognito || !tab.url ||
      !/^https?:\/\//i.test(tab.url) || credentialAddress(tab.url)) return;
  await chrome.tabs.remove(tab.id).catch(() => {});
}

async function deliverRemoteShare(request, host) {
  if (!Number.isInteger(request.tab_id)) return;
  if (active || pairing || await recordingInProgress()) return;
  const tab = await chrome.tabs.get(request.tab_id).catch(() => null);
  if (!tab || tab.incognito || tab.id !== request.tab_id || !tab.url || !/^https?:\/\//i.test(tab.url) || credentialAddress(tab.url)) return;
  // The remote owner watches their own tab at once. Device Control minted a
  // one-time studio code for this exact tab, so the extension pairs it directly
  // and streams it to the owner with no agent run and no second permission.
  // The owner drives this tab like their own browser, so the session follows
  // the grant across sites instead of being pinned to the starting origin.
  if (typeof request.studio_code === 'string' && request.studio_code.startsWith('studio-') && typeof request.studio_origin === 'string' && localOrigin(request.studio_origin)) {
    try {
      await pairSelectedTab({
        prepared: false, origin: request.studio_origin, pairingCode: request.studio_code,
        tabId: tab.id, tabURL: tab.url, background: true, acrossSites: true,
      }, lease => {
        if (lease.sessionId === request.studio_id) lease.studioID = lease.sessionId;
      });
      await chrome.action.setBadgeText({ text: 'ON' }).catch(() => {});
      return;
    } catch {
      // The owner's own view is unavailable; fall back to the agent-ready
      // pending share so the tab is never stranded with no path at all.
      clearActive();
    }
  }
  const parsed = Date.parse(request.expires_at);
  const expiresAt = Number.isFinite(parsed) && parsed > Date.now() ? parsed : Date.now() + 8 * 3600 * 1000;
  await savePendingTab(host, request.request_id, tab.id, null, 'existing', expiresAt);
  await chrome.action.setBadgeText({ text: '' }).catch(() => {});
  await sendPendingReady(host, request.request_id);
}

async function deliverPending(request, host) {
  if (request.destination === 'existing') {
    const parsed = Date.parse(request.expires_at);
    await chrome.storage.session.set({
      [pendingShareKey]: {
        source: host.source,
        requestId: request.request_id,
        expiresAt: Number.isFinite(parsed) && parsed > Date.now() ? parsed : Date.now() + 8 * 3600 * 1000,
        fromHost: true,
      },
    });
    await chrome.action.setBadgeText({ text: '?' }).catch(() => {});
    return;
  }
  const existing = await pendingTabFor(host.source, request.request_id);
  if (existing) {
    const tab = await chrome.tabs.get(existing.tabId).catch(() => null);
    if (tab && !tab.incognito) {
      await sendPendingReady(host, request.request_id);
      return;
    }
    await removePendingTab(host.source, request.request_id);
  }
  const url = request.destination === 'google-cloud'
    ? 'https://console.cloud.google.com/auth/overview'
    : host.source + '/chrome-tab.html#agent';
  try {
    const { created, groupId } = await openAgentTabForPairing(url, host.source, Date.parse(request.expires_at));
    const expiry = Date.parse(request.expires_at);
    await savePendingTab(host, request.request_id, created.id, groupId, request.destination, expiry);
    await sendPendingReady(host, request.request_id);
  } catch {
    // No authority is granted until an agent pairs this tab. The host UI can
    // retry without leaving a torn pairing request behind.
  }
}

async function reusePendingTab(request, host, pending) {
  const pairing = await pendingRequest();
  if (!pairing?.fromHost || pairing.code !== request.pairing_code) return false;
  const tab = await chrome.tabs.get(pending.tabId).catch(() => null);
  if (!tab || tab.incognito || !tab.url || !/^https?:\/\//i.test(tab.url) || credentialAddress(tab.url)) {
    await removePendingTab(pending.source || host.source, pending.requestId);
    return false;
  }
  const groupId = Number.isInteger(pending.groupId) && tab.groupId === pending.groupId ? pending.groupId : undefined;
  let lease;
  try {
    await pairSelectedTab({
      prepared: true, source: host.source, origin: pairing.origin, pairingCode: pairing.code,
      expiresAt: pairing.expiresAt, background: true, acrossSites: true,
      tabId: tab.id, tabURL: tab.url,
    }, created => {
      lease = created;
      created.host = host;
    }, groupId);
  } catch {
    if (lease && active === lease) await revoke();
    await clearPending();
    await removePendingTab(pending.source || host.source, pending.requestId);
    return false;
  }
  if (!leaseIsLive(lease)) return false;
  lease.host = host;
  await confirmAgentTab(lease);
  await removePendingTab(pending.source || host.source, pending.requestId);
  return true;
}

async function pendingShareTab(message) {
  const { [pendingShareKey]: pendingShare } = await chrome.storage.session.get(pendingShareKey);
  if (!pendingShare || !(pendingShare.expiresAt > Date.now())) {
    return { ok: false, error: 'This share request expired. Choose Connect an existing tab again.' };
  }
  if (active || pairing || await recordingInProgress()) {
    return { ok: false, error: 'Finish the current tab share or recording first.' };
  }
  const tab = await chrome.tabs.get(message.tabId).catch(() => null);
  if (!tab || tab.incognito || tab.id !== message.tabId || !tab.url || !/^https?:\/\//i.test(tab.url) || credentialAddress(tab.url)) {
    return { ok: false, error: 'Open a website in this tab first.' };
  }
  const { host } = await chrome.storage.local.get('host');
  if (!validHost(host) || host.source !== pendingShare.source) {
    return { ok: false, error: 'Open the conversation in Web Console and try again.' };
  }
  await savePendingTab(host, pendingShare.requestId, tab.id, null, 'existing', pendingShare.expiresAt);
  await chrome.storage.session.remove(pendingShareKey);
  await chrome.action.setBadgeText({ text: '' }).catch(() => {});
  await sendPendingReady(host, pendingShare.requestId);
  return { ok: true };
}

async function createAgentTab(url, source, expiresAt) {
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
  await trackAgentTab(created.id, groupId, source, expiresAt).catch(() => {});
  return { created, groupId };
}

async function popupPreferences() {
  const saved = await chrome.storage.local.get(['showPointer', 'closeAgentTabs', 'background']);
  return { showPointer: saved.showPointer !== false, closeAgentTabs: saved.closeAgentTabs === true, background: saved.background !== false };
}

async function deliverRequest(request, host) {
  if (typeof request?.request_id !== 'string' || !/^[!-~]{1,128}$/.test(request.request_id) ||
      !['google-cloud', 'new-tab', 'existing', 'agent-tab', 'reload-extension', 'open-extension', 'preference', 'shared-tab', 'share-tab', 'close-tab'].includes(request.destination)) return;
  if (request.destination === 'open-extension') {
    const { reason, popup_state } = await (request.popup_command !== undefined
      ? inlinePopup(request, host)
      : openExtensionPopup(request.extension_id, request.studio_id).then(reason => ({ reason })))
      .catch(() => ({ reason: 'popup_unavailable' }));
    await hostPost(host, 'ack', AbortSignal.timeout(4000), {
      request_id: request.request_id, outcome: reason ? 'refused' : 'accepted', reason, popup_state,
    });
    return;
  }
  if (request.destination === 'reload-extension') return reloadFromHost(request, host);
  if (await recordingInProgress()) return;
  if (request.destination === 'preference') {
    const { key, value } = request.preference || {};
    if (!['showPointer', 'closeAgentTabs', 'background'].includes(key) || typeof value !== 'boolean') return;
    await chrome.storage.local.set({ [key]: value });
    const preferences = await popupPreferences();
    await hostPost(host, 'ack', AbortSignal.timeout(4000),
      { request_id: request.request_id, outcome: 'accepted', preferences });
    return;
  }
  if (request.destination === 'shared-tab') {
    // A shared tab is never a disposable agent tab. Pin the exact lease and
    // site selected by the owner, and never substitute another tab on failure.
    const lease = active;
    if (!lease?.studioID || request.studio_id !== lease.studioID || !leaseIsLive(lease) ||
        pairing || await pendingRequest() || !leaseIsLive(lease)) return;
    const tab = await sharedTab(lease);
    if (!tab || tab.pendingUrl || credentialAddress(tab.url) || !leaseIsLive(lease)) return;
    const prepared = await prepare(request, host.source, true);
    if (!prepared.ok) return;
    if (!leaseIsLive(lease) || lease.currentURL !== tab.url) { await clearPending(); return; }
    await revoke();
    try {
      const current = await chrome.tabs.get(tab.id);
      if (!current || current.incognito || current.url !== tab.url || current.pendingUrl) throw new BridgeError('Tab changed');
      await pairSelectedTab({
        prepared: true, source: host.source, origin: request.bridge_origin, pairingCode: request.pairing_code,
        expiresAt: Date.parse(request.expires_at), background: true, acrossSites: false,
        tabId: tab.id, tabURL: tab.url,
      }, created => { created.host = host; created.sharedAgent = true; });
      if (active?.sharedAgent) await confirmAgentTab(active);
    } catch {
      if (active?.sharedAgent) await revoke();
      await clearPending();
    }
    return;
  }
  // Starting a share or a controlled tab replaces the owner's own current
  // selection: the newest owner request wins. Only an agent-owned tab is
  // protected from displacement. Listing and closing never displace.
  if (active && !active.agentTab && request.destination !== 'existing' && request.destination !== 'close-tab') await revoke();
  if (request.destination === 'existing') {
    // Enumerate open tabs so the owner can select one in Web Console instead of
    // the extension popup. The host poll keeps running for their choice.
    await reportTabs(host, request.request_id);
  }
  if (request.destination === 'share-tab') {
    // The owner picked one tab in Web Console. Share exactly that tab; no
    // popup click and no pairing material are involved.
    await deliverRemoteShare(request, host);
    return;
  }
  if (request.destination === 'close-tab') {
    await closeRequestedTab(request);
    return;
  }
  if (await pendingRequest()) return;
  const dedicated = host.agentTabs === true && await chrome.permissions.contains(agentPermissions);
  if (request.pending) {
    if (request.destination === 'agent-tab' && !dedicated) return;
    await deliverPending(request, host);
    return;
  }
  if (request.destination === 'agent-tab' && !dedicated) return;
  const pending = request.destination === 'existing' ? null : await pendingTabFor(host.source, request.request_id, request.destination === 'agent-tab');
  const result = await prepare(request, host.source, true);
  if (!result.ok) return;
  if (request.destination === 'existing') return;
  if (pending && await reusePendingTab(request, host, pending)) return;
  const url = request.destination === 'google-cloud'
    ? 'https://console.cloud.google.com/auth/overview' : host.source + '/chrome-tab.html' + (dedicated ? '#agent' : '');
  if (!dedicated) {
    await chrome.tabs.create({ url });
    return;
  }
  // Only the authenticated host poll reaches here, under the worker lock.
  // Never adopt a tab by title, group membership, active window or caller ID.
  let openedTabId;
  try {
    const { created, groupId } = await openAgentTabForPairing(url, host.source, Date.parse(request.expires_at));
    openedTabId = created.id;
    const pending = await pendingRequest();
    if (!pending?.fromHost || pending.code !== request.pairing_code) throw new Error();
    for (let i = 0; i < 250; i++) {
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
    if (openedTabId && active?.tabId !== openedTabId) {
      await chrome.tabs.remove(openedTabId).catch(() => {});
      await forgetAgentTab(openedTabId).catch(() => {});
    }
    if (active?.agentTab) await revoke();
    await clearPending();
    lastFailure = 'Could not open an agent tab. Retry in Web Console.';
  }
}

// Reconfirm after a Web Console restart. The registration never leaves the
// extension's loopback endpoint. A forgotten host ends the dedicated lease.
async function confirmAgentTab(lease) {
  if (!leaseIsLive(lease) || !lease.host) return;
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
// A caller that wakes the worker while an existing long poll is running awaits
// that same poll instead of returning before its response is delivered.
let pollPromise, popupPollLease;
function pollHost(restore = false) {
  if (pollController) {
    if (popupPollLease && popupPollLease !== active) pollController.abort();
    return pollPromise || Promise.resolve();
  }
  pollPromise = pollHostRun(restore).finally(() => { pollPromise = undefined; });
  return pollPromise;
}

async function pollHostRun(restore = false) {
  const controller = new AbortController();
  pollController = controller;
  clearTimeout(retryTimer);
  let retry = true;
  let healthy = false;
  const deadline = setTimeout(() => controller.abort(), 25000);
  try {
    const { host, studioReload, reloadRequestId: idleReload } = await chrome.storage.local.get(['host', 'studioReload', 'reloadRequestId']);
    let reloadRequestId = idleReload;
    if (studioReload) {
      if (busy) return;
      busy = true;
      try {
        reloadRequestId = await resumeStudioReload(host, studioReload);
      } catch {
        reloadRequestId = undefined;
        lastFailure = 'Chrome could not restore the previous share. Select the tab again in Web Console.';
      } finally { busy = false; }
    }
    if (!validHost(host)) { retry = false; return; }
    if (restore) await chrome.alarms.create(HOST_ALARM, { periodInMinutes: 1 });
    if (!await chrome.permissions.contains({ origins: HOST_ORIGINS })) return;
    // Only a waiting poll advertises availability. Registration must work
    // while the original one-time local request is still awaiting approval.
    if (!host.registering) {
      const { pending } = await chrome.storage.session.get('pending');
      // An owner-selected tab is the owner's to replace, so it must not hide the
      // host. Keep polling so Web Console still sees the browser online and can
      // send the next request. An agent lease has a separate popup-only
      // poll that cannot displace a run or receive queued launches.
      if (active?.sharedAgent || active?.agentTab) {
        if (active.host?.token !== host.token || !leaseIsLive(active)) { retry = false; return; }
        popupPollLease = active;
      }
      if ((pending?.expiresAt > Date.now() && !pending.fromHost) || await recordingInProgress()) { retry = false; return; }
      if (busy) return;
      waitingForRequest = !popupPollLease;
    }
    const enabled = !popupPollLease && !host.registering && host.agentTabs === true && await chrome.permissions.contains(agentPermissions);
    const response = await hostPost(host, host.registering ? 'register' : 'poll', controller.signal,
      { ...bridgeHostContract(), ...(inventoryHostToken === host.token ? await bridgeHostInventory() : {}), ...(popupPollLease ? { session_id: popupPollLease.sessionId } : active?.studioID && { studio_id: active.studioID }), preferences: await popupPreferences(), ...(enabled ? { agent_tabs: true } : {}),
        ...(typeof reloadRequestId === 'string' && reloadRequestId ? { reload_request_id: reloadRequestId } : {}) });
    inventoryHostToken = response.ok && response.headers?.get('X-Vrooli-Host-Inventory') === '1' ? host.token : undefined;
    if (reloadRequestId && response.ok) await chrome.storage.local.remove('reloadRequestId');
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
      } else if (response.status === 200 && popupPollLease) {
        if (request?.destination === 'open-extension' && request.studio_id === popupPollLease.sessionId && leaseIsLive(popupPollLease)) {
          await deliverRequest(request, host);
        }
        healthy = true;
      } else if (response.status === 200 && !host.registering && (!active?.agentTab && !active?.sharedAgent)) {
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
    popupPollLease = undefined;
    pollController = null;
    if (retry && !reloadScheduled && controller.signal.reason !== "forgotten") {
      // A completed long poll needs no offline backoff. Renew promptly so
      // launches don't see a disconnected host between healthy requests.
      retryTimer = setTimeout(pollHost, healthy ? 25 : retryDelay);
      retryDelay = healthy ? 1000 : Math.min(60000, retryDelay * 2);
    }
  }
}

chrome.runtime.onStartup.addListener(() => { void sweepAgentTabs().catch(() => {}); pollHost(true); });
chrome.runtime.onInstalled.addListener(() => { void sweepAgentTabs().catch(() => {}); pollHost(true); });
chrome.tabs.onRemoved?.addListener(tabId => { void removePendingTabByTabId(tabId); });
