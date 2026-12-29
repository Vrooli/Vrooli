import { registerExtensionActions } from './lib/extension-actions.js';
import { isGeneratedPassword } from './lib/generator.js';
import { toolbarState } from './lib/toolbar.js';
import { looksLikeKnownSite } from './lib/lookalike.js';

registerExtensionActions(chrome, { handle, page });

let port, ownerToken, workspace, enrolled, rejected;
let recentSave;
let expires = 0;
const activeForms = new Map();
function clearForms() {
  const sends = [...activeForms.values()];
  activeForms.clear();
  return Promise.allSettled(sends.map((send) => send('CLEAR')));
}
function forget() {
  recentSave = null;
  ownerToken = null;
  expires = 0;
  enrolled = null;
  workspace = null;
  port?.disconnect();
  port = null;
  return Promise.all([clearForms(), chrome.storage.session.clear()]);
}
function authenticated(token) {
  ownerToken = token;
  expires = Date.now() + 15 * 60 * 1000;
  chrome.alarms.create('session-end', { when: expires });
}
const offline = () => Object.assign(new Error('The local vault did not answer.'), { code: 'unavailable' });

function native(operation, scope, payload = {}, session_id = '') {
  return new Promise((resolve, reject) => {
    if (!port) {
      port = chrome.runtime.connectNative('com.vrooli.secrets_manager');
      const current = port;
      current.onDisconnect.addListener(() => {
        if (port === current) {
          port = null;
          enrolled = null;
          forget();
        }
      });
    }
    const connection = port;
    const request_id = crypto.randomUUID();
    const timer = setTimeout(() => {
      finish();
      reject(offline());
    }, 15000);
    function finish() {
      clearTimeout(timer);
      connection.onMessage.removeListener(receive);
      connection.onDisconnect.removeListener(disconnect);
    }
    function disconnect() {
      finish();
      reject(offline());
    }
    function receive(response) {
      if (response.request_id !== request_id) return;
      finish();
      if (response.ok === true) resolve(response);
      else
        reject(
          Object.assign(
            new Error(
              response.code === 'unauthorized'
                ? 'Check your sign-in and vault access.'
                : 'The vault declined. Refresh and try again.',
            ),
            { code: response.code },
          ),
        );
    }
    connection.onMessage.addListener(receive);
    connection.onDisconnect.addListener(disconnect);
    connection.postMessage({
      protocol: 'vrooli.secrets.native/1',
      operation,
      request_id,
      session_id,
      scope,
      nonce: crypto.randomUUID(),
      extension_id: chrome.runtime.id,
      expires_at: Math.floor(Date.now() / 1000) + 90,
      payload: { workspace_id: workspace || '', session_token: ownerToken || '', ...payload },
    });
  });
}

function scopeFor(tab, documentId = 'control', item) {
  const url = new URL(tab.url);
  if (!['http:', 'https:'].includes(url.protocol)) throw new Error('Open a website first.');
  return {
    origin: url.origin,
    tab_id: String(tab.id),
    frame_id: 'frame-0',
    document_id: documentId,
    item_id: item?.item_id || 'metadata',
    item_revision: item?.revision || 0,
  };
}

async function draw(tabId, facts) {
  const state = toolbarState(facts);
  const canvas = new OffscreenCanvas(48, 48);
  const ctx = canvas.getContext('2d');
  ctx.strokeStyle = ctx.fillStyle = state.color;
  ctx.lineWidth = 4;
  ctx.beginPath();
  ctx.arc(24, 24, 20, 0, Math.PI * 2);
  if (state.dashed) {
    ctx.setLineDash([6, 4]);
    ctx.stroke();
  } else ctx.fill();
  ctx.fillStyle = 'white';
  ctx.beginPath();
  ctx.roundRect(16, 12, 16, 24, [8, 8, 0, 0]);
  ctx.fill();
  ctx.fillStyle = state.color;
  ctx.fillRect(26, 25, 4, 4);
  if (state.key === 'lookalike') {
    ctx.beginPath();
    ctx.moveTo(8, 40);
    ctx.lineTo(40, 8);
    ctx.stroke();
  }
  await Promise.all([
    chrome.action.setIcon({ tabId, imageData: ctx.getImageData(0, 0, 48, 48) }),
    chrome.action.setBadgeText({ tabId, text: state.badge }),
    chrome.action.setBadgeBackgroundColor({ tabId, color: '#bf302a' }),
    chrome.action.setTitle({ tabId, title: state.label }),
  ]);
}

async function current() {
  const [tab] = await chrome.tabs.query({ active: true, lastFocusedWindow: true });
  if (!tab?.url) throw new Error('Open a website first.');
  return tab;
}

async function read(tab) {
  if (expires && expires <= Date.now()) await forget();
  const scope = scopeFor(tab);
  const { origin } = scope;
  let windowState;
  try {
    const response = await native('window', scope);
    windowState = JSON.parse(response.payload.window);
    workspace = windowState.workspace;
    for (let page = 2; windowState.more; page++) {
      const next = JSON.parse((await native('window', scope, { page: String(page) })).payload.window);
      if (next.locked || next.workspace !== workspace) {
        windowState = next;
        break;
      }
      windowState.items.push(...next.items);
      windowState.asks.push(...next.asks);
      windowState.access.push(...next.access);
      windowState.more = next.more;
    }
    if (windowState.open) ownerToken = 'open-mode';
    if (windowState.locked) await clearForms();
    if ((windowState.private || windowState.pair) && ownerToken) await forget();
  } catch (error) {
    if (ownerToken) await forget();
    else await clearForms();
    windowState = error.code === 'unauthorized' ? { join: true } : { offline: true };
  }
  const { items = [], asks = [] } = windowState;
  const known = items.map((item) => item.uri).filter(Boolean);
  const resemblance = looksLikeKnownSite(origin, known);
  const approved = Boolean((await chrome.storage.local.get(origin))[origin]);
  await draw(tab.id, {
    looksLikeKnownSite: resemblance.lookalike,
    unreachable: windowState.offline,
    locked: windowState.locked || windowState.join,
    waitingCount: asks.length,
    loginFits: approved && known.includes(origin),
  });
  return { ...windowState, items, asks, approved, origin, tabId: tab.id, resemblance };
}

async function page(tab) {
  const { origin } = scopeFor(tab);
  const [frame] = await chrome.scripting.executeScript({ target: { tabId: tab.id }, files: ['content.js'] });
  const send = (type, extra = {}) =>
    chrome.tabs.sendMessage(tab.id, { type, origin, ...extra }, { documentId: frame.documentId });
  const discovery = await send('DISCOVER');
  if (!discovery?.documentId) throw new Error('The page changed. Try again.');
  return {
    ...discovery,
    send: (type, extra) => send(type, { ...extra, documentId: discovery.documentId }),
    id: frame.documentId,
  };
}

async function enroll(scope) {
  if (enrolled === scope.origin) return;
  await native('enroll', scope, { enrollment_token: ownerToken });
  enrolled = scope.origin;
}

async function credential(scope, field, passphrase = '') {
  const permission = await native('owner-use', scope, { field });
  const unlock = await native('unlock', scope, { field, grant_id: permission.payload.grant_id });
  const response = await native('fill', scope, { field, passphrase }, unlock.session_id);
  if (!response.payload?.credential) throw new Error('No value came back.');
  return response.payload.credential;
}

function savedItem(state, tab, form) {
  if (
    !recentSave ||
    recentSave.until <= Date.now() ||
    tab.id !== recentSave.tab ||
    form?.id !== recentSave.doc
  )
    return;
  return state.items.find(
    (i) =>
      i.uri === state.origin &&
      i.item_id === recentSave.item?.item_id &&
      i.revision === recentSave.item.revision,
  );
}
async function handle(message, target = current) {
  const tab = await target();
  const control = scopeFor(tab);
  const { origin } = control;
  if (message.type !== 'STATE' && (message.origin !== origin || message.tabId !== tab.id))
    throw new Error('You changed sites. Reopen the window.');
  if (message.type === 'SHARED') {
    const { action, item_id, session } = message;
    try {
      const result = await native('shared-browser', control, { action, item_id, session });
      return result.payload;
    } catch {
      throw new Error('Check the saved address, vault lock and protected browser connection.');
    }
  }
  if (message.type === 'PAIR' || message.type === 'CLAIM') {
    const result = await native(message.type.toLowerCase(), control);
    if (result.payload?.status === 'pending') throw new Error('Approve this number in the app first.');
    return {};
  }
  if (message.type === 'LOGIN') {
    const response = await native('login', control, { email: message.email, password: message.password });
    authenticated(response.payload.session_token);
    workspace = null;
    return {};
  }
  if (message.type === 'LOCK' || message.type === 'UNLOCK') {
    const result = await native(message.type === 'LOCK' ? 'lock' : 'open-vault', control, {
      passphrase: message.passphrase || '',
    });
    if (result.payload?.session_token) authenticated(result.payload.session_token);
    if (message.type === 'LOCK') {
      await forget();
    }
    return {};
  }
  const state = await read(tab);
  if (message.type === 'STATE') {
    if (state.approved && !state.locked && !state.offline && !state.join && !state.resemblance.lookalike) {
      const form = await page(tab).catch(() => null);
      state.saved = savedItem(state, tab, form);
      state.form = form && {
        id: form.id,
        fields: form.fields,
        hasPassword: form.hasPassword,
        canSubmit: form.canSubmit,
        failed: form.documentId === rejected,
      };
    }
    return state;
  }
  if (message.type === 'EXIT') {
    await clearForms();
    await native('exit-all', control);
    return {};
  }
  if (state.join || state.offline || state.locked) throw new Error('Open the vault first.');
  if (['PAUSE', 'RESUME'].includes(message.type)) {
    if (!state.access.some((g) => g.id === message.id && g.driver))
      throw new Error('This session has ended.');
    await native(message.type.toLowerCase(), control, {
      grant_id: message.id,
      passphrase: message.passphrase || '',
    });
    return {};
  }
  if (message.type === 'LEAVE') {
    if (!state.access.some((g) => g.id === message.id)) throw new Error('Access changed.');
    await native('leave', control, { request_id: message.id });
    return {};
  }
  if (message.type === 'DECIDE') {
    const ask = state.asks.find((a) => a.id === message.id && a.request_digest === message.digest);
    if (!ask) throw new Error('This request has changed.');
    if (Boolean(message.returning) !== (ask.status === 'owner_turn')) throw new Error('Reopen this request.');
    await native(message.returning ? 'give-back' : message.yes ? 'approve' : 'deny', control, {
      request_id: ask.id,
      request_digest: ask.request_digest,
      passphrase: message.passphrase || '',
    });
    return {};
  }
  if (state.resemblance.lookalike) throw new Error('Check the address before continuing.');
  if (message.type === 'ENABLE') {
    const pattern = new URL(origin).protocol + '//' + new URL(origin).hostname + '/*';
    await enroll(control);
    const [script] = (await chrome.scripting.getRegisteredContentScripts()).filter((s) =>
      s.matches.includes(pattern),
    );
    if (!script)
      await chrome.scripting.registerContentScripts([
        { id: 'star-' + crypto.randomUUID(), matches: [pattern], js: ['content.js'] },
      ]);
    await chrome.storage.local.set({ [origin]: true });
    return {};
  }
  if (message.type === 'DISABLE') {
    await activeForms
      .get(tab.id)?.('CLEAR')
      .catch(() => {});
    activeForms.delete(tab.id);
    await chrome.storage.local.remove(origin);
    const pattern = new URL(origin).protocol + '//' + new URL(origin).hostname + '/*';
    const ids = (await chrome.scripting.getRegisteredContentScripts())
      .filter((s) => s.matches.includes(pattern))
      .map((s) => s.id);
    if (ids.length) await chrome.scripting.unregisterContentScripts({ ids });
    await chrome.permissions.remove({ origins: [pattern] });
    return {};
  }
  if (!state.approved) throw new Error('Turn on this site first.');
  const form = await page(tab);
  if (form.id !== message.documentId) throw new Error('The page changed. Reopen the window.');
  if (message.type === 'AFTER_SAVE') {
    const saved = savedItem(state, tab, form);
    if (!saved || saved.item_id !== message.itemId) throw new Error('The save has changed or expired.');
    if (message.action !== 'only_me') {
      await native('after-save', scopeFor(tab, form.id, saved), {
        action: message.action,
        passphrase: message.passphrase || '',
      });
    }
    recentSave = null;
    return {};
  }
  const item = state.items.find(
    (i) =>
      i.item_id === message.itemId &&
      i.revision === message.revision &&
      i.uri === origin &&
      (i.type === 'login' ||
        (i.type === 'card' && message.type === 'CARD') ||
        (i.type === 'api_credential' && message.type === 'COPY' && message.field === 'token')),
  );
  if (!item && !['SAVE', 'SAVE_KEY', 'GENERATE'].includes(message.type))
    throw new Error('The login changed. Refresh it.');
  const scope = scopeFor(tab, form.id, item);
  await enroll(scope);
  if (message.type === 'SAVE_KEY') {
    const { selection } = await form.send('SELECTION');
    if (!selection || selection.length > 8192 || /\s/.test(selection))
      throw new Error('Select just the key on the page first.');
    const result = await native('save', scope, {
      vault_id: 'personal',
      kind: 'api_credential',
      uri: origin,
      name: new URL(origin).hostname + ' key',
      password: selection,
    });
    recentSave = { item: result.metadata?.[0], tab: tab.id, doc: form.id, until: Date.now() + 55000 };
    return {};
  }
  if (['SAVE', 'UPDATE'].includes(message.type)) {
    const login = message.login ?? (await form.send('COLLECT'));
    if (message.login && message.type === 'UPDATE' && login.password === '') {
      login.password = await credential(scope, 'password');
      if ((await current()).id !== tab.id || (await page(tab)).id !== form.id)
        throw new Error('The page changed.');
    }
    if (!login?.password) throw new Error('Enter a password before saving.');
    const result = await native(message.type.toLowerCase(), scope, {
      vault_id: 'personal',
      uri: origin,
      name: login.name?.trim() || item?.name || new URL(origin).hostname,
      username: login.username || '',
      password: login.password,
    });
    if (message.type === 'SAVE')
      recentSave = { item: result.metadata?.[0], tab: tab.id, doc: form.id, until: Date.now() + 55000 };
    return {};
  }
  if (message.type === 'COPY') {
    if (!['token', 'totp', 'password', 'username'].includes(message.field))
      throw new Error('Choose a login field.');
    const value = message.field === 'username' ? item.username : await credential(scope, message.field);
    if ((await current()).id !== tab.id || (await page(tab)).id !== form.id)
      throw new Error('The page changed.');
    return { value };
  }
  const values = {};
  const has = (field) => form.fields.includes(field);
  if (message.type === 'CARD') {
    if (!has('number') || item.type !== 'card' || !origin.startsWith('https://'))
      throw new Error('Open a secure card form at the saved address first.');
    const card = JSON.parse(await credential(scope, 'card', message.passphrase));
    for (const key of ['number', 'cardholder', 'expiry', 'cvc'])
      if (card[key] && has(key)) values[key] = card[key];
  } else if (message.type === 'GENERATE') {
    if (!has('new') && !has('password')) throw new Error('Open a password field first.');
    if (!isGeneratedPassword(message.password)) throw new Error('Generate another password.');
    values[has('new') ? 'new' : 'password'] = message.password;
  } else if (message.type === 'SIGN_IN') {
    if (has('username') && item.username) values.username = item.username;
    if (has('password')) values.password = await credential(scope, 'password');
    if (has('totp') && item.hasCode) values.totp = await credential(scope, 'totp');
    if (!Object.keys(values).length) throw new Error('No matching sign-in fields here.');
  } else throw new Error('Unknown action.');
  if ((await target()).id !== tab.id) throw new Error('The active tab changed.');
  rejected = null;
  const applied = await form.send('APPLY', {
    values,
    signIn: message.type === 'SIGN_IN' && message.submit === true,
  });
  if (!applied?.filled) throw new Error(applied?.error || 'The form changed.');
  activeForms.set(tab.id, form.send);
  return { submitted: applied.submitted };
}

// Content scripts can request a trusted window or signal rejection. They
// cannot invoke any of the owner actions, including clipboard operations.
chrome.runtime.onMessage.addListener((message, sender, reply) => {
  if (sender.id !== chrome.runtime.id) return;
  if (sender.tab) {
    if (sender.frameId !== 0 || !sender.tab.active) return;
    if (message.type === 'OPEN') chrome.action.openPopup().catch(() => {});
    if (message.type === 'REJECTED') rejected = message.documentId;
    return;
  }
  if (sender.url?.split('?')[0] !== chrome.runtime.getURL('popup.html')) return;
  handle(message).then(
    (result) => reply({ ok: true, ...result }),
    (error) => reply({ ok: false, error: error.message }),
  );
  return true;
});

function refresh() {
  current()
    .then(read)
    .catch(() => {});
}
chrome.tabs.onActivated.addListener(refresh);
chrome.tabs.onUpdated.addListener((_, change, tab) => {
  if (tab.active && change.status === 'complete') refresh();
});
chrome.alarms.onAlarm.addListener(async () => {
  if (expires && expires <= Date.now()) await forget();
  refresh();
});
chrome.tabs.onRemoved.addListener((id) => activeForms.delete(id));
chrome.runtime.onInstalled.addListener(() => chrome.alarms.create('waiting', { periodInMinutes: 1 }));
