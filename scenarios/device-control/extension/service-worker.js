// Never surface Chrome's exception text. It can include the tab URL or a ticket.
class BridgeError extends Error {}
function safeError(error) {
  return error instanceof BridgeError ? error.message : 'Chrome could not complete this action. Reopen the extension and try again.';
}

class TabDeadlineError extends BridgeError {}

async function tabDeadline(operation, timeoutMs = 5000) {
  let timer;
  try {
    return await Promise.race([operation, new Promise((_, reject) => {
      timer = setTimeout(() => reject(new TabDeadlineError('Chrome could not verify the tab. Reload the page and choose Connect Chrome.')), timeoutMs);
    })]);
  } finally { clearTimeout(timer); }
}

let active = null;
let busy = false;
let pairing;
let lastFailure;

// MV3 classic workers import synchronously. Listeners register before Chrome
// delivers the first event and share exactly one in-memory lease.
importScripts(
  'policy.js', 'companions.js', 'contract.js', 'targets.js', 'native-input.js', 'capture.js', 'observations.js', 'recorder.js',
  'lease.js', 'commands.js', 'registered-host.js', 'studio-reload.js', 'return.js', 'workspace.js',
);

// Resume a remembered Web Console host whenever the MV3 worker starts. Reloads
// and browser restarts do not reliably replay onStartup/onInstalled and can
// drop the alarm, which would otherwise leave the registered host offline
// until the person opens the popup.
void pollHost();
void sweepAgentTabs().catch(() => {});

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
  // Device Control explicitly allows the pinned extension origin on the pairing route.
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
  if (await recordingInProgress()) return { error: 'Stop recording before sharing a tab.' };
  const [selected] = await tabDeadline(chrome.tabs.query({ active: true, currentWindow: true }));
  if (selected?.id !== message.tabId || selected.incognito || selected.url !== message.tabURL || selected.pendingUrl) {
    return { error: 'The tab changed. Reopen the extension on the page you want to share.' };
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

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (typeof message?.type === 'string' && message.type.startsWith('RECORDING_')) {
    queueDraft(() => recordingMessage(message, sender)).catch(() => ({ ok: false })).then(sendResponse);
    return true;
  }
  if (sender.id !== chrome.runtime.id || sender.url !== chrome.runtime.getURL('popup.html')) return false;
  if (message?.type === 'TAKE_OVER_TAB') {
    takeOverTab().then(sendResponse, () => sendResponse({ ok: false }));
    return true;
  }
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
  if (message?.type === 'PENDING_SHARE_TAB') {
    pendingShareTab(message).then(sendResponse).catch(() => sendResponse({ ok: false }));
    return true;
  }
  if (message?.type === 'SELECTED_TAB_STATUS') {
    const sharing = leaseIsLive(active);
    if (sharing) {
      sendResponse({
        sharing, expiresAt: active.expiresAt,
        ...(active.agentTab && { agentTab: true }),
        ...(active.role === 'observe' && { observing: true }),
        connected: Boolean(active.heartbeat && active.socket?.readyState === WebSocket.OPEN),
      });
    } else {
      sendResponse({
        sharing, enablingAgentTabs, agentTabError, error: lastFailure,
        pairing: Boolean(pairing || (requestedWorkspace && !requestedWorkspace.register)),
        libraries: Array.from(libraries.values(), ({ key, source, tabId }) => ({ key, source, tabId })),
        workspaces: Array.from(workspaces.values(), ({ key, source, id, label }) => ({ key, source, id, label })),
      });
    }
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
  if (message?.type === 'FORGET_SELECTED_TAB' && Number.isInteger(message.tabId)) {
    forgetReturn(message.tabId).then(() => sendResponse({ ok: true })).catch(() => sendResponse({ ok: false }));
    return true;
  }
});

chrome.storage.onChanged?.addListener((changes, area) => {
  if (area !== 'local' || !active) return;
  if (changes.closeAgentTabs && changes.closeAgentTabs.newValue !== true) active.closeAfterRun = false;
  if (changes.showPointer) {
    active.showPointer = changes.showPointer.newValue !== false;
  }
});

chrome.tabs.onUpdated.addListener((tabId, changeInfo) => {
  if (changeInfo.url || changeInfo.status === 'loading') stopOnTabChange(tabId);
  if (changeInfo.pinned) void releaseAgentTabToOwner(tabId).catch(() => {});
  if (!active || tabId !== active.tabId) return;
  if (changeInfo.url) active.currentURL = changeInfo.url;
  if (active.observations?.size && changeInfo.url && !active.agentTab && credentialAddress(changeInfo.url)) {
    stopObservationStreams(active, { type: 'denied', reason: 'private_content' });
  }
  if (changeInfo.pinned) active.closeAfterRun = false;
  if (active.agentTab && changeInfo.groupId !== undefined && changeInfo.groupId !== active.groupId) return revoke();
  if (!changeInfo.url && changeInfo.status !== 'loading') {
    if (changeInfo.status === 'complete' && active.observations?.size) void recheckObservationPrivacy(active);
    return;
  }
  active.previewFrame = null;
  active.epoch++;
  active.controls = null;
  if (changeInfo.url && !withinShare(active, changeInfo.url)) {
    send({ type: 'scope_violation' });
    revoke();
  }
});

chrome.tabs.onActivated.addListener(info => {
  stopOnTabChange(info.tabId, true);
  if (active?.tabId === info.tabId) {
    active.closeAfterRun = false;
    void releaseAgentTabToOwner(info.tabId).catch(() => {});
  } else {
    void releaseAgentTabToOwner(info.tabId).catch(() => {});
  }
  if (active && !active.background && info.tabId !== active.tabId) revoke();
});

chrome.debugger?.onEvent?.addListener((target, method, params) => {
  if (method === 'Page.screencastFrame') {
    // The discarded screencast keeps the compositor producing frames for a
    // backgrounded shared tab. Chrome stops it unless every frame is acked, and
    // that applies to the owner's own (non-agent) tab just as much as an agent
    // tab; without the ack a static page stalls and every screenshot waits for
    // the compositor to time out.
    if (!active || target.tabId !== active.tabId || !active.debuggerReady || !leaseIsLive(active)) return;
    active.screencastFrames = (active.screencastFrames || 0) + 1;
    // The screencast is the live-preview source: keep the newest frame so the
    // owner's view does not depend on a background-tab Page.captureScreenshot.
    if (typeof params?.data === 'string' && params.data.length <= maxJPEGLength * 2) {
      active.screencastImage = {
        data: params.data,
        width: params.metadata?.deviceWidth,
        height: params.metadata?.deviceHeight,
        at: Date.now(),
      };
      const waiters = active.screencastWaiters;
      if (waiters && waiters.length) { active.screencastWaiters = []; for (const wake of waiters) wake(); }
    }
    chrome.debugger.sendCommand(target, 'Page.screencastFrameAck', { sessionId: params.sessionId }).catch(() => {});
    return;
  }
  handleObservationEvent(target, method, params);
});

chrome.debugger?.onDetach?.addListener((target, reason) => {
  if (active && target.tabId === active.tabId && (active.debuggerReady || reason === 'canceled_by_user')) revoke();
});

chrome.tabs.onRemoved.addListener(id => {
  void forgetReturn(id);
  void forgetAgentTab(id).catch(() => {});
  stopOnTabChange(id);
  if (active?.agentTab) active.childTabIds?.delete(id);
  if (active?.tabId !== id) return;
  if (!active.agentTab || active.rootTabId === id) return revoke();
  // A sign-in popup closed after completing: return control to the agent tab
  // that opened it instead of ending the operator's standing run.
  chrome.tabs.get(active.rootTabId).then(root => {
    if (!active || active.revoking || active.rootTabId !== root.id || root.incognito) return revoke();
    const tabs = active.childTabIds ? Array.from(active.childTabIds) : [];
    const nextId = tabs.length ? tabs[tabs.length - 1] : null;
    const choose = nextId ? chrome.tabs.get(nextId).catch(() => root) : Promise.resolve(root);
    return choose.then(tab => {
      if (!active || active.revoking) return;
      if (active.childTabIds) active.childTabIds.delete(tab.id);
      active.tabId = tab.id;
      active.epoch++;
      active.controls = null;
      active.previewFrame = null;
      active.screencastImage = null;
      active.debuggerReady = null;
      active.currentURL = tab.url || tab.pendingUrl || '';
    });
  }).catch(() => revoke());
});

chrome.tabs.onCreated?.addListener(tab => {
  if (!active || !leaseIsLive(active) || !active.agentTab || !tab || tab.incognito) return;
  if (!Number.isInteger(tab.openerTabId)) return;
  const opener = tab.openerTabId;
  if (opener !== active.rootTabId && !active.childTabIds?.has(opener)) return;
  active.childTabIds?.add(tab.id);
  active.tabId = tab.id;
  active.epoch++;
  active.controls = null;
  active.previewFrame = null;
  active.screencastImage = null;
  active.debuggerReady = null;
  if (typeof stopPreview === 'function') stopPreview(active);
  active.currentURL = tab.url || tab.pendingUrl || '';
});
