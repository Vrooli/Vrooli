import { createInlinePopup } from './inline-popup.js';

// Managed sessions use the protected executor. Never forward their requests
// to the popup's owner session, native messaging port or clipboard.
export function registerExtensionActions(browser, vault) {
  const inline = createInlinePopup(browser, vault);
  const { runtime } = browser;
  const bridgeIds = runtime.getManifest().externally_connectable.ids;
  runtime.onMessageExternal.addListener((message, sender, reply) => {
    if (!bridgeIds.includes(sender.id) || sender.tab) return false;
    if (message?.type === 'vrooli.extension.describe') {
      reply({ id: runtime.id, version: runtime.getManifest().version });
      return false;
    }
    if (message?.type === 'vrooli.extension.inlinePopup') {
      inline(message).then(reply, () => reply({ ok: false }));
      return true;
    }
    if (message?.type !== 'vrooli.extension.openPopup') return false;
    openOnTarget(browser, message).then(
      () => reply({ ok: true }),
      () => reply({ ok: false, error: 'Could not open the vault popup.' }),
    );
    return true;
  });

  globalThis.vrooliExtensionAction = async ({ action, tabId }) => {
    if (action === 'discover') return { actions: ['prepare_credential_use'] };
    if (action !== 'prepare_credential_use') throw new Error('Unknown extension action.');
    if (!Number.isInteger(tabId) || tabId < 0) throw new Error('Choose a website tab.');
    const [tab] = await browser.tabs.query({ active: true, lastFocusedWindow: true });
    if (tab?.id !== tabId) throw new Error('The active tab changed.');
    if (!tab.url || tab.pendingUrl) throw new Error('Wait for the website to load.');
    const url = new URL(tab.url);
    if (!['http:', 'https:'].includes(url.protocol)) throw new Error('Open a website first.');
    return {
      origin: url.origin,
      operation: 'inject',
      next: 'For every-agent logins use GET /api/v1/shared/items and POST /api/v1/shared/browser with action fill, item_id and this origin. For an approved inject grant use secrets-manager browser open --help to start a protected session.',
    };
  };
}

// Older bridges send a host-only request. Never downgrade a partial or
// stale shared-tab request to the user's currently focused browser.
async function openOnTarget(browser, message) {
  if (!('tabId' in message) && !('windowId' in message)) return browser.action.openPopup();
  const { tabId, windowId } = message;
  if (![tabId, windowId].every((id) => Number.isInteger(id) && id >= 0))
    throw new Error('Missing shared tab.');
  const [tab] = await browser.tabs.query({ active: true, lastFocusedWindow: true });
  if (tab?.id !== tabId || tab.windowId !== windowId || tab.incognito || tab.pendingUrl ||
      !/^https?:\/\//.test(tab.url)) throw new Error('Shared tab changed.');
  await browser.action.openPopup({ windowId });
}
