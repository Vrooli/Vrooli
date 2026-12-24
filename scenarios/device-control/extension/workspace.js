// Loopback workspace offers carry one-time requests, never implicit tab access.
async function clearPending() {
  await chrome.storage.session.remove('pending');
  if (!active) await chrome.action.setBadgeText({ text: await recordingInProgress() ? 'REC' : '' });
}

async function pendingRequest() {
  const { pending } = await chrome.storage.session.get('pending');
  if (!pending || pending.expiresAt > Date.now()) return pending;
  await clearPending();
}

chrome.alarms.onAlarm.addListener(alarm => {
  if (alarm.name === draftAlarm) return queueDraft(currentDraft);
  if (alarm.name === returnAlarm) return forgetReturn();
  if (alarm.name === HOST_ALARM) return pollHost();
  if (alarm.name === agentTabSweepAlarm) return sweepAgentTabs().catch(() => {});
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
  const address = returnAddress(message.return_route, source, requestId);
  if (address) next.returnAddress = address;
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
  if (!localPage(port.sender) || port.sender.tab.incognito) return port.disconnect();
  if (port.name === 'vrooli-recording-import') return registerLibrary(port);
  if (port.name !== 'vrooli-tab-share') return port.disconnect();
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
      void checkReturn(source, message.id);
    } else if (message?.type === 'CHECK_RETURN' && workspaces.get(key)?.id === message.id) {
      void checkReturn(source, message.id);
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
  if (credentialAddress(message.tabURL)) return { error: privateAddressNotice };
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
    chrome.storage.local.get(['host', 'agentTabsAllowed']).then(async ({ host, agentTabsAllowed }) => {
      const permission = await chrome.permissions.contains(agentPermissions).catch(() => false);
      const hostAgentTabs = host?.source === sender.origin && host.agentTabs === true;
      respond({
        installed: true, ...bridgeStatusContract(),
        registration: true, standalone: true,
        agentTabs: hostAgentTabs,
        agentTabsAllowed: permission && (agentTabsAllowed === true || host?.agentTabs === true),
      });
    }).catch(() => respond({}));
    return true;
  }
  if (message?.type === 'VROOLI_BRIDGE_RELOAD') {
    (async () => {
      if (active || pairing || busy || requestedWorkspace || await recordingInProgress() || await pendingRequest()) {
        respond({ ok: false, reason: 'busy' });
        return;
      }
      respond({ ok: true });
      setTimeout(() => chrome.runtime.reload(), 50);
    })().catch(() => respond({ ok: false, reason: 'failed' }));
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
  if (message?.type === 'VROOLI_BRIDGE_CANCEL' && !busy && !pairing && !active) {
    busy = true;
    pendingRequest().then(async pending => {
      if (!pending?.code?.startsWith('studio-') || pending.source !== sender.origin ||
          pending.requestId !== message.request_id || pending.fromHost) return false;
      await clearPending();
      return true;
    }).catch(() => false).finally(() => { busy = false; }).then(ok => respond({ ok }));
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
  (async () => {
    if (offer) return offerRegistration(message, sender.origin);
    const result = await prepare(message, sender.origin);
    if (!result.ok || !message.openAgentTab) return result;
    return openAgentTab(message, sender.origin);
  })().catch(() => ({ ok: false })).finally(() => { busy = false; }).then(respond);
  return true;
});

// Device Control can open and pair a dedicated background tab without the
// manual "Share this tab" step. The popup checkbox grants the same opt-in.
async function openAgentTab(message, source) {
  const { host, agentTabsAllowed } = await chrome.storage.local.get(['host', 'agentTabsAllowed']);
  const allowed = agentTabsAllowed === true || host?.agentTabs === true;
  if (!allowed || !await chrome.permissions.contains(agentPermissions)) {
    return { ok: true, agentTabsRequired: true };
  }
  const pending = await pendingRequest();
  if (!pending || pending.fromHost || pending.origin !== message.bridge_origin || pending.source !== source) {
    return { ok: false };
  }
  const url = new URL('/chrome-tab.html#agent', source).href;
  let openedTabId;
  try {
    const { created, groupId } = await openAgentTabForPairing(url, source, Date.parse(pending.expiresAt));
    openedTabId = created.id;
    for (let i = 0; i < 250; i++) {
      const tab = await tabDeadline(chrome.tabs.get(created.id));
      if (tab.groupId !== groupId || tab.active || tab.incognito) throw new Error();
      if (tab.url === url && !tab.pendingUrl) {
        await pairSelectedTab({
          prepared: true, origin: pending.origin, pairingCode: pending.code,
          expiresAt: pending.expiresAt, source: pending.source, background: true,
          acrossSites: true, tabId: created.id, tabURL: url,
        }, undefined, groupId);
        return { ok: true };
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
    return { ok: false };
  }
}

async function consumeRequest(message) {
  const pending = await pendingRequest();
  if (pending?.registrationOnly) throw new BridgeError("No tab request yet.");
  if (message.prepared && (!pending || pending.origin !== message.origin || pending.source !== message.source ||
      pending.code !== message.pairingCode || pending.expiresAt !== message.expiresAt)) {
    throw new BridgeError('Request changed or expired. Open the extension again.');
  }
  if (pending) await clearPending();
  return message.prepared ? pending.returnAddress : undefined;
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
