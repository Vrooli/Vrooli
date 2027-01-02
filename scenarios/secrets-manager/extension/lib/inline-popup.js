import { fillNewPassword, generatePassword } from './generator.js';

// Only the trusted companion worker reaches this adapter. Keep the vault's
// item identifiers, revisions, usernames and credentials inside this worker.
export function createInlinePopup(browser, vault) {
  const sessions = new Map();
  return async ({ tabId, windowId, studioId, action }) => {
    if (![tabId, windowId].every(id => Number.isInteger(id) && id >= 0) ||
        typeof studioId !== 'string' || !studioId.trim()) throw new Error('Missing target.');
    const target = async () => {
      const tab = await browser.tabs.get(tabId);
      if (tab.id !== tabId || tab.windowId !== windowId || tab.pendingUrl || tab.incognito ||
          !/^https?:\/\//.test(tab.url)) throw new Error('Shared tab changed.');
      return tab;
    };
    const tab = await target();
    const origin = new URL(tab.url).origin;
    const result = (message, actions = []) => ({
      ok: true, popup_state: { title: browser.runtime.getManifest().name, message, actions },
    });
    const session = sessions.get(studioId);
    sessions.delete(studioId);
    if (action !== 'open') {
      const choice = session?.choices.get(action);
      if (!choice || session.until <= Date.now() || session.tabId !== tabId ||
          session.windowId !== windowId || session.origin !== origin) throw new Error('Session changed.');
      const documentId = session.documentId;
      if (choice.generate) {
        await fillNewPassword(browser, { origin, tabId, documentId }, generatePassword(), target);
        return result('Filled a new password. Save it before leaving the page.');
      }
      await vault.handle({ type: 'SIGN_IN', origin, tabId, documentId, ...choice, submit: false }, target);
      return result('Filled your login. Review the form before signing in.');
    }

    const choices = new Map();
    const actions = [];
    const add = (label, choice) => {
      const id = crypto.randomUUID();
      choices.set(id, choice);
      actions.push({ id, label });
    };
    const form = await vault.page(tab).catch(() => null);
    if (!form?.id) return result(origin + ' · Open the extension on this tab in Chrome and turn on the site to allow filling.', [{ id: 'open', label: 'Check site access again' }]);
    if (!form.hasPassword && form.fields.includes('new'))
      add('Generate and fill a new password', { generate: true });
    let status = 'Turn on this site in Chrome to use saved logins.';
    if ((await browser.storage.local.get(origin))[origin]) {
      const state = await vault.handle({ type: 'STATE' }, target);
      if (state.resemblance.lookalike) return result('Check the site address before continuing.');
      if (state.offline) status = 'The local vault is offline.';
      else if (state.join || state.private || state.locked || state.pair) status = 'Open private logins in Chrome and unlock your vault.';
      else if (!state.approved || state.form?.id !== form.id) throw new Error('Site changed.');
      else if (!form.fields.some(field => ['username', 'password', 'totp'].includes(field)))
        status = 'No sign-in fields found.';
      else {
        const matches = state.items.filter(item => item.type === 'login' && item.uri === origin);
        status = matches.length ? 'Choose a login to fill without submitting.' : 'No saved logins for this site.';
        for (const item of matches.slice(0, 32 - actions.length)) {
          add('Fill ' + Array.from(item.name || 'Login').slice(0, 60).join(''),
            { itemId: item.item_id, revision: item.revision });
        }
      }
    }
    if (sessions.size >= 32) sessions.delete(sessions.keys().next().value);
    sessions.set(studioId, { tabId, windowId, origin, documentId: form.id, choices, until: Date.now() + 90000 });
    return result(origin + ' · ' + status, actions);
  };
}
