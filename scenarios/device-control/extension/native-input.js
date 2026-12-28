// The page receives the target and viewport only. Text travels directly from
// this worker to Chrome. Neither a selector nor an event can supply a CDP verb.
const allowedKeys = new Map([
  ['Backspace', 8], ['Tab', 9], ['Enter', 13], ['Escape', 27],
  ['ArrowLeft', 37], ['ArrowUp', 38], ['ArrowRight', 39], ['ArrowDown', 40],
  ['BrowserBack', 0], ['Space', 32],
]);

// The viewer draws over its own frame. No cursor, script, style or timer is
// injected into the site for presentation, even for a hidden Chrome tab.
function contact(kind, result) {
  const x = Math.floor(result.x), y = Math.floor(result.y);
  const { width, height } = result;
  if (![x, y, width, height].every(Number.isInteger) || x < 0 || y < 0 ||
      x >= width || y >= height || width > 65536 || height > 65536) return { kind };
  return { kind, at: { x, y }, size: { width, height } };
}

function controlAllowed(lease) {
  return leaseIsLive(lease) && lease.socket?.readyState === WebSocket.OPEN &&
    lease.profile.control === true && lease.profile.effect !== 'observe' && lease.role !== 'observe';
}

const targetActions = new Set(['click', 'type', 'focus', 'hover']);

// Human input is addressed to the displayed document. Agent keyboard and
// scroll commands can also address the focused page without a preview.
function requiresPreview(action) {
  return !targetActions.has(action.type) &&
    (!['press_key', 'insert_text', 'scroll'].includes(action.type) ||
      Boolean(action.url || action.viewport_width || action.viewport_height));
}

function validateInput(action, frame) {
  const { type, selector, value, x = 0, y = 0, delta_x: dx = 0, delta_y: dy = 0 } = action;
  if (action.ref !== undefined) {
    if (!targetActions.has(type) || selector !== undefined || typeof action.ref !== 'string' ||
        !/^e[0-9]{1,90}$/.test(action.ref)) return 'reference_invalid';
  } else if (targetActions.has(type)) {
    if (typeof selector !== 'string' || !selector || selector.length > 2048 ||
        selector.trim().startsWith('@bas-')) return 'selector_invalid';
  } else if (requiresPreview(action)) {
    if (!frame || action.url !== frame.url || action.viewport_width !== frame.width ||
        action.viewport_height !== frame.height || !Number.isInteger(x) || !Number.isInteger(y) ||
        x < 0 || y < 0 || x >= frame.width || y >= frame.height) return 'invalid_preview_input';
  }
  if (type === 'scroll' && (![x, y, dx, dy].every(n => Number.isInteger(n) && Math.abs(n) <= 10000) ||
      x < 0 || y < 0 || (!dx && !dy))) return 'scroll_invalid';
  if (type === 'pointer_drag' && (!frame || !Number.isInteger(action.x2) || !Number.isInteger(action.y2) ||
      action.x2 < 0 || action.x2 >= frame.width || action.y2 < 0 || action.y2 >= frame.height ||
      (x === action.x2 && y === action.y2))) return 'invalid_preview_input';
  if (action.click_count !== undefined && (type !== 'pointer_click' || ![1, 2, 3].includes(action.click_count)))
    return 'invalid_preview_input';
  if (type === 'press_key' && !allowedKeys.has(value)) return 'invalid_preview_input';
  if (type === 'type' || type === 'insert_text') {
    if (type === 'type' && action.clear_first === true && (value === '' || value === undefined)) return;
    if (typeof value !== 'string' || !value || value.length > 4096 || new TextEncoder().encode(value).length > 4096) return 'invalid_preview_input';
  }
}

// No clicks, keystrokes or text are replayed after a timeout. A dispatch that
// times out has an unknown effect. End the lease instead of guessing.
async function nativeInput(lease, tab, action, present) {
  const { type, x = 0, y = 0 } = action;
  const { ref } = action;
  const selector = targetActions.has(type) ? action.selector : undefined;
  const frame = requiresPreview(action) ? lease.previewFrame : undefined;
  const invalid = validateInput(action, frame);
  if (invalid) return invalid;
  const socket = lease.socket;
  const epoch = lease.epoch;
  const snapshot = ref ? lease.controls : undefined;
  const fresh = () => snapshot && lease.controls === snapshot && snapshot.epoch === epoch &&
    snapshot.url === tab.url && snapshot.refs.has(ref) && Date.now() < snapshot.expires;
  if (ref && !fresh()) return 'reference_stale';
  const current = () => (!ref || fresh()) && controlAllowed(lease) && lease.socket === socket && lease.epoch === epoch &&
    (!frame || (frame === lease.previewFrame && tab.url === frame.url));
  if (!current()) return 'control_disabled';
  const target = await tabDeadline(attachDebugger(lease), 2500);
  if (!target || !current()) return 'input_unavailable';
  const documentId = snapshot?.documentId || frame?.documentId;
  const document = { tabId: tab.id, ...(documentId && { documentIds: [documentId] }) };
  const inspect = confirm => tabDeadline(chrome.scripting.executeScript({
    target: document, func: inspectInput,
    args: [{ type, selector, ref, x, y, x2: action.x2, y2: action.y2, url: tab.url, frame, policy: fieldPolicyFor(lease), confirm, clearFirst: action.clear_first !== false }],
  }), 2500);
  if (ref) {
    // A human may have begun entering a password or an account secret since
    // the observation. Use the same guard as protected screenshots and text.
    const [check] = await tabDeadline(chrome.scripting.executeScript({
      target: document, func: inspectPage, args: [tab.url, fieldPolicyFor(lease)],
    }), 2500);
    if (!current() || check?.frameId !== 0 || check.documentId !== documentId ||
        !check.result || check.result.private) return 'private_content';
  }
  const [probe] = await inspect(false);
  const result = probe?.result;
  if (!current() || !result || !probe.documentId || (documentId && documentId !== probe.documentId)) return 'input_unavailable';
  if (result.destination && !allowedDestination(lease, result.destination)) return 'url_scope';
  if (type === 'focus') {
    if (!result.focused) return 'input_unavailable';
    present?.(contact('focus', result));
    return null;
  }
  // A focus change can synchronously replace a field or schedule navigation.
  // Recheck the worker's authority and the exact node before sending input.
  const unchanged = async () => {
    const activeTab = await sharedTab(lease);
    if (!current() || !activeTab || activeTab.url !== tab.url) return false;
    const [verified] = await inspect(true);
    const match = verified?.result;
    return current() && verified?.frameId === 0 && verified.documentId === probe.documentId && match &&
      match.editable === result.editable && match.x === result.x && match.y === result.y &&
      match.destination === result.destination;
  };
  const move = type === 'hover' || type === 'pointer_move';
  if (type === 'pointer_drag' && (result.hidden || !result.path?.length)) return 'input_unavailable';
  if (ref && !await unchanged()) return 'reference_stale';
  const dispatch = async (method, params) => {
    if (!current()) throw new Error('Control ended.');
    // A heavy page can take seconds to acknowledge a wheel/dispatch. Keep the
    // budget generous so an ordinary scroll is not mistaken for a lost lease.
    await tabDeadline(chrome.debugger.sendCommand(target, method, params), 6000);
  };
  const clear = type === 'type' && action.clear_first === true && !action.value;
  if (clear && !result.editable) return 'input_unavailable';
  if (type === 'press_key' && action.value === 'BrowserBack') {
    await tabDeadline(chrome.tabs.goBack(tab.id), 6000);
  } else if ((type === 'type' && !clear) || type === 'insert_text') {
    if (!result.editable) return 'input_unavailable';
    await dispatch('Input.insertText', { text: action.value });
  } else if (type === 'press_key' || clear) {
    const key = clear ? 'Backspace' : action.value;
    const event = key === 'Space' ? { key: ' ', code: 'Space', windowsVirtualKeyCode: 32 } : { key, code: key, windowsVirtualKeyCode: allowedKeys.get(key) };
    const down = key === 'Enter' ? { type: 'keyDown', text: '\r' } : { type: 'rawKeyDown' };
    await dispatch('Input.dispatchKeyEvent', { ...event, ...down });
    await dispatch('Input.dispatchKeyEvent', { ...event, type: 'keyUp' });
  } else {
    if (!Number.isFinite(result.x) || !Number.isFinite(result.y)) return 'input_unavailable';
    const point = { x: result.x, y: result.y };
    // Chrome acknowledges mouse and wheel input only for a focused page. Toggle
    // the override around the gesture; the transition forces the dispatch to be
    // acked. A failed toggle is best effort and never ends the share.
    const focusable = lease.background;
    const attachment = lease.debuggerReady;
    if (focusable) await setFocusEmulation(target, true, 1500);
    try {
      if (move) {
        await dispatch('Input.dispatchMouseEvent', { type: 'mouseMoved', ...point, button: 'none', buttons: 0 });
      } else if (type === 'scroll') {
        await dispatch('Input.dispatchMouseEvent', { type: 'mouseWheel', ...point, deltaX: action.delta_x ?? 0, deltaY: action.delta_y ?? 0 });
      } else {
        const context = type === 'pointer_context';
        const button = context ? 'right' : 'left';
        const buttons = context ? 2 : 1;
        const clickCount = action.click_count ?? 1;
        let at = point;
        await dispatch('Input.dispatchMouseEvent', { ...point, button, clickCount, type: 'mousePressed', buttons });
        if (type === 'pointer_drag') {
          for (const next of result.path) {
            await dispatch('Input.dispatchMouseEvent', { ...next, button, type: 'mouseMoved', buttons });
            at = next;
          }
        }
        // Release only our own attachment. Never send a retry to another
        // document or a replacement connection after revocation.
        if (lease.debuggerReady === attachment && current()) {
          await dispatch('Input.dispatchMouseEvent', { ...at, button, clickCount, type: 'mouseReleased', buttons: 0 });
          // A successful release may itself navigate and retire the document.
          // Retain its coordinates only for the same live spectator channel.
          if (type === 'click' && controlAllowed(lease) && lease.socket === socket) present?.(contact('click', result));
        } else {
          throw new Error('Control ended.');
        }
      }
    } finally {
      if (focusable && lease.debuggerReady === attachment) await setFocusEmulation(target, false, 1000);
    }
  }
  if (present && current()) {
    // Enter text once. Splitting a field value to animate it would produce
    // additional input events on the site and expose the typing length.
    if (type === 'type') present({ kind: 'typing' });

    if (type === 'hover') present(contact('move', result));
    if (type === 'scroll') present(contact('scroll', result));
  }
  return null;
}
