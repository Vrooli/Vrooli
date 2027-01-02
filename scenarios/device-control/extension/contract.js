// Shared extension contract. Keep this in one place so the handshake, host
// registration and local probes cannot drift from each other.
const BRIDGE_PROTOCOL_VERSIONS = ['1'];
const BRIDGE_CAPABILITIES = [
  'agent-tab', 'close-tabs', 'host-inventory', 'host-poll', 'inline-popup', 'open-extension', 'open-shared-extension', 'permission-inventory', 'recording', 'reload-studio',
  'selected-tab-control', 'selected-tab-observations', 'workspace-registration',
];

function bridgeStatusContract() {
  return {
    version: 1,
    extensionVersion: chrome.runtime.getManifest().version,
    protocolVersions: BRIDGE_PROTOCOL_VERSIONS.slice(),
    capabilities: BRIDGE_CAPABILITIES.slice(),
  };
}

function bridgeHostContract() {
  return {
    extension_version: chrome.runtime.getManifest().version,
    protocol_versions: BRIDGE_PROTOCOL_VERSIONS.slice(),
    capabilities: BRIDGE_CAPABILITIES.slice(),
  };
}

// Action popups belong to a desktop window. Only a live owner-selected
// lease can authorize switching tabs. Never guess from title or URL.
async function openExtensionPopup(id, studioId) {
  const own = id && id === chrome.runtime.id;
  if (!own && !companionIDs.has(id)) return 'popup_unavailable';
  let target;
  if (studioId) {
    const lease = active;
    const valid = () => leaseIsLive(lease) && lease.sessionId === studioId && (lease.studioID === studioId || lease.agentTab || lease.sharedAgent);
    if (!valid()) return 'popup_target_changed';
    const tab = await sharedTab(lease);
    if (!valid() || !tab || tab.incognito || !(tab.windowId >= 0)) return 'popup_target_changed';
    if (!tab.active) await chrome.tabs.update(tab.id, { active: true });
    if (!valid()) return 'popup_target_changed';
    await chrome.windows.update(tab.windowId, { focused: true });
    const [selected] = await chrome.tabs.query({ active: true, lastFocusedWindow: true });
    if (!valid() || selected?.id !== tab.id || selected.windowId !== tab.windowId ||
        selected.pendingUrl || selected.incognito || selected.url !== tab.url) return 'popup_target_changed';
    target = { windowId: tab.windowId, tabId: tab.id };
  }
  if (own) {
    await chrome.action.openPopup(target ? { windowId: target.windowId } : {});
    return;
  }
  const reply = await chrome.runtime.sendMessage(id, { type: 'vrooli.extension.openPopup', ...target });
  if (reply?.ok !== true) return 'popup_unavailable';
}

// A successful poll proves the bridge is running. Only a complete Chrome
// inventory can establish absence. Never request permissions from a poll.
async function bridgeHostInventory() {
  const self = { id: chrome.runtime.id, version: chrome.runtime.getManifest().version, enabled: true };
  // An allowlisted companion can prove presence without granting access to
  // unrelated extensions. Silence cannot establish that it is uninstalled.
  const partial = async () => {
    const inventory = [self];
    await Promise.all(Array.from(companionIDs, async id => {
      let timer;
      try {
        const reply = await Promise.race([
          chrome.runtime.sendMessage(id, { type: 'vrooli.extension.describe' }),
          new Promise(resolve => { timer = setTimeout(resolve, 1500); }),
        ]);
        if (reply?.id === id && typeof reply.version === 'string' && /^\d{1,5}(?:\.\d{1,5}){0,3}$/.test(reply.version))
          inventory.push({ id, version: reply.version, enabled: true });
      } catch { /* Missing or older companion. */ }
      finally { if (timer) clearTimeout(timer); }
    }));
    return { inventory_status: 'partial', extension_inventory: inventory };
  };
  try {
    if (!await chrome.permissions.contains({ permissions: ['management'] })) return partial();
    const list = await chrome.management.getAll();
    if (!list.some(item => item.id === self.id && item.enabled && item.version === self.version)) return partial();
    const inventory = [self];
    for (const { id, version, enabled } of list) {
      if (companionIDs.has(id)) inventory.push({ id, version, enabled });
    }
    return { inventory_status: 'complete', extension_inventory: inventory };
  } catch {
    return partial();
  }
}

// Issue one-use handles for the actions actually shown. Never let a caller
// supply a companion operation directly or replay it after navigation.
async function inlinePopup({ extension_id: id, studio_id: studioId, popup_command }, host) {
  const changed = { reason: 'popup_target_changed' };
  const unavailable = { reason: 'popup_unavailable' };
  const own = id && id === chrome.runtime.id;
  if (!own && !companionIDs.has(id)) return unavailable;
  const lease = active;
  if (!studioId || !leaseIsLive(lease) || lease.sessionId !== studioId ||
      !(lease.studioID === studioId || lease.agentTab || lease.sharedAgent) ||
      (lease.host && lease.host.token !== host.token)) return changed;

  const epoch = lease.epoch;
  const tab = await sharedTab(lease);
  const valid = () => leaseIsLive(lease) && lease.epoch === epoch &&
    lease.tabId === tab.id && lease.currentURL === tab.url;
  if (!tab || tab.incognito || tab.pendingUrl || !(tab.windowId >= 0) ||
      credentialAddress(tab.url) || !valid()) return changed;
  const previous = lease.inlinePopup;
  let action = popup_command?.action;
  if (action !== 'open') {
    if (previous?.id !== id || previous.epoch !== epoch || previous.windowId !== tab.windowId ||
        previous.tabId !== tab.id || previous.url !== tab.url) return changed;
    action = previous.handles.get(action);
    if (!action) return changed;
  }
  lease.inlinePopup = null;
  let state;
  if (own) {
    if (action !== 'open') await chrome.storage.local.set({ showPointer: action === 'show' });
    const { showPointer } = await popupPreferences();
    state = {
      title: chrome.runtime.getManifest().name,
      message: showPointer ? 'Web Console shows agent actions.' : 'Agent actions are hidden in Web Console.',
      actions: [showPointer ? { id: 'hide', label: 'Hide agent actions' } : { id: 'show', label: 'Show agent actions' }],
    };
  } else {
    const reply = await chrome.runtime.sendMessage(id, {
      type: 'vrooli.extension.inlinePopup', tabId: tab.id, windowId: tab.windowId, studioId, action,
    });
    if (reply?.ok !== true) return unavailable;
    state = reply.popup_state;
  }
  if (!valid()) return changed;
  const fits = (value, limit) => typeof value === 'string' && new TextEncoder().encode(value).length <= limit;
  if (!fits(state?.title, 256) || !fits(state.message, 1024) ||
      !Array.isArray(state.actions) || state.actions.length > 32) return unavailable;
  const handles = new Map();
  const actions = [];
  for (const item of state.actions) {
    if (typeof item?.id !== 'string' || !/^[A-Za-z0-9_-]{1,128}$/.test(item.id) ||
        !fits(item.label, 256)) return unavailable;
    const handle = crypto.randomUUID();
    handles.set(handle, item.id);
    actions.push({ id: handle, label: item.label });
  }
  lease.inlinePopup = { id, epoch, windowId: tab.windowId, tabId: tab.id, url: tab.url, handles };
  return { popup_state: { title: state.title, message: state.message, actions } };
}
