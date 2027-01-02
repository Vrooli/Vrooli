import { renderAgents } from './lib/agents.js';
import { renderGenerator, fillNewPassword } from './lib/generator.js';
import { renderAsk, summary } from './lib/request.js';
import { windowModel, COPY_FIELD } from './lib/window.js';
import { icon } from './lib/icons.js';

const $ = (selector) => document.querySelector(selector);
const main = $('main'),
  nav = $('nav'),
  find = $('#find'),
  notice = $('#notice');
const panel = location.search === '?panel';
const app = chrome.runtime.getManifest().name;
let challenge = false;
let state = {},
  activeTab = 'this-site',
  ask,
  timer,
  revision = 0;
document.body.classList.toggle('panel', panel);
function el(tag, text, cls) {
  const node = document.createElement(tag);
  if (text) node.textContent = text;
  if (cls) node.className = cls;
  return node;
}
function note(text) {
  notice.textContent = text;
  notice.hidden = false;
  clearTimeout(timer);
  timer = setTimeout(() => (notice.hidden = true), 3800);
}
function run(action) {
  return Promise.resolve()
    .then(action)
    .catch((e) => note(e.message));
}
function button(label, action, cls) {
  const node = el('button', label, cls);
  node.type = 'button';
  node.onclick = () => run(action);
  return node;
}
function input(label, type = 'password') {
  const field = el('input');
  field.type = type;
  field.placeholder = label;
  field.autocomplete = 'off';
  field.setAttribute('aria-label', label);
  return field;
}
function banner(actor, tag, title, detail, action) {
  const card = action ? button('', action, 'art') : el('div', null, 'art');
  card.append(el('span', tag, 'tag'), el('b', title || actor), el('small', detail));
  if (action) card.append(el('span', state.asks.length ? 'Review request →' : 'Manage access →', 'link'));
  return card;
}
function agentActivity() {
  const request = state.asks[0];
  if (request) {
    const count = state.asks.length;
    const site = state.items.find((i) => i.item_id === request.places?.[0]?.item_id);
    return banner(
      request.requested_by,
      count === 1 ? 'Access request' : count + ' requests',
      request.requested_by + ' is asking',
      [site?.name, summary(request)].filter(Boolean).join(' · '),
      () => (count === 1 ? openAsk(request.id) : choose('agents')),
    );
  }
  const grant = state.access?.[0];
  if (grant)
    return banner(
      grant.actor,
      grant.driver ? 'Device Control' : 'Vault access',
      grant.actor +
        (grant.driver === 'paused'
          ? ' is paused'
          : grant.driver === 'driving'
            ? ' is browsing'
            : ' has access'),
      grant.origin || state.items.find((i) => i.item_id === grant.item)?.name,
      () => choose('agents'),
    );
}
function scene(kind) {
  const band = el('div', null, 'scene ' + kind);
  band.setAttribute('aria-hidden', 'true');
  band.append(el('span', '✦'));
  return band;
}
function say(title, text) {
  main.append(el('h2', title));
  if (text) main.append(el('p', text));
}
async function send(type, extra = {}) {
  const result = await chrome.runtime.sendMessage({
    type,
    origin: state.origin,
    tabId: state.tabId,
    documentId: state.form?.id,
    ...extra,
  });
  if (!result?.ok) throw new Error(result?.error || 'Reopen this window.');
  return result;
}
async function act(type, extra = {}, message) {
  await send(type, extra);
  ask = null;
  await refresh();
  if (message) note(message);
}
async function leave(grant, item) {
  const warning = 'Access ended. The site may still be signed in.';
  await act('LEAVE', { id: grant.id });
  if (!state.access || state.access.some((row) => row.id === grant.id)) return;
  if (!grant.driver) return note(warning);
  main.replaceChildren();
  find.hidden = nav.hidden = notice.hidden = true;
  say(grant.actor + ' has left.', grant.origin || item?.uri || item?.name);
  main.append(
    el('p', warning),
    button('Done', () => choose('agents'), 'primary'),
  );
}
function remember() {
  if (state.origin)
    chrome.storage.session.set({ [state.origin]: { activeTab, query: find.value, ask: ask?.id } });
}
function choose(tab) {
  notice.hidden = true;
  activeTab = tab;
  find.value = '';
  ask = null;
  remember();
  render();
}
function openAsk(id) {
  ask = state.asks.find((a) => a.id === id);
  remember();
  render();
}
function editLogin(item) {
  find.hidden = notice.hidden = true;
  main.replaceChildren();
  say(item ? 'Edit login' : 'Add login', state.origin);
  function field(label, value, type = 'text') {
    const control = input(label, type);
    control.value = value || '';
    const wrapper = el('label', label);
    wrapper.append(control);
    main.append(wrapper);
    return control;
  }
  const name = field('Name', item?.name || new URL(state.origin).hostname);
  const username = field('Username', item?.username);
  const password = field(item ? 'Replacement password' : 'Password', '', 'password');
  if (item) main.append(el('small', 'Leave the password blank to keep the current one.'));
  const target = item ? { itemId: item.item_id, revision: item.revision } : {};
  main.append(
    button(
      'Save login',
      async () => {
        if (!name.value.trim()) return name.focus();
        if (!item && !password.value) return password.focus();
        const value = password.value;
        password.value = '';
        await act(
          item ? 'UPDATE' : 'SAVE',
          { ...target, login: { name: name.value, username: username.value, password: value } },
          item ? 'Updated' : 'Saved',
        );
      },
      'primary',
    ),
    button('Cancel', render),
  );
}
function loginDetails(item, select) {
  find.hidden = notice.hidden = true;
  main.replaceChildren();
  say(item.name, item.uri);
  main.append(
    el('b', item.username || 'No username'),
    button(
      'Fill without submitting',
      () => act('SIGN_IN', { ...select, submit: false }, 'Filled. Review before signing in.'),
      'primary',
    ),
    button('Edit login', () => editLogin(item), 'secondary'),
    button('Back', render),
  );
}
function row(item, model) {
  const wrap = el('div', null, 'row');
  const canFill = item.uri === state.origin && item.type === 'login' && state.approved;
  const select = { itemId: item.item_id, revision: item.revision };
  const go = button(
    '',
    async () => {
      if (item.type === 'card' && item.uri === state.origin && state.approved) {
        if (!state.origin.startsWith('https://') || !state.form?.fields.includes('number'))
          return note('Open a secure card form first.');
        main.replaceChildren(scene('locked'));
        nav.hidden = find.hidden = true;
        say(
          'Fill ' + item.name + '?',
          state.origin + ' will receive your card details. Check the amount before you pay.',
        );
        const proof = input('Your passphrase');
        if (!state.open) main.append(proof);
        main.append(
          button(
            'Fill the card',
            () => {
              const passphrase = proof.value;
              proof.value = '';
              return act('CARD', { ...select, passphrase }, 'Filled. Check the payment before you continue.');
            },
            'primary',
          ),
          button('Cancel', render),
        );
      } else if (canFill) {
        const result = await send('SIGN_IN', { ...select, submit: state.form?.canSubmit === true });
        note(result.submitted ? 'Sign-in sent.' : 'Filled. Check the form and sign in.');
      } else if (item.uri === state.origin && item.type === 'api_credential' && state.approved) {
        const { value } = await send('COPY', { ...select, field: 'token' });
        await navigator.clipboard.writeText(value);
        note('Copied key');
      } else if (item.uri && item.uri !== state.origin) await chrome.tabs.create({ url: item.uri });
      else if (!state.approved) choose('this-site');
      else
        note(
          item.type === 'passkey' ? 'Choose your passkey in the browser.' : 'Open ' + app + ' for this item.',
        );
    },
    'go',
  );
  go.append(
    el('b', item.username || item.name),
    el(
      'small',
      item.type === 'api_credential' && item.uri === state.origin
        ? 'Copy key'
        : item.type === 'passkey'
          ? 'Use your device passkey'
          : item.username
            ? item.name
            : item.type,
    ),
  );
  if (canFill && state.form?.canSubmit) {
    go.title = 'Sign in as ' + (item.username || item.name);
    go.setAttribute('aria-label', go.title);
    go.querySelector('small').textContent = 'Sign in · ' + item.name;
  }
  const tile = el('span', null, 'tile');
  tile.append(icon(item.type));
  go.prepend(tile);
  wrap.append(go);
  if (canFill) {
    for (const copy of model.copies) {
      if (copy === 'username' && !item.username) continue;
      const control = button('', async () => {
        const response = await send('COPY', { ...select, field: COPY_FIELD[copy] });
        await navigator.clipboard.writeText(response.value);
        note('Copied ' + copy);
      });
      control.title = 'Copy ' + copy;
      control.setAttribute('aria-label', control.title);
      control.append(icon(copy));
      wrap.append(control);
    }
  }
  if (canFill) {
    const details = button('', () => loginDetails(item, select), 'details');
    details.title = 'Login details';
    details.setAttribute('aria-label', 'Login details for ' + (item.username || item.name));
    details.append(icon('next'));
    wrap.append(details);
  }
  main.append(wrap);
  if (canFill && state.form?.hasPassword)
    main.append(button('Update ' + (item.username || item.name), () => act('UPDATE', select, 'Updated')));
}
async function enable() {
  const pattern = new URL(state.origin).protocol + '//' + new URL(state.origin).hostname + '/*';
  if (!(await chrome.permissions.request({ origins: [pattern] }))) return note('Site access was declined.');
  await act('ENABLE', {}, 'Joined');
}
function afterSave(action, passphrase = '') {
  return act(
    'AFTER_SAVE',
    { itemId: state.saved.item_id, action, passphrase },
    action === 'undo'
      ? 'Save undone. Moved to the bin.'
      : action === 'only_me'
        ? 'Kept for you only.'
        : 'Sharing choice saved.',
  );
}
function chooseSharing() {
  main.replaceChildren();
  notice.hidden = true;
  say('Who can use it?', state.saved.name + ' · ' + state.origin);
  main.append(button('Only me', () => afterSave('only_me')));
  say(
    'Let agents ask',
    'Choosing agents here does not give them the key. Review each request before allowing a job.',
  );
  const proof = input('Your passphrase');
  if (!state.open) main.append(proof);
  main.append(
    button(
      'Some agents',
      () => {
        const value = proof.value;
        proof.value = '';
        return afterSave('some_agents', value);
      },
      'primary',
    ),
    button('Back', render),
  );
}
function requestPrivate() {
  challenge = true;
  render();
}
async function fillShared(item) {
  const revisionAtClick = revision;
  const { session } = await send('SHARED', { action: 'fill', item_id: item.id });
  if (!session || revisionAtClick !== revision) return;
  main.replaceChildren();
  nav.hidden = find.hidden = true;
  say(item.name, 'Filled in a separate protected browser at ' + state.origin + '. Submit within two minutes or clear the form.');
  async function finish(action) {
    const { status } = await send('SHARED', { action, session });
    await refresh();
    note(action === 'clear' ? 'Form cleared' : status === 'protected_submit_dispatched'
      ? 'Submitted. The protected browser closed.' : 'Submission could not be confirmed.');
  }
  main.append(
    button('Submit and close', () => finish('submit'), 'primary'),
    button('Clear and close', () => finish('clear')),
    button('Back', refresh),
  );
}
function publicView() {
  if (activeTab === 'make') {
    const target = { origin: state.origin, tabId: state.tabId };
    return renderGenerator({ main, el, button, requestPrivate, note, icon, fillNew: async (password) => {
      if (!target.origin) throw new Error('Open a website first.');
      // Use the temporary activeTab grant from the toolbar gesture.
      // Never request permanent access to a whole host for one generated value.
      try {
        await fillNewPassword(chrome, target, password);
      } catch (error) {
        if (/cannot access|permission|cannot be scripted/i.test(error.message))
          return note('Open Pherkad from the Chrome toolbar on this tab, then choose Create.');
        throw error;
      }
      note('Filled. This password has not been saved.');
    } });
  }
  if (!state.origin || state.offline) {
    say(state.origin ? 'Vault unavailable' : 'Open a website first.',
      state.origin ? 'Check the local browser connection.' : 'Choose an http or https tab to fill a login.');
    main.append(button('Try again', refresh));
    return;
  }
  if (activeTab === 'this-site') {
    say(new URL(state.origin).host, 'Choose a login to fill or save on this site.');
    if (state.shared?.length) main.append(button('Browse shared logins', () => choose('everything')));
  } else {
    say('Shared with every agent', state.discovered
      ? (state.shared.length ? 'Available for protected use' : 'No items shared yet.')
      : 'Shared items are unavailable. Try refreshing the connection.');
    if (state.shared?.length) {
      find.hidden = false;
      find.placeholder = 'Search shared items';
      find.setAttribute('aria-label', find.placeholder);
      const matches = state.shared.filter(item => item.name.toLowerCase().includes(find.value.trim().toLowerCase()));
      if (!matches.length) main.append(el('p', 'No matching items.'));
      for (const item of matches) {
        main.append(el('h3', item.name));
        if (item.type === 'login' && state.origin.startsWith('https://')) {
          main.append(button('Fill in protected browser · ' + new URL(state.origin).host, () => fillShared(item)));
        } else main.append(el('small', item.type === 'login' ? 'Open the saved HTTPS site to fill.' : item.type));
      }
    }
  }
  main.append(button(activeTab === 'agents' ? 'Manage agent access' : 'Open private logins', requestPrivate, 'primary private-action'));
}
function render() {
  main.replaceChildren();
  main.className = '';
  nav.replaceChildren();
  nav.hidden = find.hidden = true;
  $('#lock').hidden = Boolean(state.join || state.offline || state.locked || !state.origin);
  main.scrollTop = 0;
  const restricted = state.join || state.locked || state.pair || state.offline || !state.origin;
  if (!restricted) challenge = false;
  const model = windowModel({ ...state, activeTab, query: find.value, canCopySecrets: !restricted });
  if (!ask && (!challenge || !restricted)) {
    nav.hidden = false;
    for (const tab of model.tabs.items) {
      const control = button(tab.label, () => choose(tab.id));
      control.prepend(icon(tab.id));
      control.setAttribute('aria-current', String(tab.active));
      if (tab.id === 'agents' && (state.asks?.length || state.access?.length)) {
        control.classList.add('activity');
        control.setAttribute(
          'aria-label',
          'Agents · ' + (state.asks?.length || 0) + ' waiting, ' + (state.access?.length || 0) + ' active',
        );
      }
      nav.append(control);
    }
    if (restricted) return publicView();
  }
  if (restricted) main.append(button('Back', () => { challenge = false; render(); }));
  if (state.pair) {
    main.append(scene('locked'));
    if (state.code) {
      say(
        'Join this browser',
        'Enter this number in Settings on your vault computer. It expires in five minutes.',
      );
      main.append(
        el('h2', state.code, 'pair-code'),
        button('I approved this number', () => act('CLAIM', {}, 'Joined'), 'primary'),
        button('Get another number', () => act('PAIR')),
      );
    } else {
      say('Join this browser?', 'Only join a browser you control. You’ll confirm a number in ' + app + '.');
      main.append(button('Get a number', () => act('PAIR'), 'primary'));
    }
    return;
  }
  if (state.join) {
    main.append(scene('locked'));
    say('Open private logins', 'Sign in to ' + app + ' on this computer.');
    const email = input('Email', 'email'),
      password = input('Password');
    main.append(
      email,
      password,
      button(
        'Sign in',
        () => {
          const data = { email: email.value, password: password.value };
          password.value = '';
          return act('LOGIN', data);
        },
        'primary',
      ),
    );
    return;
  }
  if (state.locked) {
    main.append(scene('locked'));
    say(
      'Locked.',
      state.open ? 'Open mode is on. Use invented logins only.' : 'Enter your passphrase to open the vault.',
    );
    const proof = input('Your passphrase');
    if (!state.open) main.append(proof);
    main.append(button('Everyone out', () => act('EXIT', {}, 'Access ended'), 'danger'));
    main.append(
      button(
        'Unlock',
        () => {
          const passphrase = proof.value;
          proof.value = '';
          return act('UNLOCK', { passphrase });
        },
        'primary',
      ),
    );
    return;
  }
  if (state.resemblance.lookalike) {
    main.append(scene('bar'));
    say(
      'Check this address.',
      state.origin + ' looks like ' + state.resemblance.resembles + '. Filling is off.',
    );
    const real = state.items.find((i) => i.uri && new URL(i.uri).hostname === state.resemblance.resembles);
    if (real) main.append(button('Open ' + real.uri, () => chrome.tabs.create({ url: real.uri }), 'primary'));
    return;
  }
  if (ask)
    return renderAsk(ask, state, {
      main,
      notice,
      el,
      banner,
      scene,
      say,
      input,
      button,
      act,
      openAsk,
      choose,
      app,
    });
  if (activeTab === 'agents')
    return renderAgents(state, { main, el, button, input, act, openAsk, leave, banner });
  if (activeTab !== 'everything' && !state.approved) {
    main.append(scene(''));
    say(
      'Use ' + app + ' here?',
      'Allow the star in sign-in fields on ' + state.origin + '. You choose what to fill or save.',
    );
    main.append(button('Turn on for this site', enable, 'primary'));
    return;
  }
  if (state.saved && (activeTab === 'this-site' || activeTab === 'make')) {
    const box = el('div', null, 'actions');
    box.append(
      el('b', state.saved.type === 'api_credential' ? 'Key kept for you only' : 'New login saved'),
      button('Undo', () => afterSave('undo')),
    );
    if (state.saved.type === 'api_credential') box.append(button('Choose now', chooseSharing));
    main.append(box);
  }
  if (activeTab === 'make') return renderGenerator({ main, el, button, act, choose, note, icon });
  find.hidden = false;
  const local = activeTab === 'this-site';
  find.placeholder = local ? 'Find a login' : 'Search all items';
  find.setAttribute('aria-label', find.placeholder);
  if (state.form?.failed) say('The site said no.', 'The filled fields were cleared. Try a different login.');
  const activity = local && agentActivity();
  if (panel && activity) main.append(activity);
  const heading = el('div', null, 'heading');
  if (local) heading.append(icon('shield'));
  heading.append(el('h3', local ? new URL(state.origin).host : 'All items'));
  if (local) {
    const save = state.form?.hasPassword
      ? button('Save new login', () => act('SAVE', {}, 'Saved'))
      : button('Add', () => editLogin());
    save.prepend(icon('plus'));
    heading.append(save);
  }
  main.append(heading);
  if (!model.rows.length)
    say(
      find.value ? 'No matches.' : 'Nothing saved here.',
      find.value ? 'Try another name.' : 'Type your login on the page, then choose Save before you sign in.',
    );
  const byId = new Map(state.items.map((item) => [item.item_id, item]));
  for (const modelRow of model.rows) row(byId.get(modelRow.itemId), modelRow);
  if (activeTab === 'this-site') {
    const actions = el('div', null, 'actions');
    actions.append(button('Not on this site', () => act('DISABLE')));
    if (!panel && activity) main.append(activity);
    main.append(actions);
  }
  if (state.open) main.append(el('small', 'Open mode · Invented logins only'));
}
async function refresh() {
  const current = ++revision;
  const snapshot = await send('STATE').catch(() => ({}));
  const previous = snapshot.origin
    ? (await chrome.storage.session.get(snapshot.origin))[snapshot.origin]
    : null;
  if (current !== revision) return;
  if (snapshot.tabId !== state.tabId || snapshot.origin !== state.origin) challenge = false;
  state = snapshot;
  activeTab = previous?.activeTab || 'this-site';
  find.value = previous?.query || '';
  ask = state.asks?.find((a) => a.id === previous?.ask);
  render();
}
$('.search').prepend(icon('search'));
$('#close').append(icon('close'));
$('#close').onclick = () => window.close();
$('#close').hidden = panel;
document.addEventListener('keydown', (e) => {
  if (e.key === '/' && !find.hidden && !e.target.matches('input,textarea')) {
    e.preventDefault();
    find.focus();
  }
});
$('#lock').append(icon('lock'));
$('#lock').onclick = () => run(() => act('LOCK'));
const dock = $('#dock');
dock.append(icon('dock'));
if (panel) {
  dock.title = 'Close side panel';
  dock.setAttribute('aria-label', dock.title);
}
dock.onclick = () =>
  run(async () => {
    if (!panel) await chrome.sidePanel.open({ tabId: state.tabId });
    close();
  });
find.oninput = () => {
  remember();
  render();
};
find.onkeydown = (e) => {
  if (e.key === 'Enter') main.querySelector('.go')?.click();
};
if (panel) {
  chrome.tabs.onActivated.addListener(refresh);
  chrome.tabs.onUpdated.addListener((_, change, tab) => {
    if (tab.active && change.status === 'complete') refresh();
  });
}
chrome.alarms.onAlarm.addListener(({ name }) => {
  if (name === 'session-end' || (panel && !document.querySelector('input:focus'))) refresh();
});
refresh();
