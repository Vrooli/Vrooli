import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerExtensionActions } from './extension-actions.js';

const bridge = 'offokopcpedbcbhcpgfclbhgnibkjeem';
const manifest = JSON.parse(readFileSync(new URL('../manifest.json', import.meta.url)));

function register(t, overrides, vault) {
  let receive;
  registerExtensionActions({
    runtime: {
      id: 'glkbmfelkldgpbiogkcbagnifkiedgkb',
      getManifest: () => manifest,
      onMessageExternal: { addListener: (listener) => (receive = listener) },
    },
    ...overrides,
  }, vault);
  t.after(() => delete globalThis.vrooliExtensionAction);
  return receive;
}

test('only the Device Control worker receives a synchronous identity reply', (t) => {
  const receive = register(t);
  const describe = { type: 'vrooli.extension.describe' };
  const replies = [];
  const reply = (response) => replies.push(response);
  assert.equal(receive(describe, { id: 'other' }, reply), false);
  assert.equal(receive(describe, { id: bridge, tab: {} }, reply), false);
  assert.equal(replies.length, 0);
  assert.equal(receive(describe, { id: bridge }, reply), false);
  assert.deepEqual(replies, [{ id: 'glkbmfelkldgpbiogkcbagnifkiedgkb', version: manifest.version }]);
});

test('only the Device Control worker can request the popup', async (t) => {
  assert.deepEqual(manifest.externally_connectable, { ids: [bridge] });
  let calls = 0;
  const receive = register(t, { action: { openPopup: async () => ++calls } });
  const open = { type: 'vrooli.extension.openPopup' };
  assert.equal(receive(open, { id: 'other' }), false);
  assert.equal(receive(open, { id: bridge, tab: {} }), false);
  assert.equal(receive({ type: 'COPY' }, { id: bridge }), false);
  const response = await new Promise((reply) => assert.equal(receive(open, { id: bridge }, reply), true));
  assert.deepEqual(response, { ok: true });
  assert.equal(calls, 1);
});

test('managed preparation reveals only the bound origin and protected route', async (t) => {
  const tab = { id: 7, url: 'https://user:pass@example.org:8443/login?key=private#fragment' };
  register(t, {
    tabs: {
      async query(filter) {
        assert.deepEqual(filter, { active: true, lastFocusedWindow: true });
        return [tab];
      },
    },
  });
  const invoke = globalThis.vrooliExtensionAction;
  const action = 'prepare_credential_use';
  assert.deepEqual(await invoke({ action: 'discover' }), { actions: [action] });
  const result = await invoke({ action, tabId: 7, args: { origin: 'https://spoof.test' } });
  assert.equal(result.origin, 'https://example.org:8443');
  assert.equal(result.operation, 'inject');
  assert.match(result.next, /secrets-manager browser open/);
  assert.doesNotMatch(JSON.stringify(result), /private|pass|fragment/);
  await assert.rejects(invoke({ action: 'SIGN_IN', tabId: 7 }));
  await assert.rejects(invoke({ action }));
  await assert.rejects(invoke({ action, tabId: 8 }), /active tab changed/);
  tab.pendingUrl = 'https://other.test';
  await assert.rejects(invoke({ action, tabId: 7 }));
  delete tab.pendingUrl;
  tab.url = 'chrome://settings';
  await assert.rejects(invoke({ action, tabId: 7 }));
});

test('shared popup stays in the selected window and fails closed when focus changes', async (t) => {
  let tab = { id: 7, windowId: 3, url: 'https://example.org/' };
  const opened = [];
  const receive = register(t, {
    tabs: { query: async () => [tab] },
    action: { openPopup: async (options) => opened.push(options) },
  });
  const open = (target) => new Promise((reply) =>
    receive({ type: 'vrooli.extension.openPopup', ...target }, { id: bridge }, reply));
  const target = { tabId: 7, windowId: 3 };
  assert.equal((await open(target)).ok, true);
  assert.equal((await open({ tabId: 7 })).ok, false);
  assert.equal((await open({ ...target, windowId: 9 })).ok, false);
  for (const change of [{ id: 1 }, { incognito: true }, { pendingUrl: 'https://other.test' }, { url: 'chrome://settings' }]) {
    tab = { id: 7, windowId: 3, url: 'https://example.org/', ...change };
    assert.equal((await open(target)).ok, false);
  }
  assert.deepEqual(opened, [{ windowId: 3 }]);
});

test('inline login uses the leased background tab, hides credentials and rejects replays', async (t) => {
  const target = { tabId: 16, windowId: 4, studioId: 'lease' };
  const tab = { id: 16, windowId: 4, active: false, url: 'https://site.test/?secret' };
  const origin = 'https://site.test';
  const form = { id: 'document', fields: ['password'] };
  const filled = [];
  const receive = register(t, {
    tabs: { get: async () => tab },
    storage: { local: { get: async () => ({ [origin]: true }) } },
  }, {
    page: async () => form,
    handle: async (message, getTab) => {
      assert.equal(await getTab(), tab);
      if (message.type !== 'STATE') return filled.push(message);
      const item = { type: 'login', name: 'Work', username: 'private', item_id: 'internal', revision: 8, uri: origin };
      return { approved: true, form, resemblance: {}, items: [item, { ...item, uri: 'https://other.test' }] };
    },
  });
  const invoke = (action, extra) => new Promise(reply =>
    receive({ type: 'vrooli.extension.inlinePopup', ...target, action, ...extra }, { id: bridge }, reply));
  const open = async () => {
    const result = await invoke('open');
    assert.doesNotMatch(JSON.stringify(result), /secret|private|internal/);
    assert.deepEqual(result.popup_state.actions.map(a => a.label), ['Fill Work']);
    return result.popup_state.actions[0].id;
  };
  const id = await open();
  assert.equal((await invoke(id, { studioId: 'other' })).ok, false);
  assert.equal((await invoke(id)).ok, true);
  assert.equal((await invoke(id)).ok, false);
  assert.equal((await invoke('COPY')).ok, false);
  assert.equal((await invoke('open', { windowId: 7 })).ok, false);
  const stale = await open();
  tab.url = 'https://other.test';
  assert.equal((await invoke(stale)).ok, false);
  assert.deepEqual(filled, [{ type: 'SIGN_IN', origin, tabId: 16, documentId: 'document',
    itemId: 'internal', revision: 8, submit: false }]);
});

test('inline generation stays on the shared document and returns no password', async (t) => {
  const form = { id: 'doc', fields: ['new'], documentId: 'form' };
  let documentId = 'doc';
  const writes = [];
  const receive = register(t, {
    tabs: {
      get: async () => ({ id: 1, windowId: 3, url: 'https://site.test/' }),
      sendMessage: async (_, message) => {
        if (message.type === 'DISCOVER') return form;
        writes.push(message);
        return { filled: true };
      },
    },
    storage: { local: { get: async () => ({}) } },
    scripting: { executeScript: async () => [{ documentId }] },
  }, { page: async () => form });
  const invoke = action => new Promise(reply =>
    receive({ type: 'vrooli.extension.inlinePopup', tabId: 1, windowId: 3, studioId: 's', action }, { id: bridge }, reply));
  const generate = async () => invoke((await invoke('open')).popup_state.actions[0].id);
  const response = await generate();
  assert.equal(response.ok, true);
  assert.equal(writes[0].values.new.length, 24);
  assert.equal(writes[0].emptyOnly, true);
  assert.equal(JSON.stringify(response).includes(writes[0].values.new), false);
  documentId = 'replaced';
  assert.equal((await generate()).ok, false);
  assert.equal(writes.length, 1);
});
