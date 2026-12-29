async function handleCommand(command, lease) {
  if (active !== lease) return;
  if (!leaseIsLive(lease)) return revokeLease(lease);
  if (typeof command?.type !== 'string') return send({ type: 'error', error: 'invalid_json' });
  if (command.type === 'lease_accepted' || command.type === 'lease_denied') return;
  if (command.type === 'handoff') {
    lease.previewFrame = lease.controls = null;
    return send({ type: 'handoff_complete', request_id: command.request_id, role: lease.role });
  }
  if (command.type === 'scope_check') {
    const tab = await commandTab(lease, command.request_id);
    if (!tab) return;
    return send({ type: 'scope_checked', request_id: command.request_id, url: tab.url });
  }
  if (command.type === 'extension_inventory') return reportExtensionInventory(command.request_id, lease);
  if (command.type === 'observation_start') return startObservationStream(command, lease);
  if (command.type === 'observation_stop') return stopObservationStream(command, lease);
  if (command.type === 'preview') return preview(command.request_id, lease);
  if (command.type === 'accessibility_tree') return observeControls(command.request_id, lease);
  if (command.type === 'observe_article' && typeof command.article_url === 'string' && command.article_url) return observe(command.request_id, lease, command.article_url);
  if (command.type === 'observe') return observe(command.request_id, lease);
  if (command.type === 'act') return act(command, lease);
  send({ type: 'error', request_id: command.request_id, error: 'unsupported_operation' });
}

async function reportExtensionInventory(requestId, lease = active) {
  if (!leaseIsLive(lease)) return revokeLease(lease);
  const extensionIDs = lease.profile.extension_ids || [];
  if (!lease.profile.extension_access || extensionIDs.length === 0) {
    return send({ type: 'denied', request_id: requestId, reason: 'extension_inventory_not_allowed' });
  }
  if (!await commandTab(lease, requestId)) return;
  let inventory;
  try {
    inventory = await chrome.management.getAll();
  } catch (error) {
    return send({ type: 'error', request_id: requestId, error: safeError(error) });
  }
  if (!leaseIsLive(lease)) return revokeLease(lease);
  if (!await commandTab(lease, requestId)) return;
  const allowedExtensionIDs = new Set(extensionIDs);
  const extensions = inventory.filter(item => item.id !== chrome.runtime.id && item.type === 'extension' && allowedExtensionIDs.has(item.id)).map(item => ({
    id: item.id,
    name: item.name,
    version: item.version || '',
    enabled: item.enabled,
    permissions: item.enabled ? (item.permissions || []) : [],
    hostPermissions: item.enabled ? (item.hostPermissions || []) : [],
    permission_evidence: {
      status: item.enabled ? 'effective' : 'unavailable',
      source: 'chrome.management.getAll',
      scope: item.enabled ? 'grant_set_only' : 'unavailable',
      per_tab_site_access: 'not_measured',
    },
  }));
  if (!leaseIsLive(lease)) return revokeLease(lease);
  return send({ type: 'extension_inventory', request_id: requestId, observed_at: new Date().toISOString(), extensions });
}

async function act(command, lease = active) {
  if (active !== lease) return;
  if (!leaseIsLive(lease)) return revokeLease(lease);
  if (!controlAllowed(lease)) return send({ type: 'denied', request_id: command.request_id, reason: 'control_disabled' });
  const epoch = lease.epoch;
  const tab = await commandTab(lease, command.request_id);
  if (!tab) return;
  if (!controlAllowed(lease) || epoch !== lease.epoch) {
    return send({ type: 'denied', request_id: command.request_id, reason: 'control_disabled' });
  }
  const action = command.action;
  const kind = action?.type;
  // Only a verified agent command with a live spectator requests feedback.
  // A human preview action never sets this flag.
  let activity;
  const present = command.present === true && lease.showPointer
    ? event => { activity = event; }
    : undefined;
  if (kind === 'history' || kind === 'navigation-history') {
    const deny = () => send({ type: 'denied', request_id: command.request_id, reason: 'navigation_unavailable' });
    // Operator actions may bind a preview. Studio navigation uses the live
    // tab directly, so it also works between frames and across allowed origins.
    if (action.url && action.url !== tab.url) return deny();
    if ((action.viewport_width || action.viewport_height) &&
        (!lease.previewFrame || validateInput(action, lease.previewFrame))) return deny();
    try {
      const target = await attachDebugger(lease);
      if (!target || target.tabId !== tab.id) return deny();
      const dispatch = (method, params = {}) => tabDeadline(chrome.debugger.sendCommand(target, method, params), 6000);
      const { currentIndex, entries } = await dispatch('Page.getNavigationHistory');
      const current = entries[currentIndex];
      if (current?.url !== tab.url || !leaseIsLive(lease) || !controlAllowed(lease) ||
          epoch !== lease.epoch || lease.tabId !== tab.id) return deny();
      // Never expose a blocked URL or let Back silently skip a scope boundary.
      const visible = item => item && allowedDestination(lease, item.url) && !credentialAddress(item.url);
      if (!visible(current)) return deny();
      let first = currentIndex, last = currentIndex;
      while (currentIndex - first < 50 && visible(entries[first - 1])) first--;
      while (last - currentIndex < 50 && visible(entries[last + 1])) last++;
      const id = item => [tab.id, current.id, item.id].join('/');
      if (kind === 'navigation-history') {
        const history = {
          currentIndex: currentIndex - first,
          entries: entries.slice(first, last + 1).map(item => ({
            id: id(item), title: (item.title || '').slice(0, 512), url: item.url,
          })),
        };
        return send({ type: 'action_complete', request_id: command.request_id, history });
      }
      if (action.value === 'reload') {
        await dispatch('Page.reload');
      } else {
        const index = action.value === 'go-back' ? currentIndex - 1 :
          action.value === 'go-forward' ? currentIndex + 1 :
          action.value === 'traverse' ? entries.findIndex(item => id(item) === action.entryId) : -1;
        if (index < first || index > last || index === currentIndex) return deny();
        await dispatch('Page.navigateToHistoryEntry', { entryId: entries[index].id });
      }
      lease.previewFrame = lease.controls = null;
    } catch {
      if (leaseIsLive(lease)) return deny();
      return;
    }
  } else if (kind === 'navigate') {
    if (!controlAllowed(lease) || !allowedDestination(lease, command.action.url)) return send({ type: 'denied', request_id: command.request_id, reason: 'url_scope' });
    if (!leaseIsLive(lease)) return revokeLease(lease);
    lease.previewFrame = lease.controls = null;
    try {
      await chrome.tabs.update(lease.tabId, { url: command.action.url });
      if (lease.agentTab || !credentialAddress(command.action.url)) present?.({ kind: 'navigate' });
    } catch {
      if (leaseIsLive(lease)) send({ type: 'denied', request_id: command.request_id, reason: 'navigation_unavailable' });
      return;
    }
  } else if (['click', 'type', 'hover', 'focus', 'pointer_click', 'pointer_context', 'pointer_move', 'pointer_drag', 'insert_text', 'press_key', 'scroll'].includes(kind)) {
    let reason;
    try {
      reason = await nativeInput(lease, tab, action, present);
    } catch (error) {
      if (error instanceof TabDeadlineError) return revokeLease(lease);
      reason = 'input_unavailable';
    }
    if (!leaseIsLive(lease)) return;
    if (reason) return send({ type: 'denied', request_id: command.request_id, reason });
  } else return send({ type: 'denied', request_id: command.request_id, reason: 'unsupported_action' });
  if (!leaseIsLive(lease)) return;
  send({ type: 'action_complete', request_id: command.request_id,
    ...(activity && lease.showPointer && controlAllowed(lease) && { activity }) });
}
