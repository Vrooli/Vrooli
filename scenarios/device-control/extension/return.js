// The selected tab stays in Chrome. Only this extension knows its numeric ID.
// A return address can collect a fresh human decision but cannot renew a lease.
const returnAlarm = 'forget-return-tab';
const returnChecks = new Map();
let checkingReturn, returning;

function returnAddress(route, source, requestId) {
  if (!validHost({ ...route, source }) || !/^[a-zA-Z0-9_-]{1,128}$/.test(requestId || '')) return;
  return { token: route.token, api: route.api, source, requestId };
}

function notifyReturn(tab, action) {
  return hostPost(tab, 'return', AbortSignal.timeout(9000), { request_id: tab.requestId, action });
}

// A session-only, salted comparison value prevents a background tab that
// changed sites from being shared. Do not retain URLs, document text or input.
async function siteStamp(address, origin) {
  const bytes = new TextEncoder().encode(address.token + ':' + origin);
  const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', bytes));
  return Array.from(digest, byte => byte.toString(16).padStart(2, '0')).join('');
}

async function forgetReturn(tabId) {
  const { retained } = await chrome.storage.session.get('retained');
  if (!retained || (tabId !== undefined && retained.tabId !== tabId)) return;
  if (returning === retained.token) {
    returning = undefined;
    if (active?.expectedDocument) await revoke();
  }
  await chrome.storage.session.remove('retained');
  await notifyReturn(retained, 'drop').catch(() => {});
}

async function retainAfterExpiry(lease) {
  if (lease.agentTab || !lease.returnAddress || !lease.confirmed || Date.now() < lease.expiresAt) return;
  const retained = {
    ...lease.returnAddress, tabId: lease.tabId, background: lease.background, bridge: lease.origin,
    site: lease.siteStamp, until: lease.startedAt + 86400000,
  };
  if (!retained.site || Date.now() >= retained.until || active) return;
  await chrome.storage.session.set({ retained });
  await chrome.alarms.create(returnAlarm, { when: retained.until });
  // A close concurrent with storage must not leave a reminder for a lost tab.
  if (active || !await chrome.tabs.get(retained.tabId).catch(() => null)) return forgetReturn(retained.tabId);
  await checkReturn(retained.source, retained.requestId);
}

function checkReturn(source, requestId) {
  // An approval may arrive during the initial expiry announcement. Coalesce
  // repeated notifications per conversation, including on hub reconnect.
  returnChecks.set(source + '/' + requestId, { source, requestId });
  checkingReturn ??= (async () => {
    for (const [key, check] of returnChecks) {
      returnChecks.delete(key);
      await deliverReturn(check.source, check.requestId).catch(() => {});
    }
    checkingReturn = undefined;
  })();
  return checkingReturn;
}

async function returnDocument(tab, deadline) {
  const current = await tabDeadline(chrome.tabs.get(tab.tabId));
  if (!current || current.id !== tab.tabId || current.incognito || current.pendingUrl ||
      (!tab.background && !current.active) || !current.url || credentialAddress(current.url)) return;
  if (tab.site !== await siteStamp(tab, new URL(current.url).origin)) return;
  if (returning !== tab.token || Date.now() >= deadline) return;
  // Never inspect a page until a new approval has been confirmed. The old
  // document and element references confer no rights on the current page.
  const [proof] = await tabDeadline(chrome.scripting.executeScript({
    target: { tabId: tab.tabId }, func: inspectPage, args: [current.url, fieldPolicy],
  }));
  if (proof?.frameId !== 0 || !proof.documentId || proof.result?.origin !== new URL(current.url).origin) return;
  return { documentId: proof.documentId, url: current.url };
}

async function deliverReturn(source, requestId) {
  const { retained: tab } = await chrome.storage.session.get('retained');
  if (!tab || active || tab.source !== source || tab.requestId !== requestId) return;
  if (Date.now() >= tab.until) return forgetReturn(tab.tabId);
  const ready = await notifyReturn(tab, 'available');
  if (ready.status === 403) return forgetReturn(tab.tabId);
  if (ready.status !== 200) return;
  const decision = await ready.json();
  const deadline = Math.min(tab.until, Date.parse(decision?.expires_at));
  if (decision?.requested !== true || !(deadline > Date.now()) || active || pairing || busy) return;
  busy = true;
  returning = tab.token;
  let lease;
  try {
    if (await recordingInProgress() || await pendingRequest() ||
        (await chrome.storage.session.get('retained')).retained?.token !== tab.token) return;
    const current = await returnDocument(tab, deadline).catch(() => null);
    if (returning !== tab.token || Date.now() >= deadline) return;
    if (!current) return await notifyReturn(tab, 'blocked');
    const grant = await notifyReturn(tab, 'claim');
    if (grant.status !== 200) return;
    const next = await grant.json();
    const address = returnAddress(next.return_route, source, requestId);
    if (!address || address.api !== tab.api || tab.bridge !== next.bridge_origin || !localOrigin(next.bridge_origin) || !next.pairing_code ||
        !(Date.parse(next.expires_at) > Date.now()) || Date.now() >= deadline || active || pairing ||
        (await chrome.storage.session.get('retained')).retained?.token !== tab.token) return;
    // New authority is restricted to this site, regardless of previous options.
    await pairSelectedTab({
      origin: next.bridge_origin, pairingCode: next.pairing_code, source, tabId: tab.tabId,
      tabURL: current.url, background: tab.background, expectedDocument: current.documentId,
      returnAddress: address,
    }, created => {
      lease = created;
      if (returning !== tab.token) void revoke();
    });
  } catch {
    if (lease && active === lease) await revoke();
  } finally {
    returning = undefined;
    busy = false;
  }
}

chrome.tabs.onReplaced?.addListener((_added, removed) => { void forgetReturn(removed); });
