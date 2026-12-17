const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');

const workerPath = path.join(__dirname, '..', 'templates', 'selected-tab-bridge', 'service-worker.js');
const manifest = require('../templates/selected-tab-bridge/manifest.json');
const workerSource = fs.readFileSync(workerPath, 'utf8');

function deferred() {
  let resolve;
  const promise = new Promise(done => { resolve = done; });
  return { promise, resolve };
}

class MockSocket {
  static OPEN = 1;

  constructor(url, protocols) {
    this.url = url;
    this.protocols = protocols;
    this.readyState = 0;
    this.listeners = new Map();
    this.sent = [];
    setImmediate(() => {
      this.readyState = MockSocket.OPEN;
      this.emit('open', {});
    });
  }

  addEventListener(type, listener) {
    const listeners = this.listeners.get(type) || new Set();
    listeners.add(listener);
    this.listeners.set(type, listeners);
  }

  removeEventListener(type, listener) {
    this.listeners.get(type)?.delete(listener);
  }

  emit(type, event) {
    for (const listener of this.listeners.get(type) || []) listener(event);
  }

  send(raw) {
    const message = JSON.parse(raw);
    this.sent.push(message);
    if (message.type === 'lease') {
      setImmediate(() => this.emit('message', { data: JSON.stringify({ type: this.challenge ? 'reconnect_required' : 'lease_accepted' }) }));
    }
  }

  close() {
    if (this.readyState === 3) return;
    this.readyState = 3;
    this.emit('close', {});
  }

  serverSend(message) {
    this.emit('message', { data: JSON.stringify(message) });
  }
}

function createHarness(options = {}) {
  const runScript = options.runScript;
  let now = Date.now();
  let runtimeListener, externalListener, alarmListener, pending;
  let updatedListener;
  let activatedListener, removedListener;
  let queryOverride = null;
  let scriptCalls = 0;
  let managementCalls = 0;
  let tabUpdates = 0;
  let tabCreateCalls = 0;
  let tabRemoveCalls = 0;
  let cookieWriteCalls = 0;
  const scriptTargets = [];
  const sockets = [];
  let grantNumber = 0;
  const tab = { id: 9, url: 'https://example.test/public/start' };
  const otherTab = { id: 10, url: 'https://mail.example.test/inbox' };
  const signInState = { sessionCookie: 'session-cookie-untouched', localStorageToken: 'local-token-untouched' };
  const grantLifetime = options.grantLifetime ?? 60_000;
  const grant = () => {
    grantNumber += 1;
    return {
      session_id: `session-${grantNumber}`,
      websocket_url: `ws://localhost:9000/browser/bridge/socket?ticket=${grantNumber}`,
      lease_receipt: `lease-${grantNumber}`,
      expires_at: new Date(now + grantLifetime).toISOString(),
      permission_profile: {
        effect: 'act',
        url_allow: options.allow || ['https://example.test/public/*'],
        url_deny: [],
        view: true,
        control: true,
        extension_access: Boolean(options.extensionAccess),
        extension_ids: options.extensionIDs || [],
      },
    };
  };

  const local = options.local || {};
  const opened = [];
  let startup, badge;
  const chrome = {
    action: { async setBadgeText({ text }) { badge = text; } },
    storage: { local: {
      async get() { return local; },
      async set(values) { Object.assign(local, values); },
      async remove(key) { delete local[key]; },
      async setAccessLevel() {},
    }, session: { async get() { return { pending, preparedBy: this.preparedBy, agentGroup: this.agentGroup }; }, async set(values) { if ("pending" in values) pending = values.pending; if ("agentGroup" in values) this.agentGroup = values.agentGroup; if (values.preparedBy) this.preparedBy = values.preparedBy; }, async remove() { pending = undefined; } } },
    alarms: { async clear() {}, async create() {}, onAlarm: { addListener(listener) { alarmListener = listener; } } },
    runtime: {
      id: 'bridge-extension',
      getManifest: () => manifest,
      onStartup: { addListener(listener) { startup = listener; } },
      onInstalled: { addListener() {} },
      onConnectExternal: { addListener(listener) { this.connect = listener; } },
      onMessageExternal: { addListener(listener) { externalListener = listener; } },
      onMessage: { addListener(listener) { runtimeListener = listener; } },
    },
    tabs: {
      onUpdated: { addListener(listener) { updatedListener = listener; } },
      onRemoved: { addListener(listener) { removedListener = listener; } },
      async get(id) { assert.equal(id, tab.id); return { ...tab }; },
      onActivated: { addListener(listener) { activatedListener = listener; } },
      async query() {
        if (queryOverride) return queryOverride();
        return [{ ...tab }];
      },
      async update(tabId, change) {
        tabUpdates += 1;
        if (tabId !== tab.id) throw new Error(`unexpected tab update target ${tabId}`);
        tab.url = change.url;
      },
      async create({ url }) { opened.push(url); tabCreateCalls += 1; return { ...otherTab }; },
      async remove(tabId) {
        tabRemoveCalls += 1;
        if (tabId === otherTab.id) throw new Error('fixture must preserve the unrelated tab');
      },
    },
    scripting: {
      async executeScript(options) {
        if (options.target.documentIds && options.func.toString() === '() => location.href') {
          return [{ documentId: 'doc', result: tab.url }];
        }
        if (options.func.toString().includes('location.origin')) {
          assert.equal(options.target.tabId, tab.id);
          const origin = new URL(tab.url).origin;
          const result = options.func.toString().includes('pageWidth')
            ? { origin, pageWidth: 1600, pageHeight: 900 } : origin;
          return [{ documentId: 'doc', result }];
        }
        scriptCalls += 1;
        if (runScript) return runScript(options);
        scriptTargets.push(options.target?.tabId);
        return [{ result: { ok: true, title: 'Public page', url: tab.url, text: 'ok' } }];
      },
    },
    management: { async getAll() {
      managementCalls += 1;
      return typeof options.inventory === 'function' ? options.inventory() : (options.inventory || []);
    } },
    permissions: { async contains() { return true; }, async request() { return options.permission !== false; } },
    cookies: {
      async set() { cookieWriteCalls += 1; return { value: signInState.sessionCookie }; },
      async remove() { cookieWriteCalls += 1; return { value: signInState.sessionCookie }; },
    },
  };
  class TrackedSocket extends MockSocket {
    constructor(url, protocols) {
      super(url, protocols);
      this.challenge = options.challenge && !sockets.length;
      sockets.push(this);
    }
  }
  class MockDate extends Date {
    static now() { return now; }
  }
  const sandbox = {
    chrome,
    atob, Blob,
    createImageBitmap: async () => ({ width: 800, height: 450, close() {} }),
    crypto: require('node:crypto').webcrypto,
    WebSocket: Object.assign(TrackedSocket, { OPEN: MockSocket.OPEN }),
    URL,
    Date: MockDate,
    AbortController,
    AbortSignal,
    fetch: options.fetch || (async () => ({ ok: true, json: async () => grant() })),
    setTimeout,
    clearTimeout,
    setInterval,
    clearInterval,
    console,
  };
  vm.runInNewContext(workerSource, sandbox, { filename: workerPath });

  async function message(payload) {
    return new Promise(resolve => runtimeListener(payload, {}, resolve));
  }

  async function pair(background = false, acrossSites = false) {
    const result = await message({
      type: 'PAIR_SELECTED_TAB', origin: 'http://localhost:9000', pairingCode: 'one-time-code',
      background, acrossSites, tabId: tab.id, tabURL: tab.url, tabTitle: 'Public page',
    });
    assert.equal(result.error, undefined, result.error);
    return sockets.at(-1);
  }

  return {
    chrome,
    markAgentTab() { vm.runInContext('active.agentTab = true', sandbox); },
    local, startup, opened,
    get badge() { return badge; },
    poll() { return alarmListener({ name: 'host-poll' }); },
    external(payload, sender) { return new Promise(resolve => { if (!externalListener(payload, sender, resolve)) resolve(undefined); }); },
    expire() { alarmListener({ name: "pending" }); },
    isAllowed: sandbox.isAllowed,
    get sockets() { return sockets; },
    get grantCount() { return grantNumber; },
    get scriptCalls() { return scriptCalls; },
    get tabUpdates() { return tabUpdates; },
    get tabCreateCalls() { return tabCreateCalls; },
    get tabRemoveCalls() { return tabRemoveCalls; },
    get cookieWriteCalls() { return cookieWriteCalls; },
    get scriptTargets() { return scriptTargets; },
    get tabState() { return { ...tab }; },
    get otherTabState() { return { ...otherTab }; },
    get signInState() { return { ...signInState }; },
    get managementCalls() { return managementCalls; },
    get now() { return now; },
    set now(value) { now = value; },
    setQueryOverride(callback) { queryOverride = callback; },
    pair,
    message,
    async revoke() { return message({ type: 'REVOKE_SELECTED_TAB' }); },
    async compete() { return message({ type: 'PAIR_SELECTED_TAB', origin: 'http://localhost:9000', pairingCode: 'second-run', tabId: tab.id, tabURL: tab.url, tabTitle: 'Public page' }); },
    commit(url) { tab.url = url; updatedListener(tab.id, { url }); },
    sendScopeEscape() { updatedListener(tab.id, { url: 'https://example.test/private/secret' }); },
    removeTab(id) { removedListener(id); },
    sendActivation(tabId) { activatedListener({ tabId }); },
  };
}

test('competing run cannot revoke or replace the active selected-tab lease', async () => {
  const h = createHarness();
  const first = await h.pair();
  const denied = await h.compete();
  assert.match(denied.error, /Another tab share is active/);
  assert.equal(h.sockets.length, 1);
  assert.equal(first.readyState, MockSocket.OPEN);
  await h.revoke();
});

test('temporary socket loss reconnects the same lease within its expiry', async () => {
  const h = createHarness();
  const original = await h.pair();
  original.close();
  const deadline = Date.now() + 3000;
  while (h.sockets.length < 2 && Date.now() < deadline) {
    await new Promise(resolve => setTimeout(resolve, 10));
  }
  assert.equal(h.sockets.length, 2);
  const reconnected = h.sockets[1];
  while (reconnected.readyState !== MockSocket.OPEN && Date.now() < deadline) {
    await new Promise(resolve => setTimeout(resolve, 10));
  }
  assert.equal(reconnected.readyState, MockSocket.OPEN);
  assert.equal(h.grantCount, 1, 'reconnect must not mint a second browser grant');
  assert.deepEqual(reconnected.sent[0], { type: 'lease', lease_receipt: 'lease-1', tab_id: '9', document_id: 'doc', origin: 'https://example.test' });
  await h.revoke();
  assert.equal(reconnected.readyState, 3);
});

test('local revoke cancels an admitted command before it reaches the page', async () => {
  const h = createHarness();
  const socket = await h.pair();
  const queryReached = deferred();
  const finishQuery = deferred();
  h.setQueryOverride(() => { queryReached.resolve(); return finishQuery.promise; });
  socket.serverSend({ type: 'act', request_id: 'act-1', action: { type: 'click', selector: '#continue' } });
  await queryReached.promise;
  await h.revoke();
  finishQuery.resolve([{ id: 9, url: 'https://example.test/public/start' }]);
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(h.scriptCalls, 0);
  assert.equal(socket.readyState, 3);
});

test('scope escape revokes a queued action before page script dispatch', async () => {
  const h = createHarness();
  const socket = await h.pair();
  const queryReached = deferred();
  const finishQuery = deferred();
  h.setQueryOverride(() => { queryReached.resolve(); return finishQuery.promise; });
  socket.serverSend({ type: 'act', request_id: 'act-2', action: { type: 'click', selector: '#continue' } });
  await queryReached.promise;
  h.sendScopeEscape();
  finishQuery.resolve([{ id: 9, url: 'https://example.test/private/secret' }]);
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(h.scriptCalls, 0);
  assert.equal(socket.readyState, 3);
});

test('expired selected-tab lease cannot dispatch an action', async () => {
  const h = createHarness({ grantLifetime: 1000 });
  const socket = await h.pair();
  h.now += 1000;
  socket.serverSend({ type: 'act', request_id: 'act-3', action: { type: 'click', selector: '#continue' } });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(h.scriptCalls, 0);
  assert.equal(socket.readyState, 3);
});

test('reports only allowlisted extensions with explicitly sourced active permissions', async () => {
  const h = createHarness({
    extensionAccess: true,
    extensionIDs: ['allowed-extension', 'disabled-extension'],
    inventory: [
      { id: 'allowed-extension', type: 'extension', name: 'Allowed', version: '2.0', enabled: true, permissions: ['storage', 'activeTab'], hostPermissions: ['https://example.test/*'] },
      { id: 'disabled-extension', type: 'extension', name: 'Disabled', version: '1.5', enabled: false, permissions: ['tabs'], hostPermissions: ['<all_urls>'] },
      { id: 'other-extension', type: 'extension', name: 'Other', version: '1.0', enabled: true, permissions: ['tabs'], hostPermissions: ['<all_urls>'] },
      { id: 'bridge-extension', type: 'extension', name: 'Bridge', version: '1.0', enabled: true, permissions: ['management'], hostPermissions: [] },
    ],
  });
  const socket = await h.pair();
  assert.equal(socket.sent.some(message => message.type === 'extension_inventory'), false, 'pairing must not cache a permission snapshot');
  socket.serverSend({ type: 'extension_inventory', request_id: 'inventory-1' });
  await new Promise(resolve => setTimeout(resolve, 0));
  const inventoryMessage = socket.sent.find(message => message.type === 'extension_inventory');
  assert.ok(inventoryMessage, 'inventory should be returned for an explicitly authorized profile');
  assert.equal(inventoryMessage.request_id, 'inventory-1');
  assert.ok(Number.isFinite(Date.parse(inventoryMessage.observed_at)), 'snapshot should carry its browser observation time');
  assert.deepEqual(JSON.parse(JSON.stringify(inventoryMessage.extensions)), [{
    id: 'allowed-extension', name: 'Allowed', version: '2.0', enabled: true,
    permissions: ['storage', 'activeTab'], hostPermissions: ['https://example.test/*'],
    permission_evidence: { status: 'effective', source: 'chrome.management.getAll', scope: 'grant_set_only', per_tab_site_access: 'not_measured' },
  }, {
    id: 'disabled-extension', name: 'Disabled', version: '1.5', enabled: false,
    permissions: [], hostPermissions: [],
    permission_evidence: { status: 'unavailable', source: 'chrome.management.getAll', scope: 'unavailable', per_tab_site_access: 'not_measured' },
  }]);
  await h.revoke();
});

test('scope escape during permission inventory cannot release stale browser data', async () => {
  const reached = deferred();
  let finish;
  const pending = new Promise(resolve => { finish = resolve; });
  const h = createHarness({
    extensionAccess: true,
    extensionIDs: ['allowed-extension'],
    inventory: () => { reached.resolve(); return pending; },
  });
  const socket = await h.pair();
  socket.serverSend({ type: 'extension_inventory', request_id: 'inventory-scope-loss' });
  await reached.promise;
  h.sendScopeEscape();
  finish([{ id: 'allowed-extension', type: 'extension', name: 'Allowed', version: '2.0', enabled: true, permissions: ['storage'], hostPermissions: [] }]);
  await new Promise(resolve => setTimeout(resolve, 0));
  assert.equal(socket.sent.some(message => message.type === 'extension_inventory'), false);
  assert.equal(socket.readyState, 3);
  assert.equal(h.managementCalls, 1);
});

test('expired lease cannot answer a permission inventory request', async () => {
  const h = createHarness({ grantLifetime: 1000, extensionAccess: true, extensionIDs: ['allowed-extension'] });
  const socket = await h.pair();
  h.now += 1000;
  socket.serverSend({ type: 'extension_inventory', request_id: 'inventory-expired' });
  await new Promise(resolve => setTimeout(resolve, 0));
  assert.equal(h.managementCalls, 0);
  assert.equal(socket.sent.some(message => message.type === 'extension_inventory'), false);
  assert.equal(socket.readyState, 3);
});

test('handoff and broker revoke block later input while preserving other tabs and sign-in state', async () => {
  const h = createHarness();
  const socket = await h.pair();
  const originalSignInState = h.signInState;
  const originalOtherTab = h.otherTabState;

  socket.serverSend({ type: 'act', request_id: 'act-before-handoff', action: { type: 'type', selector: '#search', value: 'query' } });
  const actionDeadline = Date.now() + 1000;
  while (h.scriptCalls === 0 && Date.now() < actionDeadline) await new Promise(resolve => setImmediate(resolve));
  assert.equal(h.scriptCalls, 1, 'a scoped selected-tab action should work before handoff');
  assert.deepEqual(h.scriptTargets, [9], 'page script must target only the consented tab');

  socket.serverSend({ type: 'handoff', request_id: 'handoff-1' });
  const handoffDeadline = Date.now() + 1000;
  while (!socket.sent.some(message => message.type === 'handoff_complete') && Date.now() < handoffDeadline) {
    await new Promise(resolve => setImmediate(resolve));
  }
  assert.ok(socket.sent.some(message => message.type === 'handoff_complete'), 'handoff should complete');
  socket.serverSend({ type: 'act', request_id: 'act-after-handoff', action: { type: 'type', selector: '#search', value: 'blocked' } });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(h.scriptCalls, 1, 'observe-only handoff must deny subsequent input');

  socket.serverSend({ type: 'revoke' });
  const revokeDeadline = Date.now() + 1000;
  while (socket.readyState !== 3 && Date.now() < revokeDeadline) await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.readyState, 3, 'broker revoke should close the selected-tab lease');
  socket.serverSend({ type: 'act', request_id: 'act-after-revoke', action: { type: 'type', selector: '#search', value: 'blocked' } });
  await new Promise(resolve => setImmediate(resolve));

  assert.equal(h.scriptCalls, 1, 'revoked lease must not dispatch later input');
  assert.equal(h.tabCreateCalls, 0);
  assert.equal(h.tabRemoveCalls, 0);
  assert.equal(h.cookieWriteCalls, 0);
  assert.deepEqual(h.otherTabState, originalOtherTab, 'unrelated tab state must remain intact');
  assert.deepEqual(h.signInState, originalSignInState, 'sign-in state must remain intact');
});

test('preview targets the approved tab and drops a frame on tab switch', async () => {
  const h = createHarness();
  const socket = await h.pair();
  const targets = [];
  h.chrome.offscreen = { async hasDocument() { return true; }, async closeDocument() {} };
  h.chrome.tabCapture = { async getMediaStreamId({ targetTabId }) { targets.push(targetTabId); return 'stream'; } };
  h.chrome.runtime.sendMessage = async () => ({ data: 'frame' });
  socket.serverSend({ type: 'preview', request_id: 'one' });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.sent.at(-1).selected_tab.screenshot.data, 'frame');
  h.chrome.runtime.sendMessage = async () => {
    h.setQueryOverride(async () => [h.otherTabState]);
    return { data: 'discard' };
  };
  socket.serverSend({ type: 'preview', request_id: 'two' });
  await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(targets, [9]);
  assert.equal(socket.sent.filter(m => m.type === 'previewed').length, 1);
  await h.revoke();
});

test('switching tabs stops the default share', async () => {
  const h = createHarness();
  const socket = await h.pair();
  h.sendActivation(10);
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.readyState, 3);
});

test('background opt-in stays pinned to the original tab until closed', async () => {
  const h = createHarness();
  const socket = await h.pair(true);
  h.setQueryOverride(async () => [h.otherTabState]);
  h.sendActivation(10);
  socket.serverSend({ type: 'scope_check', request_id: 'pinned' });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.sent.find(msg => msg.request_id === 'pinned')?.url, 'https://example.test/public/start');
  h.removeTab(9);
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.readyState, 3);
});

test('pair confirms the same document on a second socket when challenged', async () => {
  const h = createHarness({ challenge: true });
  const second = await h.pair();
  assert.equal(h.sockets.length, 2);
  assert.equal(h.sockets[0].readyState, 3);
  assert.deepEqual(second.sent[0], h.sockets[0].sent[0]);
  second.serverSend({ type: 'revoke' });
});

test('declining the Chrome prompt leaves the pairing code unused', async () => {
  const h = createHarness({ permission: false });
  const reply = await h.message({
    type: 'PAIR_SELECTED_TAB', origin: 'http://localhost:9000', pairingCode: 'one-time-code',
    tabId: 9, tabURL: 'https://example.test/public/start',
  });
  assert.match(reply.error, /permission was not granted/);
  assert.equal(h.grantCount, 0);
  assert.equal(h.sockets.length, 0);
});

test('matches the granted origin and port exactly unless the owner granted wildcard hosts', () => {
  const { isAllowed } = createHarness();
  const check = (pattern, url) => isAllowed({ url_allow: [pattern] }, url);
  assert.equal(check('http://*/*', 'http://127.0.0.1:37961/'), true);
  assert.equal(check('https://*/*', 'http://example.org/'), false);
  assert.equal(check('https://example.org/*', 'https://example.org:8443/'), false);
  assert.equal(check('https://example.org:8443/*', 'https://example.org:8443/'), true);
  assert.equal(check('https://*:443/*', 'https://example.org:8443/'), false);
});

test('popup can recover sharing status after Chrome closes it for permission approval', async () => {
  const h = createHarness();
  const status = () => h.message({ type: 'SELECTED_TAB_STATUS' });
  assert.equal((await status()).sharing, false);
  await h.pair();
  assert.equal((await status()).connected, true);
  assert.deepEqual(Object.keys(await status()).sort(), ['connected', 'expiresAt', 'sharing']);
  await h.revoke();
  assert.equal((await status()).sharing, false);
});

test('only top-level local apps can prepare a short-lived request, never start sharing', async () => {
  const h = createHarness();
  const sender = { frameId: 0, tab: {}, origin: 'http://localhost:8000', url: 'http://localhost:8000/app' };
  const request = { type: 'VROOLI_BRIDGE_PREPARE', pairing_code: 'abc', bridge_origin: 'http://localhost:9000', expires_at: new Date(h.now + 5000).toISOString() };
  assert.equal(await h.external(request, { ...sender, frameId: 1 }), undefined);
  assert.equal(await h.external(request, { ...sender, origin: 'https://example.com', url: 'https://example.com/' }), undefined);
  assert.equal((await h.external({ ...request, bridge_origin: 'https://example.com' }, sender)).ok, false);
  assert.equal((await h.external(request, sender)).ok, true);
  assert.equal((await h.external({ ...request, pairing_code: 'xyz' }, sender)).ok, false);
  assert.equal(h.grantCount, 0);
  h.now += 6000;
  h.expire();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal((await h.chrome.storage.session.get()).pending, undefined);
  assert.equal((await h.external(request, sender)).ok, false);
  const next = { ...request, expires_at: new Date(h.now + 5000).toISOString() };
  assert.equal((await h.external(next, sender)).ok, true);
  try {
    const result = await h.message({ type: 'PAIR_SELECTED_TAB', prepared: true, source: sender.origin, origin: next.bridge_origin, pairingCode: 'abc', expiresAt: Date.parse(next.expires_at), tabId: h.tabState.id, tabURL: h.tabState.url });
    assert.equal(result.ok, true);
    assert.equal((await h.chrome.storage.session.get()).pending, undefined);
    assert.equal((await h.external(next, sender)).ok, false);
  } finally { await h.revoke(); }
});

const source = 'http://localhost:8000';
const api = 'http://127.0.0.1:8888';
const token = 'a'.repeat(64);
const sender = { frameId: 0, tab: {}, origin: source, url: source + '/app' };
const hostRequest = h => ({
  request_id: 'run-1', pairing_code: 'one-time', bridge_origin: 'http://localhost:9000',
  expires_at: new Date(h.now + 5000).toISOString(), destination: 'existing',
});

test('host registration requires a live local offer, permission and explicit separate approval', async () => {
  const calls = [];
  const fetch = async (url, options) => {
    calls.push({ url, options });
    return { ok: true, status: 204 };
  };
  for (const permission of [false, true]) {
    const h = createHarness({ fetch, permission });
    assert.equal((await h.external({ type: 'VROOLI_BRIDGE_STATUS' }, sender)).registration, true);
    const request = { type: 'VROOLI_BRIDGE_PREPARE', ...hostRequest(h), registration_origin: api, registration_code: token };
    const remember = { type: 'REMEMBER_HOST', api, source, code: request.pairing_code, origin: request.bridge_origin, expiresAt: Date.parse(request.expires_at) };
    assert.equal((await h.message(remember)).ok, false);
    assert.equal((await h.external(request, sender)).ok, true);
    assert.equal((await h.message({ ...remember, api: 'https://example.org' })).ok, false);
    assert.equal(calls.length, 0);
    assert.equal((await h.message(remember)).ok, permission);
    if (!permission) continue;
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(h.local.host.token, token);
    assert.equal((await h.chrome.storage.session.get()).pending.registrationCode, undefined);
    assert.equal((await h.message({ type: 'FORGET_HOST', source })).ok, true);
    assert.equal(h.local.host, undefined);
    assert.deepEqual(calls.map(call => call.url), ['register', 'unregister'].map(action => api + '/api/v1/browser/hosts/' + action));
    for (const { options } of calls) {
      assert.equal(options.body, JSON.stringify({ token }));
      assert.equal(options.method, 'POST');
      assert.equal(options.credentials, 'omit');
      assert.equal(options.redirect, 'error');
      assert.equal(options.cache, 'no-store');
    }
  }
});

test('restart resumes requests with only fixed destinations and never reads a tab or pairs', async () => {
  for (const [destination, expected] of [
    ['existing', []], ['new-tab', [source + '/chrome-tab.html']],
    ['google-cloud', ['https://console.cloud.google.com/auth/overview']],
  ]) {
    let status = 200;
    let fields = { destination: 'https://example.org' };
    const h = createHarness({ local: { host: { source, api, token } },
      fetch: async () => ({ status, json: async () => ({ ...hostRequest(h), ...fields }) }) });
    let reads = 0;
    h.setQueryOverride(() => { reads++; return []; });
    await h.startup();
    fields = { destination, bridge_origin: 'https://example.org' };
    await h.poll();
    fields = { destination, expires_at: new Date(h.now - 10).toISOString() };
    await h.poll();
    assert.equal((await h.chrome.storage.session.get()).pending, undefined);
    fields = { destination };
    await h.poll();
    fields = { destination: 'new-tab', pairing_code: 'replacement' };
    await h.poll();
    assert.equal((await h.chrome.storage.session.get()).pending.code, 'one-time');
    assert.equal(h.badge, '?');
    assert.deepEqual(h.opened, expected);
    assert.equal(reads, 0);
    assert.equal(h.sockets.length, 0);
    status = 403;
    h.now += 6000;
    h.expire();
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(h.local.host, undefined);
    assert.equal((await h.chrome.storage.session.get()).pending, undefined);
    assert.equal(h.badge, '');
  }
});

test('forgetting during a poll discards even a late successful response', async () => {
  const ready = deferred();
  const result = deferred();
  const h = createHarness({
    local: { host: { source, api, token } },
    fetch: async url => {
      if (url.endsWith('/unregister')) throw new Error('offline');
      ready.resolve();
      return result.promise;
    },
  });
  const poll = h.startup();
  await ready.promise;
  const reply = await h.message({ type: 'FORGET_HOST', source });
  assert.equal(reply.ok, true);
  assert.equal(reply.offline, true);
  result.resolve({ status: 200, json: async () => ({ ...hostRequest(h), destination: 'new-tab' }) });
  await poll;
  assert.equal(h.local.host, undefined);
  assert.equal((await h.chrome.storage.session.get()).pending, undefined);
  assert.deepEqual(h.opened, []);
});

test('registration retries offline and only advertises availability after a share ends', async () => {
  const actions = [];
  const h = createHarness({ fetch: async url => {
    const action = url.split('/').pop();
    actions.push(action);
    if (actions.length === 1) throw new Error('offline');
    if (action === 'pair') return { ok: true, json: async () => ({
      session_id: 'session', websocket_url: 'ws://localhost:9000/browser/bridge/socket',
      lease_receipt: 'lease', expires_at: new Date(h.now + 60_000).toISOString(),
      permission_profile: { url_allow: ['https://example.test/public/*'] },
    }) };
    return { status: action === 'poll' ? 403 : 204 };
  } });
  const request = { ...hostRequest(h), type: 'VROOLI_BRIDGE_PREPARE', registration_origin: api, registration_code: token };
  assert.equal((await h.external(request, sender)).ok, true);
  const result = await h.message({ type: 'REMEMBER_HOST', source, api, origin: request.bridge_origin,
    code: request.pairing_code, expiresAt: Date.parse(request.expires_at) });
  assert.equal(result.ok, true);
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(h.local.host.registering, true);
  await h.poll();
  assert.equal(h.local.host.registering, false);
  await h.poll();
  assert.deepEqual(actions, ['register', 'register']);
  await h.pair();
  try {
    await h.poll();
    assert.deepEqual(actions, ['register', 'register', 'pair']);
  } finally { await h.revoke(); }
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(actions.at(-1), 'poll');
  assert.equal(h.local.host, undefined);
});

test('bounded scroll targets the shared tab and the container under the point', async () => {
  const moves = [];
  const h = createHarness({ runScript({ target, func, args }) {
    assert.equal(target.tabId, 9);
    const panel = { scrollHeight: 500, clientHeight: 200, scrollBy: move => moves.push({ ...move }) };
    return [{ result: vm.runInNewContext('(' + func + ')(...args)', {
      args, location: { href: 'https://example.test/public/start' },
      document: { elementFromPoint: (x, y) => x === 20 && y === 30 ? { parentElement: panel } : null },
      getComputedStyle: () => ({ overflowY: 'auto' }),
    }) }];
  } });
  const socket = await h.pair();
  for (const delta_y of [0, -10001, 0.25, -500]) {
    socket.serverSend({ type: 'act', request_id: String(delta_y), action: { type: 'scroll', x: 20, y: 30, delta_y } });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(socket.sent.at(-1).type, delta_y === -500 ? 'action_complete' : 'denied');
  }
  assert.equal(h.scriptCalls, 1);
  assert.deepEqual(moves, [{ left: 0, top: -500, behavior: 'instant' }]);
  await h.revoke();
});

test('popup guides idle and expired users, gates manual pairing and reacts to incoming requests', async () => {
  const directory = path.dirname(workerPath);
  const html = fs.readFileSync(path.join(directory, 'popup.html'), 'utf8');
  assert.match(html, /<section id="options" hidden>[\s\S]*?id="agent-tabs"[\s\S]*?id="background"/);
  const nodes = {};
  for (const [, id] of html.matchAll(/id="([\w-]+)"/g)) {
    nodes[id] = { value: '', dataset: {}, open: false, setAttribute() {}, addEventListener(name, fn) { this[name] = fn; } };
  }
  let host, pending, changed, expire, connecting = false, destinations = [];
  const sent = [];
  const chrome = {
    storage: {
      local: { get(key, cb) { return cb ? cb({}) : { host }; }, set() {} },
      session: { get() { return { pending }; } },
      onChanged: { addListener(fn) { changed = fn; } },
    },
    permissions: { async contains() { return false; }, async request() { return true; } },
    tabs: { query: async () => [{ id: 1, url: 'https://example.test/' }] },
    runtime: { getManifest: () => manifest, sendMessage(message) {
      if (message.type === 'SELECTED_TAB_STATUS') return { sharing: false, pairing: connecting, workspaces: destinations };
      sent.push(message);
      if (message.type === 'SET_AGENT_TABS') host.agentTabs = message.enabled;
      return { ok: true };
    } },
  };
  vm.runInNewContext(fs.readFileSync(path.join(directory, 'popup.js'), 'utf8'), {
    chrome, URL, document: { querySelector: selector => nodes[selector.slice(1)] },
    setTimeout(fn) { expire = fn; }, clearTimeout() {},
  });
  const flush = () => new Promise(resolve => setImmediate(resolve));
  await flush();
  assert.equal(nodes.guide.hidden, false);
  assert.equal(nodes.approval.hidden, true);
  assert.equal(nodes['agent-options'].hidden, true);
  host = { source };
  changed({ host: {} }, 'local');
  await flush();
  const toggle = nodes['agent-tabs'];
  assert.equal(nodes['agent-options'].hidden, false);
  assert.equal(toggle.checked, false);
  chrome.permissions.request = async () => { throw Error('Popup cannot own this prompt'); };
  toggle.checked = true;
  await toggle.change();
  assert.deepEqual({ ...sent.pop() }, { type: 'SET_AGENT_TABS', enabled: true, source });
  assert.equal(toggle.checked, true);
  chrome.permissions.request = async () => { throw Error('Unexpected prompt'); };
  toggle.checked = false;
  await toggle.change();
  assert.deepEqual({ ...sent.pop() }, { type: 'SET_AGENT_TABS', enabled: false, source });
  host = undefined;
  destinations = [{ key: 'choice', source, label: 'Console' }];
  changed({ pending: {} }, 'session');
  await flush();
  assert.equal(nodes.share.disabled, false);
  assert.equal(nodes.background.checked, true);
  assert.equal(nodes.title.textContent, 'Console');
  assert.equal(nodes['agent-options'].hidden, false);
  assert.equal(nodes['agent-source'].textContent, source);
  toggle.checked = true;
  await toggle.change();
  assert.deepEqual({ ...sent.pop() }, { type: 'ENABLE_AGENT_TABS', source, workspace: 'choice' });
  assert.equal(nodes.request.textContent, source);
  chrome.permissions.request = () => new Promise(() => {});
  nodes.follow.checked = true;
  const blocked = nodes.follow.change();
  assert.equal(nodes.share.disabled, false);
  expire();
  await blocked;
  assert.equal(nodes.follow.checked, false);
  assert.equal(nodes['site-settings'].hidden, false);
  chrome.permissions.request = async () => true;
  await nodes.share.click();
  assert.equal(sent[0].type, 'SHARE_FROM_CHROME');
  assert.equal(sent[0].workspace, 'choice');
  sent.pop();
  destinations = [];
  changed({ pending: {} }, 'session');
  await flush();
  nodes.manual.open = true;
  nodes.manual.toggle();
  assert.equal(nodes.share.disabled, true);
  nodes.origin.value = 'http://localhost';
  nodes['pairing-code'].value = 'manual';
  nodes['pairing-code'].input();
  await nodes.share.click();
  assert.equal(sent[0].pairingCode, 'manual');
  assert.equal(nodes.share.disabled, true);

  pending = { source: 'http://localhost', api: 'http://localhost', registrationOnly: true, registrationCode: 'register', expiresAt: Date.now() + 60000 };
  changed({ pending: {} }, 'session');
  await flush();
  assert.equal(nodes.remember.hidden, false);
  assert.equal(nodes.manual.hidden, true);
  assert.equal(nodes.approval.hidden, true);
  assert.equal(nodes.share.disabled, true);
  assert.doesNotMatch(nodes.request.textContent, /undefined/);

  nodes.background.checked = true;
  pending = { code: 'incoming', origin: 'http://localhost', source: 'http://localhost', expiresAt: Date.now() + 60000 };
  changed({ pending: {} }, 'session');
  await flush();
  assert.equal(nodes.manual.open, false);
  assert.equal(nodes.background.checked, true);
  assert.equal(nodes.share.disabled, false);
  assert.equal(nodes.approval.hidden, false);
  nodes.follow.checked = true;
  await nodes.follow.change();
  assert.match(nodes['follow-info'].textContent, /Enabled/);
  await nodes.share.click();
  assert.equal(sent.at(-1).acrossSites, true);
  sent.pop();
  nodes.follow.checked = false;
  await nodes.follow.change();
  chrome.tabs.query = () => new Promise(() => {});
  const hung = nodes.share.click();
  expire();
  await hung;
  assert.match(nodes.status.textContent, /did not return this tab/);
  assert.equal(nodes.share.disabled, false);
  assert.equal(sent.length, 1);
  connecting = true;
  changed({ pending: {} }, 'session');
  await flush();
  assert.equal(nodes.pair.hidden, true);
  assert.match(nodes.title.textContent, /Connecting/);
  assert.ok(nodes.version.textContent.includes(manifest.version));
  connecting = false;
  pending.expiresAt = Date.now() - 1;
  await expire();
  assert.equal(nodes.waiting.textContent, 'Request expired');
  assert.equal(nodes.guide.hidden, false);
  assert.equal(nodes.approval.hidden, true);
  assert.equal(nodes.share.disabled, true);
});

test('agent opt-in registers through the selected workspace without sharing a personal tab', async () => {
  const h = createHarness({ fetch: async () => ({ status: 204, ok: true }) });
  let receive, sent;
  const page = { ...sender, tab: { id: 17 } };
  h.chrome.runtime.onConnectExternal.connect({
    name: 'vrooli-tab-share', sender: page,
    onMessage: { addListener(fn) { receive = fn; } },
    onDisconnect: { addListener() {} },
    postMessage(message) { sent = message; },
  });
  receive({ type: 'READY', id: 'run-1' });
  const [target] = (await h.message({ type: 'SELECTED_TAB_STATUS' })).workspaces;
  const enabling = h.message({ type: 'ENABLE_AGENT_TABS', source, workspace: target.key });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(sent.type, 'REGISTER');
  const offer = { type: 'VROOLI_BRIDGE_REGISTER', registration_origin: api, registration_code: token, expires_at: hostRequest(h).expires_at };
  assert.equal((await h.external(offer, { ...page, tab: { id: 18 } })).ok, false);
  assert.equal((await h.external(offer, page)).ok, true);
  receive({ type: 'REGISTERED', id: 'run-1', result: 'register' });
  assert.equal((await enabling).ok, true);
  assert.equal(h.local.host.agentTabs, true);
  assert.equal(h.grantCount, 0);
  assert.equal((await h.chrome.storage.session.get()).pending, undefined);
  await new Promise(resolve => setImmediate(resolve));
  await h.message({ type: 'FORGET_HOST', source });
});

test('idle registration needs no agent browser, never authorizes a tab, and yields to a real request', async () => {
  const h = createHarness({ permission: true, fetch: async () => ({ status: 204, ok: true }) });
  const offer = { type: 'VROOLI_BRIDGE_REGISTER', registration_origin: api, registration_code: token, expires_at: hostRequest(h).expires_at };
  assert.equal((await h.external({ ...offer, registration_origin: 'https://example.org' }, sender)).ok, false);
  assert.equal((await h.external(offer, sender)).ok, true);
  const { pending } = await h.chrome.storage.session.get();
  assert.equal(pending.registrationOnly, true);
  assert.equal(pending.code, undefined);
  assert.equal(h.local.host, undefined);
  assert.equal((await h.message({ type: 'REMEMBER_HOST', source, api, expiresAt: pending.expiresAt })).ok, true);
  assert.equal((await h.chrome.storage.session.get()).pending, undefined);
  assert.equal(h.local.host.token, token);
  await new Promise(resolve => setImmediate(resolve));
  await h.message({ type: "FORGET_HOST", source });
  const next = createHarness();
  const request = { type: 'VROOLI_BRIDGE_PREPARE', ...hostRequest(next) };
  assert.equal((await next.external({ ...offer, expires_at: request.expires_at }, sender)).ok, true);
  assert.equal((await next.external(request, sender)).ok, true);
  assert.equal((await next.external(offer, sender)).ok, false);
  assert.equal((await next.chrome.storage.session.get()).pending.code, request.pairing_code);
});

test('reopening during permission approval joins the same share without duplicating a grant', async () => {
  const h = createHarness();
  let approve;
  let prompts = 0;
  h.chrome.permissions.request = () => new Promise(resolve => { prompts++; approve = resolve; });
  const first = h.pair();
  const second = h.pair();
  assert.equal((await h.message({ type: 'SELECTED_TAB_STATUS' })).pairing, true);
  assert.match((await h.compete()).error, /first tab/);
  assert.equal(prompts, 1);
  approve(true);
  try {
    assert.equal(await first, await second);
    assert.equal(h.grantCount, 1);
    assert.equal(h.sockets.length, 1);
  } finally { await h.revoke(); }
});

test('a badge update in progress does not lose an approved click', async () => {
  const h = createHarness();
  let finish;
  h.chrome.action.setBadgeText = ({text}) => text === '?' ? new Promise(resolve => { finish = resolve; }) : Promise.resolve();
  const preparing = h.external({ ...hostRequest(h), type: 'VROOLI_BRIDGE_PREPARE' }, sender);
  await new Promise(resolve => setImmediate(resolve));
  const { pending } = await h.chrome.storage.session.get();
  const result = h.message({ type: 'PAIR_SELECTED_TAB', prepared: true, source, origin: pending.origin,
    pairingCode: pending.code, expiresAt: pending.expiresAt, tabId: h.tabState.id, tabURL: h.tabState.url });
  await new Promise(resolve => setImmediate(resolve));
  finish();
  await preparing;
  try { assert.equal((await result).ok, true); } finally { await h.revoke(); }
});

test('a failed fetch releases the worker and reports the recovery action after popup closure', async () => {
  const h = createHarness({ fetch: async (_, init) => {
    assert.ok(init.signal);
    throw new Error('offline');
  } });
  await h.compete();
  const status = await h.message({ type: 'SELECTED_TAB_STATUS' });
  assert.equal(status.pairing, false);
  assert.match(status.error, /Connect Chrome/);
  const info = await h.external({ type: 'VROOLI_BRIDGE_STATUS' }, sender);
  assert.equal(info.extensionVersion, manifest.version);
  assert.equal((await h.external({ ...hostRequest(h), type: 'VROOLI_BRIDGE_PREPARE' }, sender)).ok, true);
  assert.equal((await h.message({ type: 'SELECTED_TAB_STATUS' })).error, undefined);
});

test('only a fresh extension session requests automatic recovery, never a consumed share', async () => {
  const h = createHarness();
  const check = () => h.external({ type: 'VROOLI_BRIDGE_CHECK', request_id: 'run-1' }, sender);
  assert.equal((await check()).reset, true);
  await h.external({ ...hostRequest(h), type: 'VROOLI_BRIDGE_PREPARE' }, sender);
  assert.equal((await check()).reset, false);
  await h.pair();
  await h.revoke();
  assert.equal((await check()).reset, false);
});

test('a prepared local share uses the pinned CORS endpoint even if permission prompts hang', async () => {
  let requests = 0;
  const h = createHarness({ fetch: async (url, init) => {
    requests++;
    assert.equal(url, 'http://localhost:9000/api/v1/browser/bridge/pair');
    assert.equal(init.mode, 'cors');
    assert.equal(init.credentials, 'omit');
    return { ok: false, status: 403 };
  } });
  let prompts = 0;
  h.chrome.permissions.request = () => { prompts++; return new Promise(() => {}); };
  const request = hostRequest(h);
  await h.external({ ...request, type: 'VROOLI_BRIDGE_PREPARE' }, sender);
  const approval = { type: 'PAIR_SELECTED_TAB', prepared: true, source, origin: request.bridge_origin,
    pairingCode: request.pairing_code, expiresAt: Date.parse(request.expires_at), tabId: h.tabState.id, tabURL: h.tabState.url };
  assert.match((await h.message({ ...approval, pairingCode: 'wrong' })).error, /changed or expired/);
  assert.equal(requests, 0);
  assert.match((await h.message(approval)).error, /403/);
  assert.equal(prompts, 0);
  assert.equal(requests, 1);
});

test('repeated background previews capture only the explicitly shared tab', async () => {
  const h = createHarness();
  const socket = await h.pair(true);
  h.setQueryOverride(async () => [h.otherTabState]);
  h.sendActivation(10);
  const targets = [];
  let open = false;
  h.chrome.offscreen = {
    async hasDocument() { return open; },
    async createDocument() { open = true; },
    async closeDocument() { open = false; },
  };
  h.chrome.tabCapture = { async getMediaStreamId({ targetTabId }) {
    targets.push(targetTabId);
    return String(targets.length);
  } };
  let requests = 0;
  h.chrome.runtime.sendMessage = async message => {
    assert.equal(message.streamId, requests === 0 ? '1' : undefined);
    return { data: String(++requests) };
  };
  for (const id of ['1', '2']) {
    socket.serverSend({ type: 'preview', request_id: id });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(socket.sent.at(-1).selected_tab.screenshot.data, id);
    assert.equal(open, true);
  }
  assert.deepEqual(targets, [9]);
  await h.revoke();
  assert.equal(open, false);
});

test('offscreen capture reads without painting and releases even late frames after timeout', async () => {
  let receive, timeout, stopped = 0, closed = 0;
  const track = { stop() { stopped++; } };
  const bitmap = { width: 1920, height: 1080, close() { closed++; } };
  let next = Promise.resolve(bitmap);
  vm.runInNewContext(fs.readFileSync(path.join(path.dirname(workerPath), 'preview.js'), 'utf8'), {
    chrome: { runtime: { id: 'self', onMessage: { addListener(fn) { receive = fn; } } } },
    AbortController, setTimeout(fn) { timeout = fn; }, clearTimeout() {},
    navigator: { mediaDevices: { async getUserMedia() {
      return { getTracks: () => [track], getVideoTracks: () => [track] };
    } } },
    ImageCapture: class { grabFrame() { return next; } },
    document: { createElement(tag) {
      assert.equal(tag, 'canvas');
      return { getContext: () => ({ drawImage() {} }), toDataURL: () => 'data:image/jpeg;base64,encoded' };
    } },
  });
  const replies = [];
  const request = streamId => receive({ type: 'TAB_SNAPSHOT', sessionId: 'share', expiresAt: Date.now() + 60000, streamId }, { id: 'self' }, frame => replies.push(frame));
  request("token");
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(stopped, 0);
  assert.equal(replies[0].width, 1280);
  assert.equal(replies[0].height, 720);
  const pending = deferred();
  next = pending.promise;
  request();
  await new Promise(resolve => setImmediate(resolve));
  timeout();
  assert.equal(stopped, 1);
  pending.resolve(bitmap);
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(closed, 2);
  assert.equal(replies.length, 2);
  assert.equal(replies[1], null);

  // A new capture after recovery is released even if the viewer simply leaves.
  next = Promise.resolve(bitmap);
  request("replacement");
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(replies[2].width, 1280);
  assert.equal(stopped, 1);
  timeout();
  assert.equal(stopped, 2);
  request();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(replies[3], null);
});

test('live input binds to preview URL, dimensions and Chrome document and respects handoff', async () => {
  const events = [];
  let liveWidth = 1600;
  const url = 'https://example.test/public/start';
  const field = {
    closest: () => null, focus() {}, matches: selector => selector.startsWith('textarea'),
    dispatchEvent(event) { events.push(event); return true; },
  };
  const h = createHarness({ runScript({ target, func, args }) {
    assert.equal(target.tabId, 9);
    assert.equal(target.documentIds[0], 'doc');
    class Event { constructor(type, options) { Object.assign(this, options, { type }); } }
    return [{ result: vm.runInNewContext('(' + func + ')(...args)', {
      args, location: { href: url, reload: () => events.push('reload') },
      navigation: {
        currentEntry: { index: 1 },
        entries: () => [{ key: 'back', url: url + '/prev' }, { key: 'here', url }, { key: 'forward', url: 'https://example.test/private' }],
        traverseTo: key => events.push(key),
      }, innerWidth: liveWidth, innerHeight: 900, window: { scrollBy: event => events.push(event) },
      getComputedStyle: () => ({}),
      MouseEvent: Event, KeyboardEvent: Event,
      document: {
        elementFromPoint: () => field, activeElement: field,
        execCommand(type, _, value) { events.push({ type, value }); return true; },
      },
    }) }];
  } });
  const socket = await h.pair();
  const send = async (type, action) => {
    socket.serverSend({ type, action, request_id: type });
    await new Promise(resolve => setImmediate(resolve));
    return socket.sent.at(-1).type;
  };
  const click = { type: 'pointer_click', x: 320, y: 358, viewport_width: 1280, viewport_height: 716, url };
  assert.equal(await send('act', click), 'denied');
  h.chrome.offscreen = { async hasDocument() { return true; }, async closeDocument() {} };
  h.chrome.tabCapture = { async getMediaStreamId() { return 'id'; } };
  h.chrome.runtime.sendMessage = async () => ({ data: 'frame', width: 1280, height: 716 });
  assert.equal(await send('preview'), 'previewed');
  for (const invalid of [{ x: 1280 }, { url: url + '/other' }, { viewport_width: 1024 }, { type: 'press_key', value: 'F12' }]) {
    assert.equal(await send('act', { ...click, ...invalid }), 'denied');
  }
  assert.equal(await send('act', click), 'action_complete');
  assert.equal(events[0].clientX, 400);
  assert.equal(events[0].clientY, 450);
  assert.equal(await send('act', { ...click, type: 'insert_text', value: 'abc' }), 'action_complete');
  assert.equal(events[1].value, 'abc');
  assert.equal(await send('act', { ...click, type: 'press_key', value: 'Escape' }), 'action_complete');
  assert.equal(events[2].key, 'Escape');
  const wheel = { ...click, type: 'scroll', delta_y: 100 };
  assert.equal(await send('act', wheel), 'action_complete');
  assert.equal(events[4].top, 100);
  liveWidth = 1500;
  assert.equal(await send('act', click), 'denied');
  assert.equal(await send('act', wheel), 'denied');
  assert.equal(events.length, 5);
  liveWidth = 1600;
  const history = value => send('act', { type: 'history', value, url, viewport_width: 1280, viewport_height: 716 });
  assert.equal(await history('go-forward'), 'denied');
  assert.equal(await history('invalid'), 'denied');
  assert.equal(await history('go-back'), 'action_complete');
  assert.equal(events[5], 'back');
  assert.equal(await history('reload'), 'denied');
  assert.equal(await send('preview'), 'previewed');
  assert.equal(await history('reload'), 'action_complete');
  assert.equal(events[6], 'reload');
  await send('handoff');
  assert.equal(await send('act', click), 'denied');
  await h.revoke();
});

test('shared address navigation changes only the approved tab and waits for an allowed page to commit', async () => {
  const h = createHarness();
  const socket = await h.pair(true);
  h.sendActivation(10);
  const destination = 'https://example.test/public/next';
  for (const url of ['javascript:alert(1)', 'https://example.test/private', destination]) {
    socket.serverSend({ type: 'act', request_id: 'go', action: { type: 'navigate', url } });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(socket.sent.at(-1).type, url === destination ? 'action_complete' : 'denied');
  }
  assert.equal(h.tabUpdates, 1);
  assert.equal(h.tabState.url, destination);
  let reads = 0;
  h.chrome.tabs.get = async () => ++reads === 1 ? { ...h.tabState, pendingUrl: destination } : h.tabState;
  socket.serverSend({ type: 'scope_check', request_id: 'scope' });
  await new Promise(resolve => setTimeout(resolve, 160));
  assert.equal(socket.sent.at(-1).type, 'scope_checked');
  assert.equal(socket.sent.at(-1).url, destination);
  socket.serverSend({ type: 'handoff', request_id: 'release' });
  socket.serverSend({ type: 'act', request_id: 'after', action: { type: 'navigate', url: destination } });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.sent.at(-1).type, 'denied');
  assert.equal(h.tabUpdates, 1);
  await h.revoke();
});

test('cross-site approval survives redirects during capture without forwarding stale pixels', async () => {
  const h = createHarness({ allow: ['https://example.test/public/*', 'https://other.test/*'] });
  const permissions = [];
  h.chrome.permissions.request = () => { throw new Error('Share must never prompt'); };
  h.chrome.permissions.contains = async ({ origins }) => { permissions.push([...origins]); return true; };
  const socket = await h.pair(true, true);
  assert.deepEqual(permissions, [['http://*/*', 'https://*/*']]);
  assert.deepEqual(manifest.optional_host_permissions, permissions[0]);
  const destination = 'https://other.test/landing';
  const capture = [];
  h.chrome.offscreen = { async hasDocument() { return true; }, async closeDocument() {} };
  h.chrome.tabCapture = { async getMediaStreamId({ targetTabId }) { capture.push(targetTabId); return 'stream'; } };
  let redirect = false;
  h.chrome.runtime.sendMessage = async () => {
    if (redirect) { redirect = false; h.commit(destination); return { data: 'old' }; }
    return { data: 'fresh', width: 1280, height: 720 };
  };
  const send = async (type, action) => {
    socket.serverSend({ type, request_id: type, action });
    await new Promise(resolve => setImmediate(resolve));
    return socket.sent.at(-1);
  };
  try {
    assert.equal((await send('preview')).type, 'previewed');
    assert.equal((await send('act', { type: 'navigate', url: 'https://other.test/' })).type, 'action_complete');
    redirect = true;
    assert.equal((await send('preview')).error, 'page_changed');
    assert.equal((await send('scope_check')).url, destination);
    const frame = await send('preview');
    assert.equal(frame.selected_tab.url, destination);
    assert.equal(frame.selected_tab.screenshot.data, 'fresh');
    assert.deepEqual(capture, [9]);
    assert.equal((await send('act', { type: 'navigate', url: 'https://blocked.test/' })).type, 'denied');
    h.sendScopeEscape();
    assert.equal(socket.readyState, 3);
  } finally { await h.revoke(); }
});

test('cross-site access is optional and never carries into a single-site share', async () => {
  const h = createHarness({ allow: ['https://*/*'] });
  h.chrome.permissions.contains = async () => false;
  const result = await h.message({ type: 'PAIR_SELECTED_TAB', origin: 'http://localhost:9000', acrossSites: true,
    pairingCode: 'one-time-code', tabId: h.tabState.id, tabURL: h.tabState.url });
  assert.match(result.error, /Site access changed/);
  assert.equal(h.grantCount, 0);
  h.chrome.permissions.request = async () => true;
  const socket = await h.pair(true);
  h.commit('https://other.test/');
  assert.equal(socket.readyState, 3);
});

test('extension-first approval asks only the selected local conversation to authorize this tab', async () => {
  const h = createHarness();
  let receive, disconnect;
  const sent = [];
  const page = { ...sender, tab: { id: 17 } };
  const port = {
    name: 'vrooli-tab-share', sender: page,
    onMessage: { addListener(fn) { receive = fn; } },
    onDisconnect: { addListener(fn) { disconnect = fn; } },
    postMessage(message) { sent.push(message); },
    disconnect() { disconnect(); },
  };
  h.chrome.runtime.onConnectExternal.connect(port);
  receive({ type: 'READY', id: 'run-1', label: 'Test conversation' });
  const status = () => h.message({ type: 'SELECTED_TAB_STATUS' });
  const [target] = (await status()).workspaces;
  assert.equal(target.label, 'Test conversation');
  assert.equal(h.grantCount, 0);
  const input = { type: 'SHARE_FROM_CHROME', workspace: target.key, tabId: h.tabState.id, tabURL: h.tabState.url, background: true };
  const sharing = h.message(input);
  assert.equal(sent.at(-1).type, 'PREPARE');
  const request = { type: 'VROOLI_BRIDGE_PREPARE', ...hostRequest(h) };
  assert.equal((await h.external(request, { ...page, tab: { id: 18 } })).ok, false);
  assert.equal((await h.external(request, page)).ok, true);
  receive({ type: 'PREPARED', id: 'run-1', result: 'ready' });
  try {
    assert.equal((await sharing).ok, true);
    assert.equal(sent.at(-1).type, 'SHARED');
    assert.equal(JSON.stringify(sent).includes('one-time'), false);
    assert.equal(h.grantCount, 1);
  } finally { await h.revoke(); }
  disconnect();
  assert.equal((await status()).workspaces.length, 0);
  assert.ok((await h.message(input)).error);
});

for (const revokeDuringAttach of [false, true]) {
  test('agent preview binds debugger to the lease and detaches on revoke' + (revokeDuringAttach ? ' during attach' : ''), async t => {
    const h = createHarness();
    const socket = await h.pair(true);
    t.after(() => h.revoke());
    h.markAgentTab();
    const gate = deferred();
    const calls = [];
    h.chrome.debugger = {
      async attach({ tabId }) { calls.push(['attach', tabId]); await gate.promise; },
      async sendCommand({ tabId }, method) { calls.push([method, tabId]); return { data: 'YWJj' }; },
      async detach({ tabId }) { calls.push(['detach', tabId]); },
    };
    socket.serverSend({ type: 'preview', request_id: 'agent' });
    await new Promise(resolve => setImmediate(resolve));
    assert.deepEqual(calls, [['attach', 9]]);
    if (revokeDuringAttach) await h.revoke();
    gate.resolve();
    await new Promise(resolve => setImmediate(resolve));
    if (revokeDuringAttach) {
      assert.equal(socket.sent.some(m => m.type === 'previewed'), false);
      assert.deepEqual(calls, [['attach', 9], ['detach', 9]]);
    } else {
      assert.equal(socket.sent.at(-1).selected_tab?.screenshot.width, 800);
      await h.revoke();
      assert.deepEqual(calls, [['attach', 9], ['Page.captureScreenshot', 9], ['detach', 9]]);
    }
    assert.equal(h.tabUpdates, 0);
  });
}

test('a registered owner can open a background group, never adopt the foreground tab', async () => {
  const url = source + '/chrome-tab.html#agent';
  const host = { source, api, token, agentTabs: true };
  let paired, created, group, title, ready, pollBody;
  const h = createHarness({ local: { host }, fetch: async (endpoint, init) => {
    if (endpoint.endsWith('/poll')) {
      pollBody = JSON.parse(init.body);
      return { status: 200, json: async () => ({ ...hostRequest(h), destination: 'agent-tab' }) };
    }
    if (endpoint.endsWith('/ready')) {
      ready = JSON.parse(init.body);
      return {status:204};
    }
    paired = JSON.parse(init.body).tab;
    return { ok: true, json: async () => ({
      session_id: 'session', websocket_url: 'ws://localhost:9000/browser/bridge/socket',
      lease_receipt: 'lease', expires_at: new Date(h.now + 60000).toISOString(),
      permission_profile: { url_allow: ['http://*', 'https://*'], view: true, control: true },
    }) };
  } });
  h.chrome.tabs.create = async options => { created = options; return { id: 43, active: false }; };
  h.chrome.tabs.group = async options => { group = options.tabIds; return 25; };
  h.chrome.tabGroups = { update: async (id, changes) => { title = [id, changes.title]; } };
  h.chrome.tabs.get = async id => ({ id, url, groupId: 25, active: false });
  h.chrome.scripting.executeScript = async ({target}) => {
    assert.equal(target.tabId, 43);
    return [{ documentId: 'new', result: source }];
  };
  h.setQueryOverride(() => { throw new Error('must not query foreground'); });
  try {
    await h.poll();
    assert.deepEqual({...created}, { url, active: false });
    assert.deepEqual([...group], [43]);
    assert.deepEqual(title, [25, 'Vrooli']);
    assert.equal(paired.id, 43);
    assert.deepEqual(pollBody, {token, agent_tabs:true});
    assert.deepEqual(ready, {token, session_id:'session'});
    assert.equal((await h.message({type: 'SELECTED_TAB_STATUS'})).agentTab, true);
    assert.equal((await h.message({type:'SET_AGENT_TABS', source:'http://localhost:9999', enabled:false})).ok, false);
    assert.equal((await h.message({type:'SET_AGENT_TABS', source, enabled:false})).ok, true);
    assert.equal(h.sockets[0].readyState, 3);
  } finally {
    await h.revoke();
    await h.message({type:'FORGET_HOST', source});
  }
});

test('agent opt-in never auto-pairs an existing-tab request', async () => {
  const h = createHarness({local:{host:{source,api,token,agentTabs:true}},
    fetch: async () => ({status:200,json:async () => hostRequest(h)})});
  await h.poll();
  assert.equal(h.tabCreateCalls, 0);
  assert.equal(h.sockets.length, 0);
  assert.equal(h.badge, '?');
  await h.message({type:'FORGET_HOST', source});
});

test('agent launch never falls back to a manual foreground tab when standing access is absent', async () => {
  for (const enabled of [false, true]) {
    const h = createHarness({local: {host: {source, api, token, agentTabs: enabled}},
      fetch: async (url, init) => {
        assert.equal(JSON.parse(init.body).agent_tabs, undefined);
        return {status:200,json:async () => ({...hostRequest(h), destination:'agent-tab'})};
      }});
    h.chrome.permissions.contains = async request => !request.permissions;
    await h.poll();
    assert.equal(h.tabCreateCalls, 0);
    assert.equal(h.sockets.length, 0);
    assert.equal((await h.chrome.storage.session.get()).pending, undefined);
    await h.message({type:'FORGET_HOST',source});
  }
});

test('enabling agent tabs from a pending local setup clears the manual request and requires no second prompt', async () => {
  const h = createHarness({fetch:async () => ({status:204,ok:true})});
  let prompts = 0;
  h.chrome.permissions.request = async options => { prompts++; assert.deepEqual([...options.permissions], ['tabGroups']); return true; };
  await h.external({...hostRequest(h), type:'VROOLI_BRIDGE_PREPARE', registration_origin:api, registration_code:token}, sender);
  const {pending} = await h.chrome.storage.session.get();
  const {origin, code, expiresAt} = pending;
  const result = await h.message({type:'REMEMBER_HOST', source, api, origin, code, expiresAt, agentTabs:true});
  assert.equal(result.ok,true);
  assert.equal(prompts,1);
  assert.equal(h.local.host.agentTabs,true);
  assert.equal((await h.chrome.storage.session.get()).pending, undefined);
  assert.equal(h.tabCreateCalls,0);
  await new Promise(resolve => setImmediate(resolve));
  await h.message({type:'FORGET_HOST',source});
});

test('worker persists the agent toggle after popup dismissal, and never saves a denied request', async () => {
  for (const allow of [true, false]) {
    const local = { host: {source, api, token} };
    const h = createHarness({local, fetch:async () => ({status:204,ok:true})});
    const prompt = deferred();
    let permission;
    h.chrome.permissions.request = options => { permission = options; return prompt.promise; };
    // Once the click has been sent, no follow-up from the popup is needed.
    void h.message({type:'SET_AGENT_TABS', enabled:true, source});
    assert.deepEqual([...permission.permissions], ['tabGroups']);
    assert.deepEqual([...permission.origins], ['http://*/*', 'https://*/*']);
    assert.equal((await h.message({type:'SELECTED_TAB_STATUS'})).enablingAgentTabs, true);
    assert.equal(local.host.agentTabs, undefined);
    prompt.resolve(allow);
    await new Promise(resolve => setImmediate(resolve));
    const next = createHarness({local});
    assert.equal((await next.external({type:'VROOLI_BRIDGE_STATUS'},sender)).agentTabs,allow);
    assert.equal((await h.message({type:'SELECTED_TAB_STATUS'})).enablingAgentTabs,false);
    await h.message({type:'FORGET_HOST',source});
  }
});

test('a silent old workspace recovers registration on a fresh background tab, while a refusal is final', async () => {
  for (const silent of [false,true]) {
    const h = createHarness({fetch:async () => ({status:204,ok:true})});
    const connect = (id, answer) => {
      let receive;
      const page={...sender,tab:{id}};
      h.chrome.runtime.onConnectExternal.connect({
        name:'vrooli-tab-share',sender:page,
        onMessage:{addListener(fn){receive=fn;}},onDisconnect:{addListener(){}},
        postMessage(message) {
          if(message.type==='REGISTER') answer(receive,page);
        },
      });
      receive({type:'READY',id:'demo'});
    };
    connect(17,receive=>{
      if(!silent) receive({type:'REGISTERED',id:'demo',result:'inactive'});
    });
    const created=[],removed=[];
    h.chrome.tabs.create = async options => {
      created.push({...options});
      connect(21,async (receive,page)=>{
        const offer={type:'VROOLI_BRIDGE_REGISTER',registration_origin:api,registration_code:token,expires_at:hostRequest(h).expires_at};
        assert.equal((await h.external(offer,page)).ok,true);
        receive({type:'REGISTERED',id:'demo',result:'register'});
      });
      return {id:21};
    };
    h.chrome.tabs.get=async id=>({id,...created[0]});
    h.chrome.tabs.remove=async id=>removed.push(id);
    const [target]=(await h.message({type:'SELECTED_TAB_STATUS'})).workspaces;
    const result=await h.message({type:'ENABLE_AGENT_TABS',workspace:target.key,source});
    assert.equal(result.ok,silent);
    assert.deepEqual(created,silent?[{url:source+'/sessions/demo/messages',active:false}]:[]);
    assert.deepEqual(removed,silent?[21]:[]);
    assert.equal(Boolean(h.local.host?.agentTabs),silent);
    if(!silent) assert.match((await h.message({type:'SELECTED_TAB_STATUS'})).agentTabError,/declined/);
    assert.equal(h.grantCount,0);
    await new Promise(resolve=>setImmediate(resolve));
    if(silent) await h.message({type:'FORGET_HOST',source});
  }
});
