// Local recording never shares a lease with the remote bridge. Only a
// deliberate popup gesture may inject this script into the foreground tab.
const draftKey = 'localRecording';
const draftAlarm = 'local-recording-expiry';
const draftDuration = 5 * 60 * 1000;
const draftRetention = 15 * 60 * 1000;
const maxSteps = 250;
const recordingTags = ('a button input select option textarea label output summary details fieldset form dialog ' +
  'div span ul ol li article main section header footer nav aside table tr td th tbody thead p body ' +
  'canvas img video audio svg path rect circle figure h1 h2 h3 h4 h5 h6 b i strong em small time').split(' ');
const structuralPart = /^([a-z][a-z0-9]*):(?:only-of-type|nth-of-type\([1-9]\d{0,3}\):nth-last-of-type\([1-9]\d{0,3}\))$/;
let draftQueue = Promise.resolve();
let startingRecording = false;

function queueDraft(fn) {
  const result = draftQueue.then(fn);
  draftQueue = result.catch(() => {});
  return result;
}

// This function is serialized by Chrome into an isolated, top-frame world.
// No DOM text, attribute strings, addresses, key characters or field values
// are passed back. A selector describes positions in the document only.
function listenForSteps(id, deadline, policy, address, tags) {
  if (window !== window.top || location.href !== address) return false;
  globalThis.__vrooliRecording?.stop();
  const controller = new AbortController();
  const options = { capture: true, passive: true, signal: controller.signal };
  let lastField, scrollTimer, expiryTimer, scroll;
  function stop() {
    controller.abort();
    clearTimeout(scrollTimer);
    clearTimeout(expiryTimer);
    delete globalThis.__vrooliRecording;
  }
  globalThis.__vrooliRecording = { id, stop };
  function finish() {
    stop();
    void chrome.runtime.sendMessage({ type: 'RECORDING_END', id }).catch(() => {});
  }
  function send(step) {
    if (controller.signal.aborted) return;
    if (Date.now() >= deadline || location.href !== address) return finish();
    void chrome.runtime.sendMessage({
      type: 'RECORDING_STEP', id, step: { ...step, width: innerWidth, height: innerHeight },
    }).then(reply => { if (!reply?.ok) stop(); }, stop);
  }
  const sensitive = policy.markers + ',' + policy.selectors;
  const pattern = new RegExp(policy.label, 'i');
  function safe(node) {
    if (!(node instanceof Element) || node.getRootNode() !== document) return false;
    if (node.localName.includes('-') && !node.shadowRoot) return false;
    if (node.closest(sensitive + ',iframe,frame,object,embed,[contenteditable],input[type="hidden" i]') ||
        node.form?.querySelector(sensitive)) return false;
    const control = node.closest('label')?.control;
    for (const field of control && control !== node ? [node, control] : [node]) {
      const masked = getComputedStyle(field).webkitTextSecurity;
      if (field.matches(sensitive) || (masked && masked !== 'none')) return false;
      if (policy.attributes.some(attr => pattern.test(field.getAttribute(attr) || '')) ||
          Array.from(field.labels || []).some(label => pattern.test(label.textContent)) ||
          field.getAttribute('aria-labelledby')?.split(/\s+/).some(id => pattern.test(document.getElementById(id)?.textContent || ''))) return false;
    }
    return true;
  }
  function selector(element) {
    let path = '', node = element;
    for (let depth = 0; node && depth < 8; depth++, node = node.parentElement) {
      const tag = node.localName;
      if (!tags.includes(tag)) return;
      // Count from both ends so a sibling insertion invalidates this step
      // instead of selecting whatever moved into its former position.
      let first = 1, last = 1;
      for (let sib = node.previousElementSibling; sib; sib = sib.previousElementSibling) {
        if (sib.localName === tag && ++first > 9999) return;
      }
      for (let sib = node.nextElementSibling; sib; sib = sib.nextElementSibling) {
        if (sib.localName === tag && ++last > 9999) return;
      }
      const rank = first === 1 && last === 1 ? ':only-of-type'
        : ':nth-of-type(' + first + '):nth-last-of-type(' + last + ')';
      path = tag + rank + (path ? ' > ' + path : '');
      if (path.length > 384) return;
      const matches = document.querySelectorAll(path);
      if (matches.length === 1 && matches[0] === element) return path;
    }
  }
  function flushScroll() {
    clearTimeout(scrollTimer);
    if (scroll && (scroll.delta_x || scroll.delta_y)) send(scroll);
    scroll = undefined;
  }
  function handle(event) {
    if (!event.isTrusted || controller.signal.aborted) return;
    const target = event.composedPath()[0];
    if (!safe(target)) return finish();
    if (event.type === 'focusin' || event.type === 'pointerdown') return;
    if (event.type !== 'wheel') flushScroll();
    if (event.type === 'input') {
      if (lastField === target) return;
      lastField = target;
      send({ action: 'type', selector: selector(target), redacted: true });
      return;
    }
    if (event.type === 'keydown') {
      if (event.repeat || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey ||
          !['Enter','Tab','Escape','ArrowUp','ArrowDown','ArrowLeft','ArrowRight'].includes(event.key)) return;
      lastField = null;
      send({ action: 'key', key: event.key });
      return;
    }
    lastField = null;
    if (event.type === 'wheel') {
      if (event.ctrlKey || event.metaKey) return;
      const unit = event.deltaMode === 2 ? innerHeight : event.deltaMode === 1 ? 16 : 1;
      scroll ??= { action: 'scroll', delta_x: 0, delta_y: 0 };
      scroll.delta_x += Math.round(event.deltaX * unit);
      scroll.delta_y += Math.round(event.deltaY * unit);
      clearTimeout(scrollTimer);
      scrollTimer = setTimeout(flushScroll, 150);
      return;
    }
    // A keyboard activation already has a key step. Avoid a duplicate click.
    if (event.detail === 0 || event.button !== 0) return;
    const element = target.closest('a,button,input,textarea,select,[role="button"]') || target;
    if (!safe(element)) return finish();
    send({ action: 'click', selector: selector(element), x: Math.round(event.clientX), y: Math.round(event.clientY) });
  }
  for (const name of ['pointerdown', 'focusin', 'click', 'input', 'keydown', 'wheel']) {
    document.addEventListener(name, handle, options);
  }
  window.addEventListener('pagehide', finish, options);
  expiryTimer = setTimeout(finish, Math.max(0, deadline - Date.now()));
  return true;
}

function sanitizeStep(step) {
  const size = n => Number.isInteger(n) && n > 0 && n <= 32768;
  if (!step || !size(step.width) || !size(step.height)) return;
  const { action, width, height, x, y, delta_x, delta_y, selector, key } = step;
  const safe = { action, width, height };
  if (action === 'type' || action === 'click') {
    if (typeof selector !== 'string' || selector.length > 384) return;
    const parts = selector.split(' > ');
    if (parts.length > 8 || !parts.every(part => recordingTags.includes(structuralPart.exec(part)?.[1]))) return;
    if (action === 'type') return { ...safe, selector, redacted: true };
    if (Number.isInteger(x) && Number.isInteger(y) && x >= 0 && y >= 0 && x < width && y < height) {
      return { ...safe, selector, x, y };
    }
  }
  if (action === 'key' && allowedKeys.has(key) && key !== 'Backspace') return { ...safe, key };
  if (action === 'scroll' && [delta_x, delta_y].every(n => Number.isInteger(n) && Math.abs(n) <= 10000) &&
      (delta_x || delta_y)) return { ...safe, delta_x, delta_y };
}

async function forgetDraft() {
  await chrome.storage.session.remove(draftKey);
  await chrome.alarms.clear(draftAlarm);
}

async function currentDraft() {
  const draft = (await chrome.storage.session.get(draftKey))[draftKey];
  if (!draft || Date.now() < draft.expiresAt) return draft;
  if (draft.recording.state === 'recording') return finishDraft(draft);
  await forgetDraft();
}

async function recordingInProgress() {
  return startingRecording || (await currentDraft())?.recording.state === 'recording';
}

async function finishDraft(draft) {
  if (!draft || draft.recording.state !== 'recording') return draft;
  const { recording, tabId, documentId } = draft;
  const expiresAt = Math.min(draft.expiresAt, Date.now()) + draftRetention;
  const result = { recording: { ...recording, state: 'stopped', stopped_at: new Date(Math.min(Date.now(), draft.expiresAt)).toISOString() }, expiresAt };
  // Persist the stop before asking Chrome to detach a possibly gone page.
  if (Date.now() >= expiresAt) {
    await forgetDraft();
  } else {
    await chrome.storage.session.set({ [draftKey]: result });
    await chrome.alarms.create(draftAlarm, { when: expiresAt });
  }
  void chrome.scripting.executeScript({
    target: { tabId, documentIds: [documentId] }, args: [recording.id],
    func: id => { if (globalThis.__vrooliRecording?.id === id) globalThis.__vrooliRecording.stop(); },
  }).catch(() => {});
  if (!active) {
    await chrome.action.setBadgeText({ text: await pendingRequest() ? '?' : '' });
    void pollHost();
  }
  return Date.now() < expiresAt ? result : undefined;
}

async function startDraft() {
  if (active || busy || pairing || startingRecording || await currentDraft()) return { ok: false };
  startingRecording = true;
  try {
    const [tab] = await tabDeadline(chrome.tabs.query({ active: true, currentWindow: true }));
    if (!tab?.id || tab.incognito || tab.pendingUrl || !/^https?:\/\//i.test(tab.url || '') || active || pairing || busy) return { ok: false };
    if (credentialAddress(tab.url)) return { ok: false, privateAddress: true };
    const id = crypto.randomUUID();
    const expiresAt = Date.now() + draftDuration;
    const [proof] = await tabDeadline(chrome.scripting.executeScript({
      target: { tabId: tab.id }, args: [id, expiresAt, fieldPolicy, tab.url, recordingTags], func: listenForSteps,
    }));
    if (!proof?.documentId || proof.result !== true) return { ok: false };
    const draft = {
      tabId: tab.id, documentId: proof.documentId, expiresAt,
      recording: { id, surface_id: crypto.randomUUID(), kind: 'browser', state: 'recording',
        started_at: new Date().toISOString(), events: [] },
    };
    await chrome.alarms.create(draftAlarm, { when: expiresAt });
    await chrome.storage.session.set({ [draftKey]: draft });
    await chrome.action.setBadgeText({ text: 'REC' });
    return { ok: true };
  } finally {
    startingRecording = false;
  }
}

// Only the popup can send. A page may advertise a destination, but cannot
// discover whether a draft exists or read it by sending a port message.
const libraries = new Map();
function registerLibrary(port) {
  const key = crypto.randomUUID();
  const tabId = port.sender.tab.id;
  const source = port.sender.origin;
  const previous = libraries.get(tabId);
  libraries.set(tabId, { key, source, tabId, port });
  previous?.port.disconnect();
  port.onDisconnect.addListener(() => {
    if (libraries.get(tabId)?.key === key) libraries.delete(tabId);
  });
  port.postMessage({ type: 'LISTENING' });
}

async function sendToLibrary(message, recording) {
  if (active || pairing || busy || recording.state !== 'stopped' || !recording.events.length ||
      recording.id !== message.id) return { ok: false };
  const [tab] = await tabDeadline(chrome.tabs.query({ active: true, currentWindow: true }));
  const library = libraries.get(tab?.id);
  if (!library || library.key !== message.key || tab.incognito || tab.pendingUrl ||
      !tab.url?.startsWith(library.source + '/') || active || pairing || busy) return { ok: false };
  libraries.delete(tab.id);
  library.port.postMessage({ type: 'DRAFT', recording });
  return { ok: true };
}

async function recordingMessage(message, sender) {
  if (sender.id !== chrome.runtime.id) return { ok: false };
  const fromPopup = sender.url === chrome.runtime.getURL('popup.html');
  if (message.type === 'RECORDING_START' && fromPopup) return startDraft();
  const draft = await currentDraft();
  if (!draft) return { ok: false };
  const { recording } = draft;
  if (fromPopup) {
    if (message.type === 'RECORDING_STOP') {
      await finishDraft(draft);
      return { ok: true };
    }
    if (message.type === 'RECORDING_DISCARD') {
      await finishDraft(draft);
      await forgetDraft();
      return { ok: true };
    }
    if (message.type === 'RECORDING_SEND') return sendToLibrary(message, recording);
    if (message.type === 'RECORDING_SAVE' && recording.state === 'stopped' && recording.events.length) return { ok: true, recording };
    return { ok: false };
  }
  if (recording.state !== 'recording' || sender.frameId !== 0 || sender.tab?.id !== draft.tabId ||
      sender.documentId !== draft.documentId || message.id !== recording.id) return { ok: false };
  if (message.type === 'RECORDING_END') {
    await finishDraft(draft);
    return { ok: true };
  }
  // A content message can race a tab update during a same-page redirect.
  const step = message.type === 'RECORDING_STEP' && !credentialAddress(sender.url) && sanitizeStep(message.step);
  if (!step) {
    await finishDraft(draft);
    return { ok: false };
  }
  const events = recording.events;
  events.push({ seq: events.length + 1, at: new Date().toISOString(), ...step });
  if (events.length >= maxSteps) {
    await finishDraft(draft);
    return { ok: false };
  }
  await chrome.storage.session.set({ [draftKey]: draft });
  return { ok: true };
}

function stopOnTabChange(id, different = false) {
  void queueDraft(async () => {
    const draft = await currentDraft();
    if (draft?.recording.state === 'recording' && ((id === draft.tabId) !== different)) await finishDraft(draft);
  });
}
