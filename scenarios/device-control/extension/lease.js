const PAIR_PATH = '/api/v1/browser/bridge/pair';
const HEARTBEAT_MS = 20000;

function withinShare(lease, url) {
  return isAllowed(lease.profile, url) && (!lease.site || new URL(url).origin === lease.site);
}

function allowedDestination(lease, url) {
  return withinShare(lease, url) && (lease.agentTab || !credentialAddress(url));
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
      if (lease.agentTab && tab.incognito) return null;
      if (lease.agentTab && tab.id === lease.rootTabId && tab.groupId !== lease.groupId) return null;
      if (lease.agentTab && tab.id !== lease.rootTabId && !lease.childTabIds?.has(tab.id)) return null;
      if (!tab.pendingUrl) return withinShare(lease, tab.url) ? tab : null;
      if (!withinShare(lease, tab.pendingUrl)) return null;
      await new Promise(resolve => setTimeout(resolve, 100));
    }
    return null;
  } catch {
    return null;
  }
}

// Consult Chrome for each command. An in-scope sign-in callback pauses the
// existing share. The next clean page must pass the same live scope check.
async function commandTab(lease, requestId) {
  const tab = await sharedTab(lease);
  if (!tab || !leaseIsLive(lease)) {
    await revokeLease(lease);
    return;
  }
  if (lease.agentTab || !credentialAddress(tab.url)) return tab;
  lease.previewFrame = lease.controls = null;
  send({ type: 'denied', request_id: requestId, reason: 'private_content' });
}

async function pairSelectedTab(message, onLeaseCreated = () => {}, groupId) {
  const { origin, pairingCode, tabId, tabURL } = message;
  if (active || await recordingInProgress()) throw new BridgeError('End the active share or recording first.');
  if (!Number.isInteger(tabId) || !isLocalOrConfiguredOrigin(origin)) throw new BridgeError('Invalid selected tab or bridge origin.');
  if (credentialAddress(tabURL)) throw new BridgeError(privateAddressNotice);
  const address = await consumeRequest(message) || message.returnAddress;
  const response = await fetch(`${origin}${PAIR_PATH}`, {
    signal: AbortSignal.timeout(15000), mode: 'cors', credentials: 'omit',
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ pairing_code: pairingCode, tab: { id: tabId, url: tabURL } }),
    cache: 'no-store',
    redirect: "error",
  }).catch(() => { throw new BridgeError('Bridge unreachable. Choose Connect Chrome again in Web Console.'); });
  if (!response.ok) throw new BridgeError(`Pairing declined (${response.status}). Choose Connect Chrome again in Web Console.`);
  const grant = await response.json();
  return establishTabLease(message, grant, address, onLeaseCreated, groupId);
}

// Both first pairing and a same-document worker reload require Device
// Control to accept the socket before the extension reports a live share.
async function establishTabLease(message, grant, address, onLeaseCreated, groupId) {
  const { origin, pairingCode, tabId, tabURL, background } = message;
  if (!grant.session_id || !grant.websocket_url || !grant.lease_receipt || !grant.permission_profile || !grant.expires_at) throw new BridgeError('Vrooli returned an incomplete tab grant.');
  const expiresAt = Date.parse(grant.expires_at);
  if (!Number.isFinite(expiresAt) || expiresAt <= Date.now()) throw new BridgeError('Vrooli returned an expired tab grant.');
  if (!validBridgeSocket(grant.websocket_url, origin)) throw new BridgeError('Vrooli returned an invalid tab connection.');
  if (!isAllowed(grant.permission_profile, tabURL)) throw new BridgeError('The selected tab is outside the granted URL scope.');
  const agentTab = Number.isInteger(groupId) && groupId >= 0;
  if (agentTab) {
    const tab = await chrome.tabs.get(tabId);
    if (tab.groupId !== groupId || tab.url !== tabURL || tab.pendingUrl || tab.active ||
        !await chrome.permissions.contains(agentPermissions)) throw new BridgeError('Agent tab changed.');
  }
  const preferences = await chrome.storage.local.get(['showPointer', 'closeAgentTabs']);
  const lease = {
    tabId, rootTabId: tabId, childTabIds: new Set(), agentTab, groupId, background: background === true, origin,
    startedAt: Date.now(), returnAddress: address, expectedDocument: message.expectedDocument,
    currentURL: tabURL,
    siteStamp: address && await siteStamp(address, new URL(tabURL).origin),
    site: message.acrossSites === true ? null : new URL(tabURL).origin,
    showPointer: preferences.showPointer !== false,
    closeAfterRun: agentTab && preferences.closeAgentTabs === true,
    sessionId: grant.session_id, leaseReceipt: grant.lease_receipt, profile: grant.permission_profile,
    expiresAt, websocketURL: grant.websocket_url, socket: null, heartbeat: null,
    epoch: 0, reconnectAttempts: 0, reconnectTimer: null,
    revoking: false, commandQueue: Promise.resolve(),
  };
  if (active) throw new BridgeError('Another tab share is active.');
  active = lease;
  onLeaseCreated(lease);
  if (agentTab) await markAgentTabLeased(tabId, groupId, origin).catch(() => {});
  function expire() {
    if (active !== lease) return;
    if (Date.now() >= lease.expiresAt) return revoke('expired');
    lease.expiryTimer = setTimeout(expire, lease.expiresAt - Date.now());
  }
  expire();
  await connectActiveSocket(lease, true);
  if (!leaseIsLive(lease)) throw new BridgeError('The selected-tab share was revoked before the lease was confirmed.');
  lease.confirmed = true;
  void forgetReturn().catch(() => {});
  // Notify only after the socket and document proof succeeded. A lost
  // notification leaves the confirmed share and normal discovery intact.
  if (address) void notifyReturn(address, 'connected').catch(() => {});
  if (message.prepared && !pairingCode.startsWith('studio-') && localOrigin(message.source)) {
    chrome.storage.local.set({ lastConsole: message.source }).catch(() => {});
  }
  lease.heartbeat = setInterval(() => {
    if (!leaseIsLive(lease)) return;
    send({ type: 'heartbeat', session_id: lease.sessionId });
    if (lease.agentTab) {
      void touchAgentTabLease(lease.tabId).catch(() => {});
    }
    if (lease.agentTab || lease.sharedAgent) void confirmAgentTab(lease);
  }, HEARTBEAT_MS);
  return { ok: true, sessionId: lease.sessionId };
}

function leaseIsLive(lease) {
  return !!lease && active === lease && !lease.revoking && Date.now() < lease.expiresAt;
}

function revokeLease(lease) {
  if (active === lease) return revoke(Date.now() >= lease.expiresAt ? 'expired' : 'stopped');
}

// A deliberate local takeover always leaves the approved tab open. Revoke
// before focusing it so a delayed agent command cannot race the first edit.
async function takeOverTab() {
  const lease = active;
  if (!leaseIsLive(lease) || !lease.agentTab) return { ok: false };
  const tab = await sharedTab(lease);
  if (!tab || !leaseIsLive(lease)) return { ok: false };
  await releaseAgentTabToOwner(lease.tabId).catch(() => {});
  await revoke();
  const current = await chrome.tabs.get(lease.tabId);
  if (current.groupId !== lease.groupId || current.incognito) return { ok: false };
  await chrome.tabs.update(lease.tabId, { active: true });
  if (current.windowId >= 0) await chrome.windows.update(current.windowId, { focused: true });
  return { ok: true };
}

// Closing remains opt-in and applies only to the exact untouched background
// tab. Otherwise a safe finished tab becomes an idle managed tab that the next
// run can reuse and bounded retention can eventually close. Once a person
// focuses, pins, takes over or receives a handoff, responsibility stays with
// them and the tab leaves extension bookkeeping.
async function settleAgentTabLease(lease, reason) {
  if (!lease.agentTab) return;
  const tab = await chrome.tabs.get(lease.tabId).catch(() => null);
  if (!tab || tab.id !== lease.tabId) return forgetAgentTab(lease.tabId);
  // Device Control's owner explicitly deleted this dedicated agent tab.
  if (reason === 'close_tab') {
    if (!tab.incognito) await chrome.tabs.remove(tab.id).catch(() => {});
    return forgetAgentTab(tab.id);
  }
  const safe = !tab.active && !tab.pinned && !tab.incognito && tab.groupId === lease.groupId &&
    active?.tabId !== tab.id && lease.role !== 'observe';
  if (!safe) return releaseAgentTabToOwner(lease.tabId);
  if (reason === 'finished' && lease.closeAfterRun) {
    await chrome.tabs.remove(tab.id).catch(() => {});
    return forgetAgentTab(tab.id);
  }
  return markAgentTabIdle(lease.tabId);
}

async function revoke(reason = 'stopped') {
  if (!active) return { ok: true };
  const lease = active;
  active.revoking = true;
  send({ type: 'revoke' });
  const socket = active.socket;
  clearActive();
  socket?.close(1000, 'share ended');
  if (reason === 'expired' || (reason === 'finished' && Date.now() >= lease.expiresAt)) {
    void retainAfterExpiry(lease).catch(() => {});
  } else if (lease.returnAddress) {
    void notifyReturn(lease.returnAddress, 'drop').catch(() => {});
  }
  await settleAgentTabLease(lease, reason).catch(() => {});
  return { ok: true };
}

function send(value) {
  const lease = active;
  if (!lease) return false;
  if (value.type !== 'revoke' && Date.now() >= lease.expiresAt) {
    revoke('expired');
    return false;
  }
  if (lease.socket?.readyState === WebSocket.OPEN) {
    lease.socket.send(JSON.stringify(value));
    return true;
  }
  return false;
}

function clearActive() {
  if (!active) return;
  stopPreview(active);
  clearInterval(active.heartbeat);
  clearTimeout(active.reconnectTimer);
  clearTimeout(active.expiryTimer);
  active = null;
  pollHost();
  chrome.action?.setBadgeText({ text: '' });
}

async function connectActiveSocket(current, allowChallenge = false) {
  if (!leaseIsLive(current)) return revokeLease(current);
  const selected = await tabDeadline(sharedTab(current));
  if (!selected || selected.id !== current.tabId || !isAllowed(current.profile, selected.url || '')) {
    await revokeLease(current);
    throw new BridgeError('The selected tab changed or left the permitted URL scope.');
  }
  const documentId = current.expectedDocument;
  const [proof] = await tabDeadline(chrome.scripting.executeScript(documentId ? {
    target: { tabId: current.tabId, documentIds: [documentId] },
    func: inspectPage, args: [selected.url, fieldPolicy],
  } : {
    target: { tabId: current.tabId }, func: () => location.origin,
  }));
  const origin = documentId ? proof?.result?.origin : proof?.result;
  if (!leaseIsLive(current) || !proof?.documentId || (documentId && documentId !== proof.documentId) ||
      origin !== new URL(selected.url).origin) {
    throw new BridgeError('The selected document changed during pairing.');
  }
  let accepted = false;
  const socket = new WebSocket(current.websocketURL, ['vrooli-browser-bridge-v1']);
  current.socket = socket;
  socket.addEventListener('message', event => {
    let message;
    try { message = JSON.parse(event.data); } catch { message = null; }
    if (!accepted || current.socket !== socket) return;
    if (message?.type === 'revoke' || message?.type === 'scope_violation') {
      const reason = message.type === 'scope_violation' ? 'stopped' : (message.close_tab === true ? 'close_tab' : 'finished');
      if (active === current) revoke(reason);
      return;
    }
    if (active !== current) return;
    if (message?.type === 'handoff') {
      current.role = 'observe';
      current.controls = null;
      current.closeAfterRun = false;
      void releaseAgentTabToOwner(current.tabId).catch(() => {});
    }
    current.commandQueue = current.commandQueue.then(() => current.socket === socket && handleCommand(message, current)).catch(async () => {
      if (active === current) await revoke();
    });
  });
  socket.addEventListener('close', () => accepted && onSocketClosed(socket));
  try {
    await new Promise((resolve, reject) => {
      const timeout = setTimeout(() => reject(new BridgeError('Timed out connecting to the Vrooli bridge socket.')), 5000);
      socket.addEventListener('open', () => { clearTimeout(timeout); resolve(); }, { once: true });
      socket.addEventListener('error', () => { clearTimeout(timeout); reject(new BridgeError('Could not connect to the Vrooli bridge socket.')); }, { once: true });
    });
    if (active !== current || current.revoking || Date.now() >= current.expiresAt) {
      socket.close(1000, 'tab share revoked during connection');
      throw new BridgeError('The selected-tab share was revoked before the lease could connect.');
    }
    const reconnect = await new Promise((resolve, reject) => {
      const timeout = setTimeout(() => reject(new BridgeError('Vrooli did not acknowledge the tab lease.')), 5000);
      const confirmLease = event => {
        let message;
        try { message = JSON.parse(event.data); } catch { return; }
        if (message?.type === 'lease_accepted') {
          clearTimeout(timeout);
          socket.removeEventListener('message', confirmLease);
          accepted = true;
          resolve(false);
        } else if (message?.type === 'reconnect_required' && allowChallenge) {
          clearTimeout(timeout);
          socket.removeEventListener('message', confirmLease);
          current.socket = null;
          socket.close(1000, 'confirm selected document');
          resolve(true);
        } else if (message?.type === 'lease_denied' || message?.type === 'reconnect_required') {
          clearTimeout(timeout);
          socket.removeEventListener('message', confirmLease);
          reject(new BridgeError('Vrooli denied the selected-tab lease.'));
        }
      };
      socket.addEventListener('message', confirmLease);
      socket.send(JSON.stringify({ type: 'lease', semantic_controls: 1, lease_receipt: current.leaseReceipt, tab_id: String(current.tabId), document_id: proof.documentId, origin }));
    });
    if (active !== current || current.revoking || Date.now() >= current.expiresAt) {
      socket.close(1000, 'tab share revoked during lease confirmation');
      throw new BridgeError('The selected-tab share was revoked before the lease was confirmed.');
    }
    if (reconnect) return connectActiveSocket(current);
    current.expectedDocument = undefined;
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
  active.epoch++;
  stopPreview(active);
  active.socket = null;
  chrome.action?.setBadgeText({ text: '…' });
  scheduleReconnect(active);
}

// Finish the previous socket's queue before opening a new channel. A timer or
// a failed handshake belonging to one grant can never replace a later lease.
function scheduleReconnect(lease) {
  if (active !== lease || lease.revoking || lease.socket) return;
  if (Date.now() >= lease.expiresAt) return revoke('expired');
  if (lease.reconnectAttempts >= 5) {
    const tabId = lease.agentTab ? lease.tabId : undefined;
    clearActive();
    if (Number.isInteger(tabId)) void chrome.tabs.remove(tabId).catch(() => {});
    return;
  }
  const delay = Math.min(1000 * 2 ** lease.reconnectAttempts++, 10000);
  lease.reconnectTimer = setTimeout(async () => {
    await lease.commandQueue;
    if (active !== lease || lease.revoking || lease.socket) return;
    connectActiveSocket(lease).catch(() => scheduleReconnect(lease));
  }, delay);
}
