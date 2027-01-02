// MV3 clears session storage on reload. Keep the lease encrypted in local
// storage only until the next worker starts. Its one-use key lives in the
// registered host's pending command, never alongside the ciphertext.
const studioReloadWindow = 15000;

async function reloadBlocked() {
  return await recordingInProgress() || await pendingRequest() || pairing || requestedWorkspace;
}

function canResumeStudio(lease, studioID) {
  return leaseIsLive(lease) && lease.confirmed && lease.studioID === studioID &&
    lease.sessionId === studioID && lease.background && !lease.agentTab && !lease.sharedAgent &&
    !lease.site && !lease.returnAddress && !lease.role && localOrigin(lease.origin) &&
    lease.socket?.readyState === WebSocket.OPEN && lease.expiresAt > Date.now() + studioReloadWindow;
}

async function reloadDocument(lease) {
  const tab = await tabDeadline(sharedTab(lease));
  if (!tab || tab.incognito || credentialAddress(tab.url)) return;
  const [proof] = await tabDeadline(chrome.scripting.executeScript({
    target: { tabId: tab.id }, func: inspectPage, args: [tab.url, fieldPolicy],
  }));
  if (proof?.documentId && proof.result?.origin === new URL(tab.url).origin) return proof.documentId;
}

function reloadBinding(host, requestID) {
  return new TextEncoder().encode(JSON.stringify([host.api, host.source, host.token, requestID]));
}

async function sealStudioReload(host, requestID, lease) {
  const documentID = await reloadDocument(lease);
  if (!documentID || !canResumeStudio(lease, lease.sessionId)) return;
  const key = crypto.getRandomValues(new Uint8Array(32));
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const data = new TextEncoder().encode(JSON.stringify({
    documentID, tabId: lease.tabId, origin: lease.origin, until: Date.now() + studioReloadWindow,
    grant: { session_id: lease.sessionId, websocket_url: lease.websocketURL, lease_receipt: lease.leaseReceipt,
      permission_profile: lease.profile, expires_at: new Date(lease.expiresAt).toISOString() },
  }));
  const encrypted = await crypto.subtle.encrypt({ name: 'AES-GCM', iv, additionalData: reloadBinding(host, requestID) },
    await crypto.subtle.importKey('raw', key, 'AES-GCM', false, ['encrypt']), data);
  return { documentID, handoffKey: btoa(String.fromCharCode(...key)),
    envelope: { requestID, iv: Array.from(iv), ciphertext: Array.from(new Uint8Array(encrypted)) } };
}

async function reloadFromHost(request, host) {
  const lease = active;
  const requestID = request.request_id;
  const ack = fields => hostPost(host, 'ack', AbortSignal.timeout(4000), { request_id: requestID, ...fields }).catch(() => null);
  const refuse = reason => ack({ outcome: 'refused', reason });
  if (await reloadBlocked() || active !== lease || lease?.agentTab || lease?.sharedAgent) return refuse('busy');
  const resume = lease && canResumeStudio(lease, request.studio_id);
  const confirmed = lease && !lease.studioID && request.stop_share_id && request.stop_share_id === lease.reloadConfirmation;
  if (request.studio_id && !resume) return refuse('busy');
  if (lease && !resume && !confirmed) {
    if (lease.studioID) return refuse('busy');
    lease.reloadConfirmation = requestID;
    return refuse('sharing');
  }
  const sealed = resume && await sealStudioReload(host, requestID, lease).catch(() => null);
  if (resume && !sealed) return refuse('busy');
  const ready = async () => !await reloadBlocked() && active === lease && (!lease ||
    (!lease.agentTab && !lease.sharedAgent && (!resume || canResumeStudio(lease, request.studio_id))));
  if (!await ready()) return refuse('busy');
  if (!(await ack({ outcome: 'accepted', ...(sealed && { handoff_key: sealed.handoffKey }) }))?.ok || !await ready()) return;
  await chrome.alarms.create(HOST_ALARM, { when: Date.now() + 1000, periodInMinutes: 1 });
  if (sealed) {
    await chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' });
    await chrome.storage.local.set({ studioReload: sealed.envelope });
  } else {
    await chrome.storage.local.set({ reloadRequestId: requestID });
  }
  try {
    if (sealed && await reloadDocument(lease) !== sealed.documentID) return;
    if (!await ready()) return;
    // Only a separately confirmed stop of a non-Studio share may revoke.
    if (confirmed) await revoke();
    if (active !== (resume ? lease : null)) return;
    reloadScheduled = true;
    chrome.runtime.reload();
  } finally {
    if (!reloadScheduled) await chrome.storage.local.remove(['studioReload', 'reloadRequestId']);
  }
}

async function resumeStudioReload(host, envelope) {
  const { requestID, iv, ciphertext } = envelope;
  await chrome.storage.local.remove('studioReload');
  if (active || await reloadBlocked() || !validHost(host) || host.registering) throw new BridgeError();
  const response = await hostPost(host, 'poll', AbortSignal.timeout(4000), { handoff_request_id: requestID });
  if (!response.ok) throw new BridgeError();
  const { handoff_key } = await response.json();
  const raw = Uint8Array.from(atob(handoff_key), c => c.charCodeAt(0));
  if (raw.length !== 32) throw new BridgeError();
  const decrypted = await crypto.subtle.decrypt({
    name: 'AES-GCM', iv: new Uint8Array(iv), additionalData: reloadBinding(host, requestID),
  }, await crypto.subtle.importKey('raw', raw, 'AES-GCM', false, ['decrypt']), new Uint8Array(ciphertext));
  const { tabId, documentID, origin, grant, until } = JSON.parse(new TextDecoder().decode(decrypted));
  const tab = await tabDeadline(chrome.tabs.get(tabId));
  if (!(until > Date.now() && until <= Date.now() + studioReloadWindow) || !localOrigin(origin) ||
      !documentID || tab?.id !== tabId || tab.incognito || tab.pendingUrl || credentialAddress(tab.url) ||
      !await chrome.permissions.contains({ origins: agentPermissions.origins }) || await reloadBlocked() || active) throw new BridgeError();
  let restored;
  try {
    await establishTabLease({ tabId, tabURL: tab.url, origin, expectedDocument: documentID,
      background: true, acrossSites: true }, grant, undefined, lease => {
      restored = lease;
      lease.studioID = lease.sessionId;
    });
    if (!leaseIsLive(restored) || !restored.confirmed) throw new BridgeError();
    return requestID;
  } catch (error) {
    if (restored && active === restored) clearActive();
    throw error;
  }
}
