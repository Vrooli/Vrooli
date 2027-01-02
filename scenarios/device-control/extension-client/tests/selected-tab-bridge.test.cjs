const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');

const workerPath = path.join(__dirname, '../../extension', 'service-worker.js');
const manifest = require('../../extension/manifest.json');
const workerSource = fs.readFileSync(workerPath, 'utf8');

test('Chrome JPEG headers avoid a full preview decode only for bounded complete dimensions', () => {
  const context = { atob };
  vm.runInNewContext(fs.readFileSync(path.join(path.dirname(workerPath), 'capture.js'), 'utf8'), context);
  const size = (marker, width, height, length = 11) => context.previewSize(Buffer.from([
    0xff, 0xd8, 0xff, 0xe0, 0, 4, 0x4a, 0x46,
    0xff, marker, 0, length, 8, height >> 8, height, width >> 8, width, 1, 1, 0x11, 0, 0xff, 0xd9,
  ]).toString('base64'));
  assert.deepEqual({ ...size(0xc0, 1600, 900) }, { width: 1600, height: 900 });
  assert.deepEqual({ ...size(0xc2, 375, 812) }, { width: 375, height: 812 });
  assert.equal(size(0xc0, 900, 1601), undefined);
  assert.equal(size(0xc0, 0, 450), undefined);
  assert.equal(size(0xc0, 1600, 900, 4), undefined);
  assert.equal(size(0xda, 1600, 900), undefined);
  assert.equal(context.previewSize('/9j/'), undefined);
});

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
      setImmediate(() => this.emit('message', { data: JSON.stringify({ type: this.denyLease ? 'lease_denied' : this.challenge ? 'reconnect_required' : 'lease_accepted' }) }));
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
  const inspect = options.inspect;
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
  let reloadCalls = 0;
  let cookieWriteCalls = 0;
  const scriptTargets = [];
  const nativeCalls = [];
  const pointers = [];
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
      websocket_url: `ws://localhost:9000/api/v1/browser/bridge/socket?ticket=${grantNumber}`,
      lease_receipt: `lease-${grantNumber}`,
      expires_at: new Date(now + grantLifetime).toISOString(),
      permission_profile: {
        effect: 'act',
        url_allow: options.allow || ['https://example.test/public/*'],
        url_deny: [],
        view: options.view !== false,
        control: true,
        extension_access: Boolean(options.extensionAccess),
        extension_ids: options.extensionIDs || [],
      },
    };
  };

  const local = options.local || {};
  const session = {};
  const opened = [];
  let startup, badge;
  const chrome = {
    debugger: {
      onDetach: { addListener(listener) { this.listener = listener; } },
      onEvent: { addListener(listener) { this.listener = listener; } },
      async attach({ tabId }) { assert.equal(tabId, tab.id); },
      async detach({ tabId }) { assert.equal(tabId, tab.id); },
      async sendCommand({ tabId }, name, params) {
        assert.equal(tabId, tab.id);
        if (name === 'Page.captureScreenshot') return { data: 'YWJj' };
        if (name.startsWith('Input.')) nativeCalls.push({name, ...params});
        if (options.debugCommand) return options.debugCommand(name, params);
      },
    },
    action: { async setBadgeText({ text }) { badge = text; } },
    storage: { onChanged: { addListener(listener) { this.listener = listener; } }, local: {
      async get() { return local; },
      async set(values) { Object.assign(local, values); },
      async remove(key) { for (const name of Array.isArray(key) ? key : [key]) delete local[name]; },
      async setAccessLevel() {},
    }, session: {
      async get() { return { ...session }; },
      async set(values) { Object.assign(session, values); },
      async remove(key) { for (const name of Array.isArray(key) ? key : [key]) delete session[name]; },
    } },
    alarms: { async clear() {}, async create() {}, onAlarm: { addListener(listener) { alarmListener = listener; } } },
    runtime: {
      id: 'bridge-extension',
      getURL: file => 'chrome-extension://bridge-extension/' + file,
      getManifest: () => manifest,
      onStartup: { addListener(listener) { startup = listener; } },
      onInstalled: { addListener() {} },
      onConnectExternal: { addListener(listener) { this.connect = listener; } },
      onMessageExternal: { addListener(listener) { externalListener = listener; } },
      onMessage: { addListener(listener) { runtimeListener = listener; } },
      reload() { reloadCalls += 1; },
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
        if (inspect && options.func.name === 'inspectPage') return inspect(options);
        if (options.target.documentIds && options.func.toString() === '() => location.href') {
          return [{ documentId: 'doc', result: tab.url }];
        }
        if (options.func.name === 'listenForSteps') return [{documentId: 'doc', result: true}];
        if (options.func.toString().includes('__vrooliRecording')) return [];
        if (options.func.name === 'showPointer') { pointers.push(options.args[0]); return []; }
        if (options.func.toString().includes('globalThis.__vrooliPointer')) return [];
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
        return [{ documentId: 'doc', result: { editable: true, x: 40, y: 46 } }];
      },
    },
    management: { async getAll() {
      managementCalls += 1;
      return typeof options.inventory === 'function' ? options.inventory() : (options.inventory || []);
    } },
    permissions: { onRemoved: { addListener(listener) { this.listener = listener; } }, async contains() { return true; }, async request() { return options.permission !== false; } },
    cookies: {
      async set() { cookieWriteCalls += 1; return { value: signInState.sessionCookie }; },
      async remove() { cookieWriteCalls += 1; return { value: signInState.sessionCookie }; },
    },
  };
  class TrackedSocket extends MockSocket {
    constructor(url, protocols) {
      super(url, protocols);
      this.challenge = options.challenge && !sockets.length;
      this.denyLease = options.denyLease;
      sockets.push(this);
    }
  }
  class MockDate extends Date {
    static now() { return now; }
  }
  const sandbox = {
    chrome,
    atob, btoa, Blob, TextEncoder, TextDecoder,
    importScripts(...names) {
      for (const name of names) {
        const file = path.join(path.dirname(workerPath), name);
        vm.runInContext(fs.readFileSync(file, 'utf8'), sandbox, {filename:file});
      }
    },
    createImageBitmap: async () => ({ width: 800, height: 450, close() {} }),
    crypto: require('node:crypto').webcrypto,
    WebSocket: Object.assign(TrackedSocket, { OPEN: MockSocket.OPEN }),
    URL, URLSearchParams,
    Date: MockDate,
    AbortController,
    AbortSignal,
    fetch: options.fetch || (async (url, request) => {
      if (url.endsWith('/hosts/return') || url.endsWith('/hosts/ack')) return options.route(url, request);
      return { ok: true, json: async () => grant() };
    }),
    setTimeout,
    clearTimeout,
    setInterval,
    clearInterval,
    console,
  };
  vm.runInNewContext(workerSource, sandbox, { filename: workerPath });

  async function message(payload, sender = { id: chrome.runtime.id, url: chrome.runtime.getURL('popup.html') }) {
    return new Promise(resolve => { if (!runtimeListener(payload, sender, resolve)) resolve(undefined); });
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
    chrome, nativeCalls, pointers, session, checkReturn: sandbox.checkReturn, reloadCalls: () => reloadCalls,
    fireAlarm(name) { return alarmListener({ name }); },
    markAgentTab() {
      vm.runInContext('active.agentTab = true', sandbox);
      if (local.closeAgentTabs) vm.runInContext('active.closeAfterRun = true', sandbox);
    },
    local, startup, opened,
    deliverRequest: sandbox.deliverRequest,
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
    debuggerEvent(target, method, params) { return chrome.debugger.onEvent?.listener?.(target, method, params); },
    pin() { updatedListener(tab.id, { pinned: true }); updatedListener(tab.id, { pinned: false }); },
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
  assert.deepEqual(reconnected.sent[0], { type: 'lease', semantic_controls: 1, lease_receipt: 'lease-1', tab_id: '9', document_id: 'doc', origin: 'https://example.test' });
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
  h.chrome.debugger.attach = async ({ tabId }) => targets.push(tabId);
  socket.serverSend({ type: 'preview', request_id: 'one' });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.sent.at(-1).selected_tab.screenshot.data, 'YWJj');
  h.chrome.debugger.sendCommand = async () => {
    h.setQueryOverride(async () => [h.otherTabState]);
    return { data: 'ZGVm' };
  };
  socket.serverSend({ type: 'preview', request_id: 'two' });
  await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(targets, [9]);
  assert.equal(socket.sent.filter(m => m.type === 'previewed').length, 1);
  await h.revoke();
});

async function waitForObservation(check, timeoutMs = 1000) {
  const deadline = Date.now() + timeoutMs;
  while (!check()) {
    if (Date.now() >= deadline) throw new Error('observation condition timed out');
    await new Promise(resolve => setTimeout(resolve, 1));
  }
}

test('observation stream relays bounded console and network events only to matching streams', async () => {
  const h = createHarness();
  const socket = await h.pair();
  const commands = [];
  const sendCommand = h.chrome.debugger.sendCommand;
  h.chrome.debugger.sendCommand = async (target, name, params) => {
    commands.push(name);
    return sendCommand(target, name, params);
  };
  socket.serverSend({ type: 'observation_start', request_id: 'obs-1', modalities: ['console', 'network'] });
  await waitForObservation(() => socket.sent.some(m => m.type === 'observation_started' && m.request_id === 'obs-1'));
  assert.deepEqual(commands, ['Page.startScreencast', 'Runtime.enable', 'Log.enable', 'Network.enable']);
  h.debuggerEvent({ tabId: 9 }, 'Runtime.consoleAPICalled', {
    type: 'error', args: [{ type: 'string', value: 'boom' }, { type: 'number', value: 42 }],
  });
  h.debuggerEvent({ tabId: 9 }, 'Runtime.exceptionThrown', {
    exceptionDetails: { text: 'Uncaught', url: 'https://example.test/public/app.js' },
  });
  h.debuggerEvent({ tabId: 9 }, 'Log.entryAdded', {
    entry: { level: 'warning', text: 'slow', url: 'https://example.test/public/' },
  });
  h.debuggerEvent({ tabId: 9 }, 'Network.requestWillBeSent', {
    requestId: '7', type: 'XHR', request: { method: 'POST', url: 'https://example.test/public/api' },
  });
  h.debuggerEvent({ tabId: 9 }, 'Runtime.consoleAPICalled', {
    type: 'log', args: [{ type: 'string', value: 'x'.repeat(10_000) }],
  });
  h.debuggerEvent({ tabId: 10 }, 'Runtime.consoleAPICalled', { type: 'log', args: [{ type: 'string', value: 'wrong-tab' }] });
  h.debuggerEvent({ tabId: 9 }, 'Page.frameNavigated', { url: 'https://example.test/public/next' });
  const events = () => socket.sent.filter(m => m.type === 'observation_event');
  assert.equal(events().length, 5);
  assert.deepEqual(events()[0], {
    type: 'observation_event', request_id: 'obs-1', modality: 'console', kind: 'console',
    data: { type: 'error', values: ['boom', '42'] },
  });
  assert.deepEqual(events()[1], {
    type: 'observation_event', request_id: 'obs-1', modality: 'console', kind: 'exception',
    data: { text: 'Uncaught', url: 'https://example.test/public/app.js' },
  });
  assert.deepEqual(events()[2].data, { level: 'warning', text: 'slow', url: 'https://example.test/public/' });
  assert.deepEqual(events()[3], {
    type: 'observation_event', request_id: 'obs-1', modality: 'network', kind: 'request',
    data: { request_id: '7', method: 'POST', url: 'https://example.test/public/api', resource_type: 'XHR' },
  });
  assert.equal(Buffer.byteLength(events()[4].data.values[0], 'utf8'), 4096);
  assert.doesNotMatch(JSON.stringify(events()), /wrong-tab/);

  socket.serverSend({ type: 'observation_start', request_id: 'obs-2', modalities: ['network'] });
  await waitForObservation(() => socket.sent.some(m => m.type === 'observation_started' && m.request_id === 'obs-2'));
  assert.equal(commands.length, 4, 'a second stream reuses the enabled debugger domains');
  h.debuggerEvent({ tabId: 9 }, 'Runtime.consoleAPICalled', { type: 'log', args: [{ type: 'string', value: 'console-only' }] });
  h.debuggerEvent({ tabId: 9 }, 'Network.responseReceived', {
    requestId: '8', response: { status: 404, url: 'https://example.test/public/missing', mimeType: 'text/plain' },
  });
  await waitForObservation(() => events().some(e => e.request_id === 'obs-2'));
  assert.equal(events().filter(e => e.request_id === 'obs-2').length, 1);
  assert.deepEqual(events().find(e => e.request_id === 'obs-2'), {
    type: 'observation_event', request_id: 'obs-2', modality: 'network', kind: 'response',
    data: { request_id: '8', status: 404, url: 'https://example.test/public/missing', mime_type: 'text/plain' },
  });

  socket.serverSend({ type: 'observation_stop', request_id: 'obs-1' });
  await waitForObservation(() => socket.sent.some(m => m.type === 'observation_stopped' && m.request_id === 'obs-1'));
  assert.ok(commands.includes('Runtime.disable') && commands.includes('Log.disable'));
  assert.ok(!commands.includes('Network.disable'), 'another active stream still needs the network domain');
  const afterStop = events().length;
  h.debuggerEvent({ tabId: 9 }, 'Runtime.consoleAPICalled', { type: 'log', args: [{ type: 'string', value: 'after-stop' }] });
  assert.equal(events().length, afterStop);
  socket.serverSend({ type: 'observation_stop', request_id: 'obs-2' });
  await waitForObservation(() => socket.sent.some(m => m.type === 'observation_stopped' && m.request_id === 'obs-2'));
  assert.ok(commands.includes('Network.disable'));
  h.debuggerEvent({ tabId: 9 }, 'Network.requestWillBeSent', {
    requestId: '9', request: { method: 'GET', url: 'https://example.test/public/late' },
  });
  assert.equal(events().length, afterStop);
  await h.revoke();
});

test('observation stream fails closed for disabled view, private content and credential addresses', async () => {
  {
    const h = createHarness({ view: false });
    const socket = await h.pair();
    let attaches = 0;
    h.chrome.debugger.attach = async () => { attaches += 1; };
    socket.serverSend({ type: 'observation_start', request_id: 'obs-view', modalities: ['console'] });
    await waitForObservation(() => socket.sent.some(m => m.type === 'denied' && m.request_id === 'obs-view'));
    assert.equal(socket.sent.find(m => m.request_id === 'obs-view').reason, 'view_disabled');
    assert.equal(attaches, 0);
    assert.equal(socket.sent.some(m => m.type === 'observation_started'), false);
    await h.revoke();
  }
  {
    const h = createHarness({ inspect: () => [{ documentId: 'doc', result: { private: true } }] });
    const socket = await h.pair();
    let attaches = 0;
    h.chrome.debugger.attach = async () => { attaches += 1; };
    socket.serverSend({ type: 'observation_start', request_id: 'obs-private', modalities: ['network'] });
    await waitForObservation(() => socket.sent.some(m => m.type === 'denied' && m.request_id === 'obs-private'));
    assert.equal(socket.sent.find(m => m.request_id === 'obs-private').reason, 'private_content');
    assert.equal(attaches, 0);
    await h.revoke();
  }
  {
    const h = createHarness();
    const socket = await h.pair();
    h.commit('https://example.test/public/callback?code=private-fixture');
    socket.serverSend({ type: 'observation_start', request_id: 'obs-credential', modalities: ['console'] });
    await waitForObservation(() => socket.sent.some(m => m.type === 'denied' && m.request_id === 'obs-credential'));
    assert.equal(socket.sent.find(m => m.request_id === 'obs-credential').reason, 'private_content');
    assert.doesNotMatch(JSON.stringify(socket.sent), /private-fixture/);
    await h.revoke();
  }
  {
    const h = createHarness();
    const socket = await h.pair();
    socket.serverSend({ type: 'observation_start', request_id: 'obs-nav', modalities: ['console'] });
    await waitForObservation(() => socket.sent.some(m => m.type === 'observation_started' && m.request_id === 'obs-nav'));
    h.commit('https://example.test/public/callback#access_token=private-fixture');
    await waitForObservation(() => socket.sent.some(m => m.type === 'denied' && m.request_id === 'obs-nav' && m.reason === 'private_content'));
    h.debuggerEvent({ tabId: 9 }, 'Runtime.consoleAPICalled', { type: 'log', args: [{ type: 'string', value: 'after-credential' }] });
    assert.equal(socket.sent.some(m => m.type === 'observation_event'), false);
    assert.doesNotMatch(JSON.stringify(socket.sent), /private-fixture/);
    await h.revoke();
  }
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
    for (const [index, { options }] of calls.entries()) {
      const expected = index === 0
        ? { token, extension_version: manifest.version, protocol_versions: ['1'],
          capabilities: ['agent-tab', 'close-tabs', 'host-inventory', 'host-poll', 'inline-popup', 'open-extension', 'open-shared-extension', 'permission-inventory', 'recording', 'reload-studio', 'selected-tab-control', 'selected-tab-observations', 'workspace-registration'], preferences: { showPointer: true, closeAgentTabs: false, background: true } }
        : { token };
      assert.equal(options.body, JSON.stringify(expected));
      assert.equal(options.method, 'POST');
      assert.equal(options.credentials, 'omit');
      assert.equal(options.redirect, 'error');
      assert.equal(options.cache, 'no-store');
    }
  }
});

test('restart resumes requests with only fixed destinations, reading tabs only for an existing request and never pairing', async () => {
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
    // An existing-tab request now enumerates tabs for the owner to choose from;
    // the fixed new-tab and google-cloud destinations must still read nothing.
    if (destination !== 'existing') assert.equal(reads, 0);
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

test('registration retries offline and accepts owner commands during a selected share', async () => {
  const actions = [];
  const h = createHarness({ fetch: async url => {
    const action = url.split('/').pop();
    actions.push(action);
    if (actions.length === 1) throw new Error('offline');
    if (action === 'pair') return { ok: true, json: async () => ({
      session_id: 'session', websocket_url: 'ws://localhost:9000/api/v1/browser/bridge/socket?ticket=fixture',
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
    assert.deepEqual(actions, ['register', 'register', 'pair', 'poll']);
  } finally { await h.revoke(); }
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(actions.at(-1), 'poll');
  assert.equal(h.local.host, undefined);
});

test('bounded scroll targets the shared tab with trusted wheel input', async () => {
  const h = createHarness({ runScript({ target, args }) {
    assert.equal(target.tabId, 9);
    assert.deepEqual([args[0].x, args[0].y], [20, 30]);
    return [{ documentId: 'doc', result: { x: 20, y: 30 } }];
  } });
  const socket = await h.pair();
  for (const delta_y of [0, -10001, 0.25, -500]) {
    socket.serverSend({ type: 'act', request_id: String(delta_y), action: { type: 'scroll', x: 20, y: 30, delta_y } });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(socket.sent.at(-1).type, delta_y === -500 ? 'action_complete' : 'denied');
  }
  assert.equal(h.scriptCalls, 1);
  assert.deepEqual(h.nativeCalls, [{ name: 'Input.dispatchMouseEvent', type: 'mouseWheel', x: 20, y: 30, deltaY: -500, deltaX: 0 }]);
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
  pending.requestId = 'test';
  const destination = { key: 'console', source: pending.source, id: 'test', label: 'Gmail setup' };
  for (const [workspace, title] of [
    [destination, 'Gmail setup'],
    [{ ...destination, id: 'other' }, 'Share with Web Console'],
    [{ ...destination, source: 'http://localhost:9191' }, 'Share with Web Console'],
  ]) {
    destinations = [workspace];
    changed({ pending: {} }, 'session');
    await flush();
    assert.equal(nodes.title.textContent, title);
  }
  destinations = [];
  changed({ pending: {} }, 'session');
  await flush();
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
  h.chrome.debugger.attach = async ({ tabId }) => { open = true; targets.push(tabId); };
  h.chrome.debugger.detach = async () => { open = false; };
  for (const id of ['1', '2']) {
    socket.serverSend({ type: 'preview', request_id: id });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(socket.sent.at(-1).selected_tab.screenshot.data, 'YWJj');
    assert.equal(open, true);
  }
  assert.deepEqual(targets, [9]);
  await h.revoke();
  assert.equal(open, false);
});

test('a read overlapping a same-URL reload cannot be used for control', async () => {
  const h = createHarness();
  const socket = await h.pair(true);
  h.chrome.debugger.sendCommand = async () => { h.commit(h.tabState.url); return { data: 'YWJj' }; };
  socket.serverSend({ type: 'preview', request_id: 'one' });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.sent.at(-1).error, 'page_changed');
  assert.equal(socket.sent.some(m => m.type === 'previewed'), false);
  await h.revoke();
});

test('live input binds to preview URL, dimensions and Chrome document and respects handoff', async () => {
  const events = [];
  let liveWidth = 1600;
  const url = 'https://example.test/public/start';
  const field = {
    localName: 'textarea', closest: () => null, getRootNode: () => ({}), getAttribute: () => null,
    matches: selector => selector.startsWith('textarea'),
  };
  const h = createHarness({ debugCommand(name, params) {
    if (name === 'Page.getNavigationHistory') return {
      currentIndex: 2, entries: [
        { id: 11, url: url + '/older', title: 'Older' }, { id: 12, url: url + '/prev' },
        { id: 13, url }, { id: 14, url: 'https://example.test/private' },
      ],
    };
    if (name === 'Page.navigateToHistoryEntry') events.push(params.entryId);
    if (name === 'Page.reload') events.push('reload');
  }, runScript({ target, func, args }) {
    assert.equal(target.tabId, 9);
    assert.equal(target.documentIds[0], 'doc');
    return [{ documentId: 'doc', result: vm.runInNewContext('(' + func + ')(...args)', {
      args, location: { href: url }, innerWidth: liveWidth, innerHeight: 900, window: { scrollBy: event => events.push(event) },
      getComputedStyle: () => ({}),
      document: {
        elementFromPoint: () => field, activeElement: field,
      },
    }) }];
  } });
  const socket = await h.pair();
  const send = async (type, action) => {
    socket.serverSend({ type, action, request_id: type });
    await new Promise(resolve => setImmediate(resolve));
    return socket.sent.at(-1).type;
  };
  const click = { type: 'pointer_click', x: 200, y: 225, viewport_width: 800, viewport_height: 450, url };
  assert.equal(await send('act', click), 'denied');
  assert.equal(await send('preview'), 'previewed');
  for (const invalid of [{ x: 1280 }, { url: url + '/other' }, { viewport_width: 1024 }, { type: 'press_key', value: 'F12' }]) {
    assert.equal(await send('act', { ...click, ...invalid }), 'denied');
  }
  assert.equal(await send('act', click), 'action_complete');
  assert.equal(h.nativeCalls[0].x, 400);
  assert.equal(h.nativeCalls[0].y, 450);
  assert.deepEqual(h.nativeCalls.slice(0, 2).map(v => v.type), ['mousePressed', 'mouseReleased']);
  assert.equal(h.pointers.length, 0, 'the viewer must never add a DOM cursor');
  assert.equal(socket.sent.at(-1).activity, undefined, 'human preview input is not agent activity');
  assert.equal(await send('act', { ...click, type: 'insert_text', value: 'abc', url: url + '/other' }), 'denied');
  assert.equal(await send('act', { ...click, type: 'insert_text', value: 'abc' }), 'action_complete');
  assert.equal(h.nativeCalls[2].text, 'abc');
  assert.equal(await send('act', { ...click, type: 'press_key', value: 'Escape' }), 'action_complete');
  assert.equal(h.nativeCalls[3].key, 'Escape');
  const wheel = { ...click, type: 'scroll', delta_y: 100 };
  assert.equal(await send('act', wheel), 'action_complete');
  assert.equal(h.nativeCalls[5].deltaY, 100);
  liveWidth = 1500;
  assert.equal(await send('act', click), 'denied');
  assert.equal(await send('act', wheel), 'denied');
  assert.equal(h.nativeCalls.length, 6);
  liveWidth = 1600;
  assert.equal(await send('act', { ...click, type: 'pointer_move' }), 'action_complete');
  assert.equal(h.nativeCalls.at(-1).type, 'mouseMoved');
  assert.equal(await send('act', { ...click, type: 'pointer_context' }), 'action_complete');
  assert.equal(h.nativeCalls.at(-2).button, 'right');
  assert.equal(h.nativeCalls.at(-1).buttons, 0);
  const drag = { ...click, type: 'pointer_drag', x2: 0, y2: 20 };
  const before = h.nativeCalls.length;
  assert.equal(await send('act', { ...drag, x2: 800 }), 'denied');
  assert.equal(await send('act', { ...drag, y2: -1 }), 'denied');
  assert.equal(await send('act', { ...click, click_count: 5 }), 'denied');
  assert.equal(h.nativeCalls.length, before);
  assert.equal(await send('act', drag), 'action_complete');
  assert.equal(h.nativeCalls[before].type, 'mousePressed');
  assert.ok(h.nativeCalls.slice(before+1,-1).every(e => e.type === 'mouseMoved' && e.buttons === 1));
  assert.deepEqual(h.nativeCalls.at(-1), { name: 'Input.dispatchMouseEvent', type: 'mouseReleased', x: 0, y: 40, button: 'left', clickCount: 1, buttons: 0 });
  const history = value => send('act', { type: 'history', value, url, viewport_width: 800, viewport_height: 450 });
  assert.equal(await history('go-forward'), 'denied');
  assert.equal(await history('invalid'), 'denied');
  assert.equal(await history('go-back'), 'action_complete');
  assert.equal(events[0], 12);
  assert.equal(await history('reload'), 'denied');
  assert.equal(await send('preview'), 'previewed');
  assert.equal(await history('reload'), 'action_complete');
  assert.equal(events[1], 'reload');
  assert.equal(await send('act', {type: 'navigation-history'}), 'action_complete');
  const menu = socket.sent.at(-1).history;
  assert.equal(menu.currentIndex, 2);
  assert.equal(menu.entries.length, 3);
  assert.equal(menu.entries[0].title, 'Older');
  const select = entryId => send('act', { type: 'history', value: 'traverse', entryId });
  assert.equal(await select('9/13/14'), 'denied');
  assert.equal(await select('9/12/11'), 'denied');
  assert.equal(await select(menu.entries[0].id), 'action_complete');
  assert.equal(await send('act', {type: 'history', value: 'go-back'}), 'action_complete');
  assert.deepEqual(events.slice(2), [11, 12]);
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
  assert.deepEqual(manifest.host_permissions, permissions[0]);
  const destination = 'https://other.test/landing';
  const capture = [];
  h.chrome.debugger.attach = async ({ tabId }) => { capture.push(tabId); };
  let redirect = false;
  h.chrome.debugger.sendCommand = async () => {
    if (redirect) { redirect = false; h.commit(destination); return { data: 'b2xk' }; }
    return { data: 'ZnJlc2g=' };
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
    assert.equal(frame.selected_tab.screenshot.data, 'ZnJlc2g=');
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

test('a hung background capture cannot strand takeover or publish late pixels', async t => {
  const h = createHarness();
  const socket = await h.pair(true);
  t.after(() => h.revoke());
  h.markAgentTab();
  const stuck = deferred();
  const calls = [];
  h.chrome.debugger = {
    async attach() { calls.push('attach'); },
    async sendCommand(_, method) {
      calls.push(method);
      if (calls.length === 3) return stuck.promise;
      return { data: 'YWJj' };
    },
    async detach() { calls.push('detach'); },
  };
  socket.serverSend({ type: 'preview', request_id: 'takeover' });
  socket.serverSend({ type: 'scope_check', request_id: 'next' });
  await new Promise(resolve => setTimeout(resolve, 4400));
  assert.deepEqual(socket.sent.slice(-2).map(m => m.type), ['previewed', 'scope_checked']);
  assert.deepEqual(calls, ['attach', 'Page.startScreencast', 'Page.captureScreenshot', 'detach',
    'attach', 'Page.startScreencast', 'Page.captureScreenshot']);
  stuck.resolve({data: 'YWJj'});
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.sent.filter(m => m.type === 'previewed').length, 1);
});

test('a transient screenshot failure retries on the same debugger attachment', async t => {
  const h = createHarness();
  const socket = await h.pair(true);
  t.after(() => h.revoke());
  h.markAgentTab();
  const calls = [];
  h.chrome.debugger = {
    async attach() { calls.push('attach'); },
    async sendCommand(_, method) {
      calls.push(method);
      if (calls.length === 3) throw Error('compositor resize');
      return { data: 'YWJj' };
    },
    async detach() { calls.push('detach'); },
  };
  socket.serverSend({ type: 'preview', request_id: 'recover' });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.sent.at(-1).type, 'previewed');
  assert.deepEqual(calls, ['attach', 'Page.startScreencast', 'Page.captureScreenshot', 'Page.captureScreenshot']);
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
      assert.deepEqual(calls, [['attach', 9], ['Page.startScreencast', 9], ['Page.captureScreenshot', 9], ['detach', 9]]);
    }
    assert.equal(h.tabUpdates, 0);
  });
}

for (const reuse of [false, true]) test('registered host opens a fresh background tab, reuse group: ' + reuse, async () => {
  const url = source + '/chrome-tab.html#agent';
  const host = { source, api, token, agentTabs: true };
  let paired, created, group, title, ready, pollBody, ack, command;
  const h = createHarness({ local: { host }, fetch: async (endpoint, init) => {
    if (endpoint.endsWith('/poll')) {
      pollBody = JSON.parse(init.body);
      return { status: 200, json: async () => command || ({ ...hostRequest(h), destination: 'agent-tab' }) };
    }
    if (endpoint.endsWith('/ack')) {
      ack = JSON.parse(init.body);
      return {status:204};
    }
    if (endpoint.endsWith('/ready')) {
      ready = JSON.parse(init.body);
      return {status:204};
    }
    paired = JSON.parse(init.body).tab;
    return { ok: true, json: async () => ({
      session_id: 'session', websocket_url: 'ws://localhost:9000/api/v1/browser/bridge/socket?ticket=fixture',
      lease_receipt: 'lease', expires_at: new Date(h.now + 60000).toISOString(),
      permission_profile: { url_allow: ['http://*', 'https://*'], view: true, control: true },
    }) };
  } });
  h.chrome.tabs.create = async options => { created = options; return { id: 43, active: false }; };
  h.chrome.tabs.group = async options => { group = options; return 25; };
  h.chrome.tabGroups = {
    query: async filter => {
      assert.deepEqual({...filter}, {title: 'Vrooli', color: 'cyan'});
      return [{id: 1, windowId: 2, shared: true}, ...(reuse ? [{id: 33, windowId: 4}, {id: 25, windowId: 3}] : [])];
    },
    update: async (id, changes) => { title = [id, changes.title]; },
  };
  h.chrome.tabs.get = async id => ({ id, url, groupId: 25, active: false });
  h.chrome.scripting.executeScript = async ({target}) => {
    assert.equal(target.tabId, 43);
    return [{ documentId: 'new', result: source }];
  };
  h.setQueryOverride(() => { throw new Error('must not query foreground'); });
  try {
    await h.poll();
    assert.deepEqual({...created}, { url, active: false, ...(reuse ? {windowId: 3} : {}) });
    assert.deepEqual([...group.tabIds], [43]);
    assert.equal(group.groupId, reuse ? 25 : undefined);
    assert.deepEqual(title, reuse ? undefined : [25, 'Vrooli']);
    assert.equal(paired.id, 43);
    assert.deepEqual(pollBody, { token, agent_tabs: true, extension_version: manifest.version,
      protocol_versions: ['1'], capabilities: ['agent-tab', 'close-tabs', 'host-inventory', 'host-poll', 'inline-popup', 'open-extension', 'open-shared-extension', 'permission-inventory', 'recording', 'reload-studio', 'selected-tab-control', 'selected-tab-observations', 'workspace-registration'], preferences: { showPointer: true, closeAgentTabs: false, background: true } });
    assert.deepEqual(ready, {token, session_id:'session'});
    command = { request_id:'close', destination:'close-tab', tab_id:43 };
    await h.poll();
    assert.equal(pollBody.session_id, 'session');
    assert.equal(pollBody.agent_tabs, undefined);
    assert.equal(h.tabRemoveCalls, 0);
    command = { request_id:'popup', destination:'open-extension', studio_id:'session', extension_id:h.chrome.runtime.id };
    h.chrome.tabs.get = async id => ({ id, url, groupId:25, active:true, windowId:8 });
    h.chrome.windows = { update: async () => {} };
    h.setQueryOverride(async () => [await h.chrome.tabs.get(43)]);
    h.chrome.action.openPopup = async ({windowId}) => assert.equal(windowId,8);
    await h.poll();
    assert.deepEqual(ack, {token, request_id:'popup', outcome:'accepted'});
    assert.equal((await h.message({type: 'SELECTED_TAB_STATUS'})).agentTab, true);
    assert.equal((await h.message({type:'SET_AGENT_TABS', source:'http://localhost:9999', enabled:false})).ok, false);
    assert.equal((await h.message({type:'SET_AGENT_TABS', source, enabled:false})).ok, true);
    assert.equal(h.sockets[0].readyState, 3);
  } finally {
    await h.revoke();
    await h.message({type:'FORGET_HOST', source});
  }
});

test('registered host opens a pending tab without a run and reuses it when the agent connects', async () => {
  const host = { source, api, token, agentTabs: true };
  const expiresAt = new Date(Date.now() + 60000).toISOString();
  const url = source + '/chrome-tab.html#agent';
  const created = [];
  const groups = [];
  const pendingCalls = [];
  let pollCount = 0;
  let ready;
  const h = createHarness({ local: { host }, fetch: async (endpoint, init) => {
    const body = init?.body ? JSON.parse(init.body) : {};
    if (endpoint.endsWith('/poll')) {
      pollCount++;
      if (pollCount === 1) return { status: 200, json: async () => ({ request_id: 'run-1', destination: 'agent-tab', pending: true, expires_at: expiresAt }) };
      if (pollCount === 2) return { status: 200, json: async () => ({ ...hostRequest(h), request_id: 'run-2', destination: 'agent-tab' }) };
      return { status: 204 };
    }
    if (endpoint.endsWith('/pending')) {
      pendingCalls.push(body);
      return { status: 204 };
    }
    if (endpoint.endsWith('/ready')) {
      ready = body;
      return { status: 204 };
    }
    if (endpoint.endsWith('/unregister')) return { status: 204 };
    if (endpoint.endsWith('/api/v1/browser/bridge/pair')) {
      assert.equal(body.pairing_code, 'one-time');
      return { ok: true, json: async () => ({
        session_id: 'reused-session', websocket_url: 'ws://localhost:9000/api/v1/browser/bridge/socket?ticket=fixture',
        lease_receipt: 'lease', expires_at: expiresAt,
        permission_profile: { url_allow: ['http://*', 'https://*'], view: true, control: true },
      }) };
    }
    throw new Error('unexpected request ' + endpoint);
  } });
  h.chrome.tabs.create = async options => { created.push(options); return { id: 43, active: false }; };
  h.chrome.tabs.group = async options => { groups.push(options); return 25; };
  h.chrome.tabGroups = { query: async () => [], update: async () => {} };
  h.chrome.tabs.get = async id => ({ id, url, groupId: 25, active: false });
  h.chrome.scripting.executeScript = async ({ target }) => {
    assert.equal(target.tabId, 43);
    return [{ documentId: 'new', result: source }];
  };
  try {
    await h.poll();
    assert.deepEqual({ ...created[0] }, { url, active: false });
    assert.deepEqual([...groups[0].tabIds], [43]);
    assert.equal(pendingCalls.length, 1);
    assert.equal(pendingCalls[0].request_id, 'run-1');
    assert.equal(h.session.pendingShare, undefined);
    // The worker renews its host poll promptly after a response. Wait for
    // the agent's pairing request to reuse the pending tab.
    const deadline = Date.now() + 3000;
    while (!h.sockets.length && Date.now() < deadline) await new Promise(resolve => setTimeout(resolve, 10));
    assert.equal(h.sockets.length, 1);
    assert.equal(ready?.session_id, 'reused-session');
    assert.equal(pendingCalls.length, 1, 'reusing the pending tab must not create another one');
    assert.equal(created.length, 1);
    assert.equal(h.session.pendingTabs && Object.keys(h.session.pendingTabs).length, 0);
  } finally {
    await h.revoke();
    await h.message({ type: 'FORGET_HOST', source });
  }
});

test('a pending existing-tab share is stored without pairing until the agent connects', async () => {
  const host = { source, api, token, agentTabs: true };
  const expiresAt = new Date(Date.now() + 60000).toISOString();
  const pendingCalls = [];
  let pollCount = 0;
  const h = createHarness({ local: { host }, fetch: async (endpoint, init) => {
    const body = init?.body ? JSON.parse(init.body) : {};
    if (endpoint.endsWith('/poll')) {
      pollCount++;
      if (pollCount === 1) return { status: 200, json: async () => ({ request_id: 'run-2', destination: 'existing', pending: true, expires_at: expiresAt }) };
      return { status: 204 };
    }
    if (endpoint.endsWith('/pending')) {
      pendingCalls.push(body);
      return { status: 204 };
    }
    if (endpoint.endsWith('/unregister')) return { status: 204 };
    throw new Error('unexpected request ' + endpoint);
  } });
  const result = await h.poll();
  assert.equal(result, undefined);
  assert.equal(h.tabCreateCalls, 0);
  const share = await h.message({ type: 'PENDING_SHARE_TAB', tabId: 9, tabURL: 'https://example.test/public/start' });
  assert.equal(share.ok, true);
  assert.equal(h.session.pendingShare, undefined);
  assert.equal(h.session.pendingTabs[source + '|run-2']?.tabId, 9);
  assert.deepEqual(pendingCalls, [{ token, request_id: 'run-2' }]);
  await h.message({ type: 'FORGET_HOST', source });
});

test('Device Control can auto-open and pair a dedicated agent tab when opted in', async () => {
  const url = source + '/chrome-tab.html#agent';
  let created, group;
  const h = createHarness({
    local: { agentTabsAllowed: true },
    fetch: async () => ({ ok: true, json: async () => ({
      session_id: 'studio-session', websocket_url: 'ws://localhost:9000/api/v1/browser/bridge/socket?ticket=fixture',
      lease_receipt: 'lease', expires_at: new Date(h.now + 60000).toISOString(),
      permission_profile: { url_allow: ['http://*/*', 'https://*/*'], view: true, control: true },
    }) }),
  });
  h.chrome.tabs.create = async options => { created = options; return { id: 43, active: false }; };
  h.chrome.tabs.group = async options => { group = options; return 25; };
  h.chrome.tabGroups = {
    query: async () => [],
    update: async () => {},
  };
  h.chrome.tabs.get = async id => ({ id, url, groupId: 25, active: false });
  h.chrome.scripting.executeScript = async () => [{ documentId: 'doc', result: source }];
  const result = await h.external({
    type: 'VROOLI_BRIDGE_PREPARE', request_id: 'studio-request', pairing_code: 'studio-abc',
    bridge_origin: 'http://localhost:9000', expires_at: new Date(h.now + 5000).toISOString(),
    openAgentTab: true,
  }, sender);
  assert.equal(result.ok, true);
  assert.deepEqual({ ...created }, { url, active: false });
  assert.deepEqual([...group.tabIds], [43]);
  assert.equal(h.sockets.length, 1);
  assert.equal(h.sockets[0].readyState, MockSocket.OPEN);
  await h.revoke();
});

test('Device Control reports an existing remembered-host agent-tabs opt-in', async () => {
  const h = createHarness({ local: {
    host: { source, api: 'http://127.0.0.1:8888', token: 'a'.repeat(64), agentTabs: true },
  } });
  const status = await h.external({ type: 'VROOLI_BRIDGE_STATUS' }, sender);
  assert.equal(status.agentTabs, true);
  assert.equal(status.agentTabsAllowed, true);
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

function fromDocument(h) {
  return { id: h.chrome.runtime.id, url: h.tabState.url, frameId: 0, tab: { id: h.tabState.id }, documentId: 'doc' };
}

test('recording cannot begin on a sign-in callback or accept steps from one before a navigation signal', async t => {
  const h = createHarness();
  t.after(() => h.message({ type: 'RECORDING_DISCARD' }));
  const initial = h.tabState.url;
  const callback = 'https://example.test/callback#access_token=private-fixture';
  h.commit(callback);
  const start = await h.message({ type: 'RECORDING_START' });
  assert.equal(start.ok, false);
  assert.equal(start.privateAddress, true);
  assert.equal(h.session.localRecording, undefined);
  assert.doesNotMatch(JSON.stringify(start), /private-fixture/);
  h.commit(initial);
  assert.equal((await h.message({ type: 'RECORDING_START' })).ok, true);
  const id = h.session.localRecording.recording.id;
  const step = { action: 'click', selector: 'body', width: 640, height: 480, x: 30, y: 21 };
  const reply = await h.message({ type: 'RECORDING_STEP', id, step }, { ...fromDocument(h), url: callback });
  assert.equal(reply.ok, false);
  assert.equal(h.session.localRecording.recording.state, 'stopped');
  assert.equal(h.session.localRecording.recording.events.length, 0);
  assert.doesNotMatch(JSON.stringify(h.session), /private-fixture/);
});

test('Library receives stopped steps only after a popup click bound to that foreground destination', async t => {
  const h = createHarness();
  t.after(() => h.message({ type: 'RECORDING_DISCARD' }));
  await h.message({ type: 'RECORDING_START' });
  const id = h.session.localRecording.recording.id;
  const source = fromDocument(h);
  const step = { action: 'type', width: 800, height: 600, selector: 'input:only-of-type', value:'omit' };
  await h.message({ type: 'RECORDING_STEP', id, step }, source);
  await h.message({ type: 'RECORDING_STOP' });
  const origin = 'http://127.0.0.1:20698';
  const url = origin + '/library';
  const messages = [];
  const destination = async (tabId, frameId = 0) => {
    let remove;
    h.chrome.runtime.onConnectExternal.connect({
      name:'vrooli-recording-import', sender:{ tab:{id:tabId}, url, origin, frameId },
      postMessage(m) { messages.push(m); },
      onDisconnect:{ addListener(fn) { remove=fn; } }, disconnect(){ remove?.(); }
    });
    const status = await h.message({type:'SELECTED_TAB_STATUS'});
    return status.libraries.find(item=>item.tabId === tabId)?.key;
  };
  assert.equal(await destination(18, 1), undefined);
  h.commit(url);
  const send = (key,sender) => h.message({type:'RECORDING_SEND',id,key},sender);
  assert.equal((await send(await destination(18))).ok,false);
  const old = await destination(h.tabState.id);
  const key = await destination(h.tabState.id);
  assert.equal((await send(old)).ok,false);
  assert.equal((await send(key, fromDocument(h))).ok,false);
  assert(messages.every(m => m.type === 'LISTENING' && !m.recording));
  assert.equal((await send(key)).ok,true);
  const draft = messages.at(-1).recording;
  assert.equal(draft.id,id);
  assert.equal(draft.events[0].redacted,true);
  assert(!JSON.stringify(draft).includes('omit'));
  assert.equal((await send(key)).ok,false);
});

test('recording stays local, accepts only the approved document, and strips all content fields', async t => {
  const h = createHarness();
  const sender = fromDocument(h);
  assert.equal((await h.message({ type: 'RECORDING_START' }, sender)).ok, false);
  assert.equal((await h.message({ type: 'RECORDING_START' })).ok, true);
  t.after(() => h.message({ type: 'RECORDING_DISCARD' }));
  assert.equal(h.badge, 'REC');
  assert.equal((await h.message({ type: 'RECORDING_SAVE' })).ok, false);
  const id = h.session.localRecording.recording.id;
  const step = { action: 'type', width: 800, height: 600, selector: 'input:only-of-type',
    redacted: false, text: 'discard-me', value: 'discard-me', url: 'https://discard-me.example/?q=discard-me' };
  const message = { type: 'RECORDING_STEP', id, step };
  for (const invalid of [{ frameId: 2 }, { tab: { id: 10 } }, { documentId: 'other' }, { id: 'other-extension' }]) {
    assert.equal((await h.message(message, { ...sender, ...invalid })).ok, false);
  }
  assert.equal((await h.message({ ...message, id: 'wrong-recording' }, sender)).ok, false);
  assert.equal((await h.message(message, sender)).ok, true);
  assert.equal((await h.message({ type: 'RECORDING_STOP' })).ok, true);
  assert.equal((await h.message(message, sender)).ok, false);
  assert.equal((await h.message({ type: 'RECORDING_SAVE' }, sender)).ok, false);
  const { recording } = await h.message({ type: 'RECORDING_SAVE' });
  assert.equal(recording.kind, 'browser');
  assert.equal(recording.state, 'stopped');
  assert.equal(recording.id, id);
  assert.equal(recording.events.length, 1);
  assert.equal(recording.events[0].seq, 1);
  assert.equal(recording.events[0].redacted, true);
  assert.equal(recording.events[0].selector, step.selector);
  assert.equal(JSON.stringify(h.session).includes('discard-me'), false);
  assert.equal(JSON.stringify(recording).includes('example.test'), false);
  assert.equal(h.grantCount, 0);
  assert.equal(h.sockets.length, 0);
  assert.equal(h.nativeCalls.length, 0);
  assert.deepEqual(h.local, {});
});

test('local recording is mutually exclusive with pairing, expires and discards its draft', async t => {
  const h = createHarness();
  const socket = await h.pair();
  t.after(() => h.revoke());
  assert.equal((await h.message({ type: 'RECORDING_START' })).ok, false);
  assert.equal(socket.readyState, 1);
  await h.revoke();
  assert.equal((await h.message({ type: 'RECORDING_START' })).ok, true);
  assert.match((await h.compete()).error, /recording/);
  assert.equal(h.grantCount, 1);
  h.now += 5 * 60 * 1000;
  await h.fireAlarm('local-recording-expiry');
  assert.equal(h.session.localRecording.recording.state, 'stopped');
  assert.equal(h.session.localRecording.tabId, undefined);
  assert.equal(h.session.localRecording.documentId, undefined);
  h.now += 15 * 60 * 1000;
  await h.fireAlarm('local-recording-expiry');
  assert.equal(h.session.localRecording, undefined);
  assert.equal((await h.message({ type: 'RECORDING_SAVE' })).ok, false);
});

test('recording stops when focus leaves, a navigation commits or the tab closes', async () => {
  for (const stop of [h => h.sendActivation(10), h => h.commit(h.tabState.url), h => h.removeTab(9)]) {
    const h = createHarness();
    assert.equal((await h.message({ type: 'RECORDING_START' })).ok, true);
    h.removeTab(10);
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(h.session.localRecording.recording.state, 'recording');
    stop(h);
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(h.session.localRecording.recording.state, 'stopped');
    assert.equal(h.badge, '');
    assert.equal((await h.message({ type: 'RECORDING_DISCARD' })).ok, true);
    assert.equal(h.session.localRecording, undefined);
  }
});

test('malformed or content-bearing selectors and keys stop the recorder without retaining payloads', async () => {
  for (const invalid of [
    { action: 'type', selector: '#secret' },
    { action: 'click', selector: 'body>:nth-child(1)[name=secret]', x: 5, y: 5 },
    { action: 'key', key: 'x' },
    { action: 'click', selector: 'body', x: -1, y: 5 },
    { action: 'scroll', delta_x: 0, delta_y: 999999 },
  ]) {
    const h = createHarness();
    assert.equal((await h.message({ type: 'RECORDING_START' })).ok, true);
    const id = h.session.localRecording.recording.id;
    const response = await h.message({ type: 'RECORDING_STEP', id, step: { width: 1024, height: 768, ...invalid } }, fromDocument(h));
    assert.equal(response.ok, false);
    assert.equal(h.session.localRecording.recording.state, 'stopped');
    assert.equal(h.session.localRecording.recording.events.length, 0);
    assert.equal(JSON.stringify(h.session).includes('secret'), false);
  }
});

test('a broker completion closes only an opted-in untouched agent tab', async t => {
  for (const state of ['manual','retained','close','focused','handoff','pinned','unpinned','disabled']) {
    const h = createHarness({ local: { closeAgentTabs: state !== 'retained' } });
    t.after(() => h.revoke());
    const socket = await h.pair(true);
    if (state !== 'manual') h.markAgentTab();
    if (state === 'focused') h.sendActivation(9);
    if (state === 'handoff') socket.serverSend({ type: 'handoff', request_id: state });
    if (state === 'disabled') h.chrome.storage.onChanged.listener({ closeAgentTabs: { newValue: false } }, 'local');
    if (state === 'unpinned') h.pin();
    if (state === 'pinned') h.chrome.tabs.get = async () => ({ ...h.tabState, pinned: true });
    await new Promise(resolve => setImmediate(resolve));
    socket.serverSend({ type: 'revoke' });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(socket.readyState, 3);
    assert.equal(h.tabRemoveCalls, state === 'close' ? 1 : 0, state);
  }
});

test('takeover revokes control before opening the exact approved tab', async t => {
  const h = createHarness({ local: { closeAgentTabs: true } });
  const socket = await h.pair(true);
  t.after(() => h.revoke());
  assert.equal((await h.message({ type: 'TAKE_OVER_TAB' })).ok, false);
  h.markAgentTab();
  let seen;
  h.chrome.tabs.update = async (tabId, options) => {
    assert.equal(socket.readyState, 3);
    seen = [tabId, options.active];
  };
  assert.equal((await h.message({ type: 'TAKE_OVER_TAB' })).ok, true);
  assert.deepEqual(seen, [9, true]);
  assert.equal(h.tabRemoveCalls, 0);
});

test('a handoff during targeting cancels native input before dispatch', async t => {
  const gate = deferred(), started = deferred();
  const h = createHarness({ runScript: () => { started.resolve(); return gate.promise; } });
  const socket = await h.pair(true);
  t.after(() => h.revoke());
  socket.serverSend({ type: 'act', request_id: 'input', action: { type: 'type', selector: '#search', value: 'text' } });
  await started.promise;
  socket.serverSend({ type: 'handoff', request_id: 'control' });
  gate.resolve([{ documentId: 'doc', result: { editable: true } }]);
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(h.nativeCalls.length, 0);
  assert.equal(socket.sent.at(-1).type, 'handoff_complete');
  assert.equal((await h.message({ type: 'SELECTED_TAB_STATUS' })).observing, true);
});

test('a single-site share refuses navigation to an allowed different origin before dispatch', async t => {
  const h = createHarness({ allow: ['https://*/*'] });
  const socket = await h.pair(true);
  t.after(() => h.revoke());
  socket.serverSend({ type: 'act', request_id: 'nav', action: { type: 'navigate', url: 'https://other.test/' } });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.sent.at(-1).reason, 'url_scope');
  assert.equal(h.tabUpdates, 0);
});

test('a user-dismissed debugger ends either type of approved tab without reconnecting', async t => {
  for (const agentTab of [false, true]) {
    const h = createHarness();
    const socket = await h.pair(true);
    t.after(() => h.revoke());
    if (agentTab) h.markAgentTab();
    h.chrome.debugger.onDetach.listener({ tabId: 10 }, 'canceled_by_user');
    assert.equal(socket.readyState, 1);
    h.chrome.debugger.onDetach.listener({ tabId: 9 }, 'canceled_by_user');
    assert.equal(socket.readyState, 3);
    assert.equal((await h.message({type: 'SELECTED_TAB_STATUS'})).sharing, false);
  }
});

test('pairing rejects user information before the URL can reach the broker', async () => {
  const h = createHarness();
  h.commit('https://alice:private-fixture@example.test/public/');
  assert.match((await h.compete()).error, /Invalid selected tab/);
  assert.equal(h.grantCount, 0);
  assert.equal(h.sockets.length, 0);
});

test('a credential-bearing address cannot be paired or sent during a handoff', async t => {
  const base = 'https://example.test/public/';
  const callbacks = [
    'callback?code=private-fixture&state=state',
    'callback?client_secret=private-fixture',
    'callback#access_token=private-fixture&expires_in=3600',
    '#/callback?%69d_token=private-fixture',
    '?apiKey=private-fixture',
  ].map(value => base + value);
  for (const url of callbacks) {
    const h = createHarness();
    t.after(() => h.revoke());
    h.commit(url);
    const result = await h.compete();
    assert.equal(h.grantCount, 0);
    assert.equal(h.sockets.length, 0);
    assert.match(result.error, /sign-in/);
    assert.doesNotMatch(result.error, /private-fixture/);
  }
  const h = createHarness();
  const socket = await h.pair(true);
  t.after(() => h.revoke());
  for (const url of callbacks) {
    h.commit(url);
    for (const type of ['scope_check','preview','observe','accessibility_tree','act']) {
      socket.serverSend({ type, request_id:type, action:{ type:'click', selector:'#save' } });
      await new Promise(resolve => setImmediate(resolve));
      assert.equal(socket.sent.at(-1).request_id, type);
      assert.equal(socket.sent.at(-1).reason, 'private_content', type);
    }
  }
  assert.doesNotMatch(JSON.stringify(socket.sent), /private-fixture/);
  assert.equal(h.nativeCalls.length, 0);
  const landing = base+'done?task=completed#code';
  h.commit(landing);
  socket.serverSend({ type:'scope_check', request_id:'resume' });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.sent.at(-1).url, landing);
  assert.equal(h.grantCount, 1);
});

test('a tab grant can open only the approved socket and its single ticket', async () => {
  const endpoint = 'ws://localhost:9000/api/v1/browser/bridge/socket';
  for (const socket of [
    endpoint, endpoint + '?ticket=', endpoint + '?ticket=a&ticket=b', endpoint + '?ticket=one#other',
    endpoint.replace('localhost', 'other.test') + '?ticket=one',
    endpoint.replace('localhost', 'person:private-fixture@localhost') + '?ticket=one',
    endpoint.replace('socket', 'another') + '?ticket=one',
    endpoint.replace('ws:', 'wss:') + '?ticket=one',
  ]) {
    const h = createHarness({
      fetch: async () => ({ ok: true, json: async () => ({
        session_id: 'approved', websocket_url: socket, lease_receipt: 'unused',
        expires_at: new Date(Date.now() + 30000).toISOString(),
        permission_profile: { url_allow: ['https://example.test/*'] },
      }) }),
    });
    const result = await h.compete();
    assert.match(result.error, /invalid tab connection/);
    assert.doesNotMatch(result.error, /private-fixture|ticket=/);
    assert.equal(h.sockets.length, 0);
  }
});

test('unexpected Chrome exceptions are private and only the extension popup can grant access', async () => {
  const h = createHarness();
  h.setQueryOverride(() => { throw new Error('https://private-fixture.test/?ticket=one'); });
  assert.doesNotMatch((await h.compete()).error, /ticket|private-fixture/);
  assert.equal(await h.message({ type: 'PAIR_SELECTED_TAB' }, { id: 'other' }), undefined);
  assert.equal(await h.message({ type: {} }), undefined);
  assert.equal(h.grantCount, 0);
});

test('revoking broad access immediately ends affected leases only', async t => {
  for (const acrossSites of [true, false]) {
    const h = createHarness();
    t.after(() => h.revoke());
    const socket = await h.pair(true, acrossSites);
    h.chrome.permissions.contains = async () => false;
    await h.chrome.permissions.onRemoved.listener();
    assert.equal(socket.readyState, acrossSites ? 3 : 1);
  }
});

test('a failed reconnect for an earlier tab cannot revoke its replacement lease', async t => {
  const h = createHarness();
  t.after(() => h.revoke());
  const first = await h.pair();
  const started = deferred();
  const pending = deferred();
  h.setQueryOverride(() => { started.resolve(); return pending.promise; });
  first.close();
  await started.promise;
  await h.revoke();
  h.setQueryOverride(null);
  const second = await h.pair();
  pending.resolve([]);
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(second.readyState, 1);
  assert.equal(h.sockets.length, 2);
  assert.equal((await h.message({ type: 'SELECTED_TAB_STATUS' })).connected, true);
});

async function controlsHarness(t, { background = false, allow } = {}) {
  const h = createHarness({ grantLifetime: 150_000, allow });
  t.after(() => h.revoke());
  const socket = await h.pair(background);
  let sequence = 0;
  let documentId = 'doc';
  let onTarget;
  h.chrome.scripting.executeScript = async options => {
    assert.equal(options.target.tabId, h.tabState.id);
    const response = result => [{ frameId: 0, documentId, result }];
    if (options.func.name === 'inspectPage') return response({ origin: new URL(h.tabState.url).origin });
    if (options.func.name !== 'inspectInput') return [];
    const [query] = options.args;
    assert.equal(query.value, undefined, 'page probe must never receive input text');
    if (query.type === 'accessibility_tree') return response({
      nodes: [{ name: 'Sample', role: 'button', ref: 'e' + ++sequence }],
      viewport: { width: 800, height: 600, deviceScaleFactor: 1 },
    });
    assert.equal(options.target.documentIds[0], 'doc');
    if (onTarget) await onTarget(query);
    return response({ x: 25, y: 40, hidden: background });
  };
  const send = async (type, action) => {
    socket.serverSend({ type, request_id: type, action });
    await new Promise(resolve => setImmediate(resolve));
    return socket.sent.at(-1);
  };
  const view = () => send('accessibility_tree');
  const act = (ref, extra) => send('act', { type: 'click', ref, ...extra });
  const first = await view();
  assert.equal(first.controls?.nodes[0]?.ref, 'e1', first.reason);
  return { h, socket, view, act, send, switchDocument() { documentId = 'replacement'; }, probe(fn) { onTarget = fn; } };
}

test('semantic controls are local to one observation, document, share and minute', async t => {
  const { h, view, act, switchDocument } = await controlsHarness(t);
  assert.equal((await act('e1')).type, 'action_complete');
  assert.equal((await act('e1', { selector: '#different' })).reason, 'reference_invalid');
  assert.equal((await act('e997')).reason, 'reference_stale');
  assert.equal((await view()).controls.nodes[0].ref, 'e2');
  assert.equal((await act('e1')).reason, 'reference_stale');
  h.now += 60001;
  assert.equal((await act('e2')).reason, 'reference_stale');
  assert.equal((await view()).controls.nodes[0].ref, 'e3');
  switchDocument();
  assert.equal((await act('e3')).type, 'denied');
  assert.equal(h.nativeCalls.length, 2, 'only the first click reached Chrome');
});

test('switching tabs or withdrawing consent between target resolution and dispatch blocks native input', async t => {
  for (const event of ['activate', 'handoff', 'revoke', 'reload']) {
    const { h, socket, act, probe } = await controlsHarness(t);
    probe(() => {
      if (event === 'activate') h.sendActivation(h.otherTabState.id);
      else if (event === 'reload') h.commit(h.tabState.url);
      else socket.serverSend({ type: event, request_id: event });
    });
    await act('e1');
    assert.equal(h.nativeCalls.length, 0, event);
  }
});

test('cross-site navigation under a broader grant still invalidates prior page references', async t => {
  const { h, act } = await controlsHarness(t, { allow: ['https://*/*'] });
  h.commit('https://other.test/public/start');
  await act('e1');
  assert.equal(h.nativeCalls.length, 0);
});

test('a hover cancelled at target confirmation never enables focus emulation', async t => {
  const { h, act, probe } = await controlsHarness(t, { background: true });
  const changes = [];
  const original = h.chrome.debugger.sendCommand;
  h.chrome.debugger.sendCommand = async (target, name, params) => {
    if (name === 'Emulation.setFocusEmulationEnabled') changes.push(params.enabled);
    return original(target, name, params);
  };
  probe(query => { if (query.confirm) h.commit(h.tabState.url); });
  assert.equal((await act('e1', { type: 'hover' })).type, 'denied');
  assert.deepEqual(changes, []);
  assert.equal(h.nativeCalls.length, 0);
});

async function selectedReturn() {
  const state = { approval: false, private: false, document: 'new', calls: [], inspections: [] };
  const options = {
    grantLifetime: 1000,
    async route(url, request) {
      const body = JSON.parse(request.body);
      state.calls.push({ url, credentials: request.credentials, redirect: request.redirect, body });
      if (!state.approval) return { status: 204 };
      if (body.action === 'available') return { status: 200, json: async () => ({
        requested: true, expires_at: new Date(h.now + (state.late ? -1 : 45000)).toISOString(),
      }) };
      state.approval = false;
      if (body.action !== 'claim') return { status: 204 };
      if (state.replaceDocument) state.document = 'replacement';
      if (state.claim) {
        state.claim.started.resolve();
        await state.claim.release.promise;
      }
      return { status: 200, json: async () => ({
        ...hostRequest(h), return_route: { api, token: 'b'.repeat(64) },
        ...(state.otherBridge && { bridge_origin: 'http://localhost:9001' }),
      }) };
    },
    inspect(options) {
      state.inspections.push(options.target);
      return [{ frameId: 0, documentId: state.document,
        result: state.private ? { private: true } : { origin: 'https://example.test' } }];
    },
  };
  let h = createHarness(options);
  state.wakeWorker = () => {
    const { session, now } = h;
    h = createHarness(options);
    Object.assign(h.session, structuredClone(session));
    h.now = now;
    return h;
  };
  const offer = { ...hostRequest(h), type: 'VROOLI_BRIDGE_PREPARE', return_route: { api, token } };
  assert.equal((await h.external(offer, sender)).ok, true);
  const result = await h.message({
    type: 'PAIR_SELECTED_TAB', prepared: true, source, origin: offer.bridge_origin,
    pairingCode: offer.pairing_code, expiresAt: Date.parse(offer.expires_at),
    tabId: h.tabState.id, tabURL: h.tabState.url, background: true, acrossSites: true,
  });
  assert.equal(result.ok, true, result.error);
  state.expire = async () => {
    h.now += 1000;
    h.sockets[0].close();
    await new Promise(resolve => setImmediate(resolve));
    assert.equal((await h.message({ type: 'SELECTED_TAB_STATUS' })).sharing, false);
  };
  state.check = () => h.checkReturn(source, offer.request_id);
  return { state, h };
}

test('a cold extension worker can return after phone sleep with only the session locator', async () => {
  const { state, h } = await selectedReturn();
  await state.expire();
  h.now += 6 * 60 * 60 * 1000;
  const fresh = state.wakeWorker();
  try {
    assert.equal(fresh.sockets.length, 0);
    await state.check();
    assert.equal(state.inspections.length, 0);
    state.approval = true;
    await state.check();
    assert.equal(fresh.grantCount, 1);
    assert.equal(fresh.sockets.length, 1);
    assert.equal(h.sockets[0].readyState, 3);
    assert.equal(fresh.tabCreateCalls, 0);
    assert.equal(fresh.session.retained, undefined);
  } finally { await fresh.revoke(); }
});

test('forgetting in Chrome cancels even a delayed pairing response', async () => {
  const { state, h } = await selectedReturn();
  await state.expire();
  state.claim = { started: deferred(), release: deferred() };
  state.approval = true;
  const connecting = state.check();
  await state.claim.started.promise;
  try {
    const result = await h.message({ type: 'FORGET_SELECTED_TAB', tabId: h.tabState.id });
    assert.equal(result.ok, true);
  } finally { state.claim.release.resolve(); }
  await connecting;
  assert.equal(h.session.retained, undefined);
  assert.equal(h.grantCount, 1);
  assert.equal(h.sockets.length, 1);
});

test('return keeps only a bounded tab locator through sleep and requires each new owner decision', async () => {
  const { state, h } = await selectedReturn();
  try {
    const started = h.now;
    await state.expire();
    assert.deepEqual(Object.keys(h.session.retained).sort(),
      ['api', 'background', 'bridge', 'requestId', 'site', 'source', 'tabId', 'token', 'until']);
    assert.equal(h.session.retained.until, started + 86400000);
    assert.equal(h.session.retained.tabId, h.tabState.id);
    assert.doesNotMatch(JSON.stringify([h.local, h.session]), /example\.test|lease-1|one-time|session-1|ticket=/);
    assert.deepEqual(state.calls, ['connected', 'available'].map(action => ({
      url: api + '/api/v1/browser/hosts/return', credentials: 'omit', redirect: 'error',
      body: { token, request_id: 'run-1', action },
    })));
    h.now += 6 * 60 * 60 * 1000;
    await h.checkReturn(source, 'another-conversation');
    await h.checkReturn('http://localhost:8999', 'run-1');
    assert.equal(state.calls.length, 2);
    await state.check();
    assert.equal(state.inspections.length, 0);
    assert.equal(h.grantCount, 1);
    state.private = state.approval = true;
    await state.check();
    assert.equal(state.calls.at(-1).body.action, 'blocked');
    state.private = false;
    await state.check();
    assert.equal(h.grantCount, 1);
    state.approval = true;
    await state.check();
    assert.equal(h.grantCount, 2);
    assert.equal(h.sockets.length, 2);
    assert.equal(h.session.retained, undefined);
    assert.ok(state.inspections.length >= 3);
    assert.ok(state.inspections.every(item => item.tabId === h.tabState.id));
    assert.equal(h.tabCreateCalls + h.tabRemoveCalls + h.tabUpdates, 0);
    assert.equal(h.nativeCalls.length, 0);
    assert.equal((await h.message({ type: 'SELECTED_TAB_STATUS' })).sharing, true);
  } finally { await h.revoke(); }
});

for (const [change, reason] of Object.entries({
  origin: 'the site changed', document: 'the page changed during pairing', bridge: 'the bridge changed',
  close: 'the original tab closed', forget: 'the person forgot the tab', age: 'a day passed',
  stop: 'the person explicitly stopped sharing', late: 'the pending approval expired',
})) {
  test('a retained tab cannot reconnect after ' + reason, async () => {
    const { state, h } = await selectedReturn();
    try {
      if (change === 'stop') {
        h.now += 1000; // Explicit stop wins even when the timer has not yet run.
        await h.revoke();
      } else await state.expire();
      if (change === 'origin') h.commit('https://mail.example.test/inbox');
      if (change === 'document') state.replaceDocument = true;
      if (change === 'bridge') state.otherBridge = true;
      if (change === 'close') {
        h.removeTab(h.tabState.id);
        await new Promise(resolve => setImmediate(resolve));
      }
      if (change === 'forget') {
        const reply = await h.message({ type: 'FORGET_SELECTED_TAB', tabId: h.tabState.id });
        assert.equal(reply.ok, true);
      }
      if (change === 'age') h.now += 86400000;
      if (change === 'late') state.late = true;
      state.approval = true;
      await state.check();
      assert.equal((await h.message({ type: 'SELECTED_TAB_STATUS' })).sharing, false);
      assert.equal(h.sockets.length, 1);
      assert.equal(h.nativeCalls.length, 0);
      assert.equal(h.tabCreateCalls + h.tabRemoveCalls + h.tabUpdates, 0);
      if (change !== 'document') assert.equal(h.grantCount, 1);
      if (['age', 'close', 'stop', 'forget'].includes(change)) assert.equal(h.session.retained, undefined);
      if (change !== 'document' && change !== 'bridge') assert.equal(state.inspections.length, 0);
    } finally { await h.revoke(); }
  });
}


test('an idle remembered host acknowledges and reloads on an explicit owner request', async () => {
  let pollCount = 0;
  const acks = [];
  const polls = [];
  const h = createHarness({ local: { host: { source, api: 'http://127.0.0.1:8888', token: 'a'.repeat(64) } },
    fetch: async (url, init) => {
      const body = init?.body ? JSON.parse(init.body) : {};
      if (url.endsWith('/hosts/poll')) {
        polls.push(body);
        pollCount++;
        if (pollCount === 1) return { status: 200, ok: true, json: async () => ({ request_id: 'reload-unique', destination: 'reload-extension' }) };
        return { status: 204, ok: true };
      }
      if (url.endsWith('/hosts/ack')) {
        acks.push(body);
        return { status: 204, ok: true };
      }
      return { status: 204, ok: true };
    } });
  try {
    await h.poll();
    await new Promise(resolve => setTimeout(resolve, 100));
    assert.equal(h.reloadCalls(), 1);
    assert.equal(polls.length, 1, 'no poll may race the pending reload');
    assert.deepEqual(acks, [{ token: 'a'.repeat(64),
      request_id: 'reload-unique', outcome: 'accepted' }]);
    assert.equal(polls[0].extension_version, manifest.version);
  } finally {
    await h.message({ type: 'FORGET_HOST', source });
  }
});

test('a reload refused by the host is acknowledged instead of reported as delivered', async () => {
  const acks = [];
  let pollCount = 0;
  const h = createHarness({ local: { host: { source, api: 'http://127.0.0.1:8888', token: 'a'.repeat(64) } },
    fetch: async (url, init) => {
      const body = init?.body ? JSON.parse(init.body) : {};
      if (url.endsWith('/hosts/poll')) {
        pollCount++;
        if (pollCount === 1) return { status: 200, ok: true, json: async () => ({ request_id: 'reload-busy', destination: 'reload-extension' }) };
        return { status: 204, ok: true };
      }
      if (url.endsWith('/hosts/ack')) { acks.push(body); return { status: 409, ok: false }; }
      return { status: 204, ok: true };
    } });
  try {
    await h.poll();
    await new Promise(resolve => setTimeout(resolve, 100));
    assert.equal(h.reloadCalls(), 0);
    assert.equal(acks.length, 1);
    assert.equal(acks[0].request_id, 'reload-busy');
    assert.equal(acks[0].outcome, 'accepted');
  } finally {
    await h.message({ type: 'FORGET_HOST', source });
  }
});

test('owner confirmation ends only the same selected share and never interrupts protected work', async () => {
  const acks = [];
  const h = createHarness({ route: async (url, init) => {
    acks.push(JSON.parse(init.body));
    return { ok: true };
  } });
  const reload = async (request_id, stop_share_id) => {
    await h.deliverRequest({ destination: 'reload-extension', request_id, stop_share_id }, { api, token });
    return acks.at(-1);
  };
  try {
    const socket = await h.pair();
    assert.equal((await reload('first')).reason, 'sharing');
    assert.equal(socket.readyState, MockSocket.OPEN);
    h.session.pending = { expiresAt: h.now + 5000 };
    assert.equal((await reload('second', 'first')).reason, 'busy');
    delete h.session.pending;
    h.session.localRecording = { expiresAt: h.now + 5000, recording: { state: 'recording' } };
    assert.equal((await reload('third', 'first')).reason, 'busy');
    delete h.session.localRecording;
    h.markAgentTab();
    assert.equal((await reload('fourth', 'first')).reason, 'busy');
    assert.equal(socket.readyState, MockSocket.OPEN);
    await h.revoke();
    const replacement = await h.pair();
    assert.equal((await reload('fifth', 'first')).reason, 'sharing');
    assert.equal(replacement.readyState, MockSocket.OPEN);
    assert.equal((await reload('sixth', 'fifth')).outcome, 'accepted');
    assert.equal(replacement.readyState, 3);
    assert.equal(h.local.reloadRequestId, 'sixth');
    await new Promise(resolve => setTimeout(resolve, 100));
    assert.equal(h.reloadCalls(), 1);
  } finally { await h.revoke(); }
});

test('an active share refuses an external reload request', async () => {
  const h = createHarness();
  await h.pair();
  const result = await h.external({ type: 'VROOLI_BRIDGE_RELOAD' }, sender);
  assert.equal(result.ok, false);
  assert.equal(result.reason, 'busy');
  await new Promise(resolve => setTimeout(resolve, 100));
  assert.equal(h.reloadCalls(), 0);
  await h.revoke();
});

test('a finished agent tab is reused by the next run instead of creating another tab', async () => {
  const host = { source, api, token, agentTabs: true };
  const url = source + '/chrome-tab.html#agent';
  const expiresAt = new Date(Date.now() + 60000).toISOString();
  const tabs = new Map([[43, { id: 43, url: 'about:blank', groupId: 25, active: false, incognito: false }]]);
  const removed = [];
  const updated = [];
  let created = 0;
  let pollCount = 0;
  const h = createHarness({ local: { host }, fetch: async (endpoint, init) => {
    if (endpoint.endsWith('/poll')) {
      pollCount++;
      if (pollCount <= 2) return { status: 200, json: async () => ({
        ...hostRequest(h), request_id: 'run-' + pollCount, destination: 'agent-tab', expires_at: expiresAt,
      }) };
      return { status: 204 };
    }
    if (endpoint.endsWith('/ready')) return { status: 204 };
    if (endpoint.endsWith('/unregister')) return { status: 204 };
    if (endpoint.endsWith('/api/v1/browser/bridge/pair')) return { ok: true, json: async () => ({
      session_id: 'session-' + pollCount, websocket_url: 'ws://localhost:9000/api/v1/browser/bridge/socket?ticket=fixture',
      lease_receipt: 'lease', expires_at: expiresAt,
      permission_profile: { url_allow: ['http://*/*', 'https://*/*'], view: true, control: true },
    }) };
    throw new Error('unexpected request ' + endpoint);
  } });
  h.chrome.tabs.create = async options => {
    created++;
    tabs.set(43, { id: 43, url: options.url, groupId: 25, active: false, incognito: false });
    return { id: 43, active: false };
  };
  h.chrome.tabs.group = async () => 25;
  h.chrome.tabGroups = { query: async () => [], update: async () => {} };
  h.chrome.tabs.get = async id => tabs.get(id) || null;
  h.chrome.tabs.update = async (id, change) => {
    updated.push({ id, ...change });
    Object.assign(tabs.get(id), { url: change.url });
  };
  h.chrome.tabs.remove = async id => { removed.push(id); tabs.delete(id); };
  h.chrome.scripting.executeScript = async ({ target }) => {
    assert.equal(target.tabId, 43);
    return [{ documentId: 'doc', result: source }];
  };
  try {
    await h.poll();
    while (!h.sockets.length) await new Promise(resolve => setTimeout(resolve, 10));
    assert.equal(created, 1);
    assert.equal(h.local.agentTabs['43'].state, 'leased');
    await h.revoke();
    assert.equal(h.local.agentTabs['43'].state, 'idle');
    await h.poll();
    const deadline = Date.now() + 3000;
    while (h.sockets.length < 2 && Date.now() < deadline) await new Promise(resolve => setTimeout(resolve, 10));
    assert.equal(h.sockets.length, 2);
    assert.equal(created, 1, 'second run must reuse the retained agent tab');
    assert.deepEqual(updated, [{ id: 43, url }]);
    assert.deepEqual(removed, []);
    assert.equal(h.local.agentTabs['43'].state, 'leased');
  } finally {
    await h.revoke();
    await h.message({ type: 'FORGET_HOST', source });
  }
});

test('agent tab retention closes expired, pending and excess idle tabs but preserves newly idle ones', async () => {
  const now = Date.now();
  const idleEntry = (tabId, ago) => ({ tabId, groupId: 25, state: 'idle', createdAt: now - ago - 1000, idleSince: now - ago, lastUsedAt: now - ago });
  const tabs = new Map([43, 44, 45, 46, 47, 48, 50, 51].map(id => [id, { id, url: 'https://example.test/', groupId: 25, active: false, pinned: false, incognito: false }]));
  const removed = [];
  const h = createHarness({ local: {
    agentTabs: {
      '43': idleEntry(43, 25 * 60 * 60 * 1000),
      '44': idleEntry(44, 5000), '45': idleEntry(45, 4000), '46': idleEntry(46, 3000), '47': idleEntry(47, 2000), '48': idleEntry(48, 1000),
      '50': { tabId: 50, groupId: 25, state: 'pending', createdAt: now - 60000, expiresAt: now - 1 },
      '51': { tabId: 51, groupId: 25, state: 'idle', idleSince: now - 1000, lastUsedAt: now - 1000, protected: true },
    },
  } });
  h.chrome.tabs.get = async id => tabs.get(id) || null;
  h.chrome.tabs.remove = async id => { removed.push(id); tabs.delete(id); };
  await h.fireAlarm('agent-tab-retention');
  assert.deepEqual(removed.sort((a, b) => a - b), [43, 44, 50]);
  assert.deepEqual(Object.keys(h.local.agentTabs).map(Number).sort((a, b) => a - b), [45, 46, 47, 48]);
});


test('owner close-tab delivery removes only the exact safe listed tab', async () => {
  const host = { source, api, token, agentTabs: true };
  let pollCount = 0;
  const h = createHarness({ local: { host }, fetch: async endpoint => {
    if (endpoint.endsWith('/poll')) {
      pollCount++;
      if (pollCount === 1) return { status: 200, json: async () => ({
        ...hostRequest(h), request_id: 'close-1', destination: 'close-tab', tab_id: 9,
      }) };
      return { status: 204 };
    }
    if (endpoint.endsWith('/unregister')) return { status: 204 };
    throw new Error('unexpected request ' + endpoint);
  } });
  h.chrome.tabs.get = async id => ({ id, url: 'https://example.test/public/start', active: false, incognito: false });
  try {
    await h.poll();
    assert.equal(h.tabRemoveCalls, 1);
  } finally {
    await h.message({ type: 'FORGET_HOST', source });
  }
});

test('an explicit device-control close_tab revoke closes the dedicated agent tab', async t => {
  const h = createHarness();
  const socket = await h.pair(true);
  t.after(() => h.revoke());
  h.markAgentTab();
  socket.serverSend({ type: 'revoke', close_tab: true });
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.readyState, 3);
  assert.equal(h.tabRemoveCalls, 1);
});

test('preview fallback reports decoded JPEG dimensions and releases stalled waits', async () => {
  const context = {
    atob, Blob, clearTimeout, setTimeout, TabDeadlineError: class extends Error {},
    chrome: { debugger: { sendCommand: async () => { throw new Error('surface unavailable'); } } },
    tabDeadline: promise => promise, leaseIsLive: () => true,
    createImageBitmap: async () => ({ width: 800, height: 450, close() {} }),
  };
  vm.runInNewContext(fs.readFileSync(path.join(path.dirname(workerPath), 'capture.js'), 'utf8'), context);
  const lease = {};
  await Promise.all([context.waitForScreencastFrame(lease, 1), context.waitForScreencastFrame(lease, 1)]);
  assert.equal(lease.screencastWaiters.length, 0);
  lease.screencastImage = { data: 'YWJj', width: 3200, height: 1800 };
  const shot = await context.captureFrame(lease, {});
  assert.equal(shot.width, 800);
  assert.equal(shot.height, 450);
});

test('owner popup preference writes are scoped and acknowledged from Chrome storage', async () => {
  for (const key of ['showPointer', 'agentTabsAllowed']) {
    let sent = false;
    const acks = [];
    const h = createHarness({ local: { host: { source, api: 'http://127.0.0.1:8888', token: 'a'.repeat(64) } },
      fetch: async (url, init) => {
        if (url.endsWith('/hosts/poll') && !sent) {
          sent = true;
          return { status: 200, ok: true, json: async () => ({
            request_id: 'settings', destination: 'preference', preference: { key, value: false },
          }) };
        }
        if (url.endsWith('/hosts/ack')) acks.push(JSON.parse(init.body));
        return { status: 204, ok: true };
      } });
    try {
      await h.poll();
      if (key === 'showPointer') {
        assert.equal(h.local.showPointer, false);
        assert.deepEqual(acks[0].preferences, { showPointer: false, closeAgentTabs: false, background: true });
      } else {
        assert.equal(h.local.agentTabsAllowed, undefined);
        assert.equal(acks.length, 0);
      }
    } finally { await h.message({ type: 'FORGET_HOST', source }); }
  }
});

test('an admitted click reports its original contact when release immediately navigates', async t => {
  const { h, socket } = await controlsHarness(t);
  const original = h.chrome.debugger.sendCommand;
  h.chrome.debugger.sendCommand = async (target, name, params) => {
    const response = await original(target, name, params);
    if (params.type === 'mouseReleased') h.commit('https://example.test/public/next');
    return response;
  };
  socket.serverSend({type:'act', request_id:'click', present:true, action:{type:'click',ref:'e1'}});
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(socket.sent.at(-1).activity?.kind,'click');
});

test('remote handoff only pairs the exact active Studio tab and never opens a replacement', async t => {
  const h = createHarness();
  t.after(() => h.revoke());
  const host = { source, api:'http://127.0.0.1:8888', token:'a'.repeat(64) };
  const request = { ...hostRequest(h), destination:'shared-tab', studio_id:'session-1' };
  await h.deliverRequest(request,host);
  assert.equal(h.grantCount,0);
  await h.deliverRequest({ ...request, destination:'share-tab', tab_id:9,
    studio_code:'studio-123', studio_origin:request.bridge_origin },host);
  assert.equal(h.grantCount,1);
  await h.deliverRequest({ ...request, studio_id:'session-other' },host);
  assert.equal(h.grantCount,1);
  await h.deliverRequest(request,host);
  assert.equal(h.grantCount,2);
  assert.equal(h.tabCreateCalls,0);
  assert.equal(h.sockets.length,2);
  assert.equal(h.sockets[0].readyState,3);
  assert.equal(h.sockets[1].readyState,1);
});

test('host inventory proves absence only with management and filters unrelated extensions', async () => {
  const self = { id: 'offokopcpedbcbhcpgfclbhgnibkjeem', version: manifest.version, enabled: true };
  const companion = { id: 'glkbmfelkldgpbiogkcbagnifkiedgkb', version: '1.2.0', enabled: false };
  let allowed = false, reads = 0;
  const list = [self, { id: 'other' }];
  const context = { chrome: {
    runtime: { id: self.id, getManifest: () => manifest },
    permissions: { contains: async () => allowed },
    management: { getAll: async () => { reads++; return list; } },
  } };
  for (const name of ['companions.js', 'contract.js']) {
    vm.runInNewContext(fs.readFileSync(path.join(path.dirname(workerPath), name), 'utf8'), context);
  }
  const read = async () => JSON.parse(JSON.stringify(await context.bridgeHostInventory()));
  assert.deepEqual(await read(), { inventory_status: 'partial', extension_inventory: [self] });
  Object.assign(context, { setTimeout, clearTimeout });
  context.chrome.runtime.sendMessage = async (id, message) => {
    if (message.type === 'vrooli.extension.describe' && id === companion.id) return { id, version: companion.version };
  };
  assert.deepEqual(await read(), { inventory_status: 'partial', extension_inventory: [self, { ...companion, enabled: true }] });
  context.chrome.runtime.sendMessage = async () => ({ id: 'other', version: '1' });
  assert.deepEqual((await read()).extension_inventory, [self]);
  assert.equal(reads, 0);
  allowed = true;
  assert.deepEqual(await read(), { inventory_status: 'complete', extension_inventory: [self] });
  list.push({ ...companion, permissions: ['storage'] });
  assert.deepEqual(await read(), { inventory_status: 'complete', extension_inventory: [self, companion] });
  context.chrome.management.getAll = async () => { throw Error('revoked'); };
  assert.equal((await read()).inventory_status, 'partial');
});

test('host polls negotiate inventory and recover after a server downgrade', async () => {
  const polls = [];
  const h = createHarness({ local: { host: { source, api: 'http://127.0.0.1:8888', token: 'a'.repeat(64) } },
    fetch: async (url, init) => {
      if (url.endsWith('/hosts/poll')) polls.push(JSON.parse(init.body));
      if (polls.length === 2) return { status: 400, ok: false };
      return { status: 204, ok: true, headers: { get: key => key === 'X-Vrooli-Host-Inventory' ? '1' : null } };
    } });
  try {
    await h.poll();
    await h.poll();
    await h.poll();
    assert.deepEqual(polls.map(p => p.inventory_status), [undefined, 'partial', undefined]);
    assert.equal(h.managementCalls, 1);
  } finally {
    await h.message({ type: 'FORGET_HOST', source });
  }
});

test('host popup commands acknowledge only successful first-party popup opens', async () => {
  const acks = [];
  const h = createHarness({ route: async (url, init) => {
    acks.push(JSON.parse(init.body));
    return { ok: true };
  } });
  const open = async extension_id => {
    await h.deliverRequest({ destination: 'open-extension', request_id: 'popup', extension_id }, { api, token });
    return acks.at(-1).outcome;
  };
  let own = 0;
  h.chrome.runtime.id = 'offokopcpedbcbhcpgfclbhgnibkjeem';
  h.chrome.action.openPopup = async () => own++;
  assert.equal(await open(h.chrome.runtime.id), 'accepted');
  assert.equal(own, 1);
  const companion = 'glkbmfelkldgpbiogkcbagnifkiedgkb';
  const calls = [];
  h.chrome.runtime.sendMessage = async (id, message) => {
    calls.push([id, message.type]);
    return { ok: true };
  };
  assert.equal(await open('a'.repeat(32)), 'refused');
  assert.equal(await open(companion), 'accepted');
  assert.deepEqual(calls, [[companion, 'vrooli.extension.openPopup']]);
  h.chrome.runtime.sendMessage = async () => { throw Error('uninstalled'); };
  assert.equal(await open(companion), 'refused');
});

test('a desktop popup follows only the exact live Studio tab, even when Chrome has another window selected', async t => {
  const acks = [];
  const h = createHarness({ route: async (_, init) => { acks.push(JSON.parse(init.body)); return { ok:true }; } });
  t.after(() => h.revoke());
  const host = { source, api, token };
  const request = { ...hostRequest(h), studio_id: 'session-1' };
  const tab = { ...h.tabState, active: false, windowId: 17 };
  h.chrome.tabs.get = async () => tab;
  await h.deliverRequest({ ...request, destination:'share-tab', tab_id:tab.id,
    studio_code:'studio-123', studio_origin:request.bridge_origin },host);
  const calls = [];
  h.chrome.tabs.update = async (id, opts) => calls.push(['activate', id, opts.active]);
  h.chrome.windows = { update: async (id, opts) => calls.push(['focus', id, opts.focused]) };
  h.chrome.tabs.query = async () => [tab];
  h.chrome.runtime.sendMessage = async (id, message) => {
    calls.push(['popup', id, message.windowId, message.tabId]);
    return {ok:true};
  };
  const extension_id = 'glkbmfelkldgpbiogkcbagnifkiedgkb';
  const open = { ...request, destination:'open-extension', extension_id };
  await h.deliverRequest({ ...open, studio_id:'other' },host);
  assert.equal(acks.at(-1).reason,'popup_target_changed');
  assert.deepEqual(calls, []);
  await h.deliverRequest(open,host);
  assert.equal(acks.at(-1).outcome,'accepted');
  assert.deepEqual(calls, [['activate',9,true],['focus',17,true],['popup',extension_id,17,9]]);
  h.chrome.tabs.query = async () => [h.otherTabState];
  await h.deliverRequest(open,host);
  assert.equal(acks.at(-1).reason,'popup_target_changed');
  assert.equal(calls.filter(([type]) => type === 'popup').length,1);
});

for (const scenario of ['resume', 'different document', 'no server key', 'different registration', 'expired', 'protected page', 'server revoked']) {
  test('Studio reload uses one-time host key and same document proof: ' + scenario, async t => {
    const host = { source, api, token };
    let ack;
    const inspect = () => [{documentId:'selected',result: scenario === 'protected page'
      ? {private:true} : {origin:'https://example.test'}}];
    const h = createHarness({ inspect, route: async (_, init) => { ack = JSON.parse(init.body); return { ok:true }; } });
    t.after(() => h.revoke());
    const request = { ...hostRequest(h), studio_id:'session-1' };
    await h.deliverRequest({ ...request, destination:'share-tab', tab_id:9, studio_code:'studio-123', studio_origin:request.bridge_origin },host);
    const socket = h.sockets[0];
    const reload = { ...request, destination:'reload-extension' };
    await h.deliverRequest({ ...reload, studio_id:'stale' },host);
    assert.equal(ack.outcome,'refused');
    assert.equal(h.reloadCalls(),0);
    await h.deliverRequest(reload,host);
    assert.equal(socket.readyState,MockSocket.OPEN);
    assert.equal(socket.sent.some(msg => msg.type === 'revoke'),false);
    if (scenario === 'protected page') {
      assert.equal(h.reloadCalls(),0);
      assert.equal(ack.outcome,'refused');
      return;
    }
    assert.equal(h.reloadCalls(),1);
    assert.equal(ack.outcome,'accepted');
    assert.equal(atob(ack.handoff_key).length,32);
    assert.equal(h.local.reloadRequestId,undefined);
    const saved = JSON.stringify(h.local);
    assert.ok(!saved.includes(ack.handoff_key));
    assert.doesNotMatch(saved,/ticket=|lease-1|session-1|selected|example.test/);
    const polls = [];
    let key = ack.handoff_key;
    const local = { ...JSON.parse(saved), host: scenario === 'different registration' ? { ...host, token:'b'.repeat(64) } : host };
    const next = createHarness({ local, denyLease: scenario === 'server revoked', inspect: () => [{documentId:scenario === 'different document' ? 'new' : 'selected',
      result:{origin:'https://example.test'}}], fetch: async (url, init) => {
      const body = JSON.parse(init.body);
      if (url.endsWith('/hosts/poll')) {
        polls.push(body);
        if (body.handoff_request_id) {
          const handoff_key = key;
          key = undefined;
          if (scenario === 'no server key') return {ok:false,status:409};
          return {ok:true,status:200,json:async () => ({handoff_key})};
        }
      }
      return {ok:true,status:204};
    } });
    if (scenario === 'expired') next.now += 16000;
    t.after(async () => { await next.message({ type:'FORGET_HOST', source }); await next.revoke(); });
    await next.poll();
    assert.equal(local.studioReload,undefined);
    assert.deepEqual(polls[0],{token:local.host.token,handoff_request_id:request.request_id});
    const restored = scenario === 'resume';
    assert.equal(next.sockets.length,restored || scenario === 'server revoked' ? 1 : 0);
    assert.equal(next.grantCount,0);
    assert.equal((await next.message({type:'SELECTED_TAB_STATUS'})).sharing,restored);
    assert.equal(polls[1].reload_request_id,restored ? request.request_id : undefined);
    assert.equal(polls[1].studio_id,restored ? request.studio_id : undefined);
    if (restored) {
      assert.equal(next.sockets[0].sent[0].lease_receipt,'lease-1');
      assert.equal(next.sockets[0].sent[0].document_id,'selected');
      assert.equal(next.sockets[0].sent[0].tab_id,'9');
    }
  });
}

test('inline actions stay bound to the live background share and only the shown action can run once', async t => {
  let ack;
  const h = createHarness({ route: async (_, init) => { ack = JSON.parse(init.body); return { ok:true }; } });
  t.after(() => h.revoke());
  const host = { source, api, token };
  const request = { ...hostRequest(h), studio_id: 'session-1' };
  h.chrome.tabs.get = async () => ({ ...h.tabState, active:false, windowId:17 });
  await h.deliverRequest({ ...request, destination:'share-tab', tab_id:9,
    studio_code:'studio-123', studio_origin:request.bridge_origin },host);
  const send = async (extension_id, action = 'open', studio_id = request.studio_id) => {
    await h.deliverRequest({ ...request, destination:'open-extension', extension_id, studio_id, popup_command:{ action } },host);
    return ack;
  };
  const own = h.chrome.runtime.id;
  const companion = 'glkbmfelkldgpbiogkcbagnifkiedgkb';
  assert.equal((await send(own,'open','other')).reason,'popup_target_changed');
  assert.equal((await send('unknown')).outcome,'refused');
  const hide = (await send(own)).popup_state.actions[0];
  assert.equal(hide.label,'Hide agent actions');
  assert.equal((await send(own, 'hide')).outcome,'refused');
  assert.equal((await send(companion,hide.id)).outcome,'refused');
  assert.equal((await send(own,hide.id)).popup_state.actions[0].label,'Show agent actions');
  assert.equal(h.local.showPointer,false);
  assert.equal((await send(own,hide.id)).outcome,'refused');

  const calls = [];
  h.chrome.runtime.sendMessage = async (id, message) => {
    calls.push([id, message.type, message.studioId, message.tabId, message.windowId, message.action]);
    return { ok:true, popup_state:{title:'Example', message:'Ready', secret:'omit', actions:[{id:'choose',label:'Choose', secret:'omit'}]} };
  };
  const view = (await send(companion)).popup_state;
  assert.equal(JSON.stringify(ack).includes('omit'),false);
  assert.equal((await send(companion,view.actions[0].id)).outcome,'accepted');
  assert.deepEqual(calls,['open','choose'].map(action =>
    [companion,'vrooli.extension.inlinePopup','session-1',9,17,action]));
  const stale = ack.popup_state.actions[0].id;
  h.commit(h.tabState.url);
  assert.equal((await send(companion,stale)).reason,'popup_target_changed');
  assert.equal(calls.length,2);
  h.chrome.runtime.sendMessage = async () => {
    h.commit(h.tabState.url);
    return { ok:true, popup_state:view };
  };
  assert.equal((await send(companion)).reason,'popup_target_changed');
  assert.equal(ack.popup_state,undefined);
});
