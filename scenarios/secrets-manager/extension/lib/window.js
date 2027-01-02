// Popup and panel share tab IDs so a saved browser session can move between
// them. Only display labels change when the navigation is renamed.
import { hostOf } from './lookalike.js';

export const TABS = [
  { id: 'this-site', label: 'This site' },
  { id: 'everything', label: 'Vault' },
  { id: 'make', label: 'Create' },
  { id: 'agents', label: 'Agents' },
];

// Which value each copy action asks the local program for. The username is
// already known from metadata; the password and the code are asked for, for this
// one page, and are never stored. Copy reuses the same "one value for one page"
// the local program already hands over for a sign-in; the extension puts it on
// the clipboard instead of the page.
export const COPY_FIELD = { username: 'username', password: 'password', code: 'totp' };

// The window is never blank: with no ask it shows find and the tabs; with an ask
// it shows only the ask.
const FIND_PLACEHOLDER = 'Find a login';

function siteNameOf(origin, host) {
  const host_name = host || hostOf(origin);
  return host_name || 'This site';
}

function copiesForItem(item, canCopySecrets) {
  const copies = ['username'];
  if (canCopySecrets) {
    copies.push('password');
    if (item?.hasCode) copies.push('code');
  }
  return copies;
}

export function rowFromItem(item, canCopySecrets = false) {
  return {
    itemId: item?.item_id || item?.id || '',
    name: item?.name || 'Login',
    username: item?.username || '',
    copies: copiesForItem(item, canCopySecrets),
    signIn: {
      itemId: item?.item_id || item?.id || '',
      grantId: item?.grant_id || '',
      revision: Number(item?.revision) || 0,
    },
  };
}

function matchesOrigin(item, origin) {
  try {
    return Boolean(hostOf(origin)) && new URL(item.uri || item.url).origin === new URL(origin).origin;
  } catch {
    return false;
  }
}

function matchesQuery(row, needle) {
  if (!needle) return true;
  return row.name.toLowerCase().includes(needle) || row.username.toLowerCase().includes(needle);
}

// input: { origin, items, agents, ask, activeTab, query, locked, keepOpen,
//          connected, approved, note, siteName }
//   ask: null, or { agent, places: [...] } — an ask takes over the window.
export function windowModel(input = {}) {
  const host = hostOf(input.origin);
  const header = {
    siteName: input.siteName || siteNameOf(input.origin, host),
    keepOpen: input.keepOpen === true,
    locked: input.locked === true,
    lockLabel: input.locked === true ? 'Locked' : 'Open',
  };

  if (input.ask) {
    // Only one thing to answer: find and the tabs step out of the way.
    return {
      header,
      ask: {
        agent: input.ask.agent || 'An agent',
        places: Array.isArray(input.ask.places) ? input.ask.places : [],
      },
      find: { visible: false, query: '', placeholder: FIND_PLACEHOLDER },
      tabs: { visible: false, active: '', items: TABS.map((tab) => ({ ...tab, active: false })) },
      rows: [],
      panel: null,
      note: input.note || null,
    };
  }

  const active = TABS.some((tab) => tab.id === input.activeTab) ? input.activeTab : 'this-site';
  const items = Array.isArray(input.items) ? input.items : [];
  const needle = String(input.query || '')
    .trim()
    .toLowerCase();

  let rows = [];
  let panel = null;
  if (active === 'make') {
    panel = {
      kind: 'make',
      canGenerate: !header.locked,
      reason: header.locked ? 'Unlock to make a password.' : '',
    };
  } else if (active === 'agents') {
    panel = { kind: 'agents', agents: Array.isArray(input.agents) ? input.agents : [] };
  } else if (header.locked) {
    panel = { kind: 'locked', message: 'Locked. Unlock to see your logins.' };
  } else {
    const scoped =
      active === 'everything' ? items : items.filter((item) => matchesOrigin(item, input.origin));
    rows = scoped
      .map((item) => rowFromItem(item, input.canCopySecrets === true))
      .filter((row) => matchesQuery(row, needle));
  }

  return {
    header,
    ask: null,
    find: { visible: true, query: String(input.query || ''), placeholder: FIND_PLACEHOLDER },
    tabs: { visible: true, active, items: TABS.map((tab) => ({ ...tab, active: tab.id === active })) },
    rows,
    panel,
    note: input.note || null,
  };
}
