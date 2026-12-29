// A debugger attachment belongs to one approved tab lease. Dropping the lease
// retires the attachment, including an attach that is still pending in Chrome.
function stopPreview(lease) {
  lease.screencastImage = null;
  lease.controls = null;
  lease.previewFrame = null;
  if (typeof stopObservationStreams === 'function') stopObservationStreams(lease);
  const ready = lease.debuggerReady;
  lease.debuggerReady = null;
  if (ready) lease.debuggerStopping = ready.then(target => target && chrome.debugger.detach(target)).catch(() => {});
}

async function attachDebugger(lease) {
  if (lease.debuggerStopping) {
    await lease.debuggerStopping;
    lease.debuggerStopping = null;
  }
  if (!leaseIsLive(lease)) return;
  if (lease.debuggerReady) return lease.debuggerReady;
  const target = { tabId: lease.tabId };
  const ready = chrome.debugger.attach(target, '1.3').then(() => target);
  lease.debuggerReady = ready;
  // A full-rate screencast drives the compositor for a backgrounded tab and
  // provides fallback pixels when the surface capture times out.
  // everyNthFrame must be 1 or a static page stops compositing.
  void ready.then(async () => {
    if (!leaseIsLive(lease) || lease.debuggerReady !== ready) return;
    await tabDeadline(chrome.debugger.sendCommand(target, 'Page.startScreencast', {
      format: 'jpeg', quality: 80, maxWidth: 1600, maxHeight: 1600, everyNthFrame: 1,
    }), 500).catch(() => {});
  }).catch(() => {});
  return ready;
}

// Wait briefly for fallback pixels without accumulating callbacks on a stalled tab.
function waitForScreencastFrame(lease, timeoutMs) {
  if (lease.screencastImage) return Promise.resolve();
  return new Promise(resolve => {
    const waiters = lease.screencastWaiters || (lease.screencastWaiters = []);
    const done = () => {
      clearTimeout(timer);
      if (lease.screencastWaiters === waiters) {
        const index = waiters.indexOf(done);
        if (index >= 0) waiters.splice(index, 1);
      }
      resolve();
    };
    const timer = setTimeout(done, timeoutMs);
    waiters.push(done);
  });
}

// Toggle simulated focus for a backgrounded tab. Chrome composites only while a
// page is considered focused, and it is the *transition* that forces a fresh
// frame: leaving the override on lets the next capture wait for the compositor
// to time out. Best effort, and it never ends the share.
async function setFocusEmulation(target, enabled, deadlineMs) {
  try {
    await tabDeadline(chrome.debugger.sendCommand(target, 'Emulation.setFocusEmulationEnabled', { enabled }), deadlineMs);
  } catch { /* best effort; a slow capture is retried, never fatal */ }
}

// The script runs in the top-level isolated world. Presence of sensitive
// content blocks observation, without returning any field value to the worker.
function inspectPage(expectedURL, policy, text = false) {
  if (location.href !== expectedURL) return;
  const pattern = new RegExp(policy.label, 'i');
  const candidates = policy.markers + ',input,textarea,[contenteditable],[role="textbox"]';
  const pending = [document];
  while (pending.length) {
    const node = pending.pop();
    for (const field of node.querySelectorAll(candidates)) {
      if (!field.getClientRects().length) continue;
      if (field.matches(policy.markers)) return { private: true };
      if (field !== node.activeElement && !field.value && !field.isContentEditable) continue;
      const masked = getComputedStyle(field).webkitTextSecurity;
      if (field.matches(policy.selectors) || (!policy.allowSensitiveFields && masked && masked !== 'none') ||
          policy.attributes.some(attr => pattern.test(field.getAttribute(attr) || '')) ||
          Array.from(field.labels || []).some(label => pattern.test(label.textContent)) ||
          field.getAttribute('aria-labelledby')?.split(/\s+/).some(id => pattern.test(node.getElementById(id)?.textContent || ''))) return { private: true };
    }
    for (const element of node.querySelectorAll('*')) {
      if (element.shadowRoot) pending.push(element.shadowRoot);
    }
  }
  if (text === 'article') {
    // Read the public byline link and date from the visible article. Never
    // trust hidden JSON, scripts, commenter names or instructions in the copy.
    const issue = code => ({url: location.href, title: '', article: {issue: code}});
    const visible = el => el && !el.isContentEditable &&
      !el.closest('[hidden],[aria-hidden=true],form,[contenteditable]') &&
      el.checkVisibility({checkVisibilityCSS:true, checkOpacity:true});
    if (/^(too many requests|rate limit|429\b)/i.test(document.title.trim())) return issue('rate');
    if (document.querySelector('[role=dialog],input[type=password],.captcha,[data-testid=login-wall]')) return issue('login');
    const articles = [...document.querySelectorAll('article')].filter(visible);
    if (articles.length !== 1) return issue('structure');
    const article = articles[0];
    if (article.querySelector('.paywall,.paywall-jump,.paywall-content,[data-truncated=true],.post-paywall')) return issue('truncated');
    const headings = [...article.querySelectorAll('h1')].filter(visible);
    const bodies = [...article.querySelectorAll('[itemprop=articleBody],.body.markup,.available-content .body')].filter(visible);
    if (headings.length !== 1 || bodies.length !== 1) return issue('structure');
    const body = bodies[0];
    const authors = new Set();
    for (const link of article.querySelectorAll('[rel=author],[class*=byline] a[href*="/@"],a[data-testid=post-author]')) {
      if (!visible(link) || body.contains(link)) continue;
      const url = new URL(link.href, location.href);
      if (url.protocol !== 'https:' || (url.origin !== location.origin && url.origin !== 'https://substack.com') ||
          !/^\/@[a-zA-Z0-9_-]{1,64}\/?$/.test(url.pathname)) return issue('author');
      authors.add(url.pathname.split('/')[1].slice(1).toLowerCase());
    }
    if (authors.size !== 1) return issue('author');
    const dates = [...article.querySelectorAll('time[datetime]')].filter(el => visible(el) && !body.contains(el));
    if (dates.length !== 1) return issue('date');
    const skip = 'blockquote,q,figure,aside,iframe,nav,footer,header,details,button,script,style,noscript,form,textarea,select,input,[role=navigation],[class*=comment],[class*=embed],[class*=preview],[class*=subscribe],[class*=quote],[data-component-name]';
    const parts = [];
    let omitted = 0;
    let length = 0;
    for (const el of body.querySelectorAll('p,h2,h3,h4,li,pre')) {
      if (!visible(el) || el.closest(skip) || el.querySelector(skip) || el.querySelector('p,li') ||
          [...el.querySelectorAll('*')].some(child => !visible(child))) { omitted++; continue; }
      const line = el.innerText.trim();
      if (!line) continue;
      if (/^[>“"]/.test(line)) { omitted++; continue; }
      length += line.length + 2;
      if (length > 30000) return issue('truncated');
      parts.push(line);
    }
    if (!parts.length) return issue('structure');
    return {url: location.href, title: headings[0].innerText.trim().slice(0,300),
      article: {author:[...authors][0], published_at:dates[0].dateTime, body:parts.join('\n\n'), omitted}};
  }
  if (text) {
    // Form and editable text are never needed to identify page structure.
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    const parts = [];
    let length = 0;
    while (walker.nextNode() && length < 20000) {
      const parent = walker.currentNode.parentElement;
      if (!parent || parent.isContentEditable || parent.closest('script,style,noscript,textarea,select,input,[hidden],[aria-hidden=true]')) continue;
      const part = walker.currentNode.textContent.trim();
      if (!part || !parent.checkVisibility({ checkVisibilityCSS: true, checkOpacity: true })) continue;
      parts.push(part.slice(0, 20000 - length));
      length += part.length + 1;
    }
    return { title: document.title, url: location.href, text: parts.join(' ') };
  }
  return { origin: location.origin, pageWidth: innerWidth, pageHeight: innerHeight, hidden: document.hidden };
}

const maxJPEGLength = 1398100;

// CDP already gives us the final encoded frame. Read the JPEG dimensions
// from the first few segments so the ordinary path never allocates a bitmap.
// Unfamiliar headers and oversize images use Chrome's native decoder below.
function previewSize(data) {
  if (data.length > maxJPEGLength) return;
  const header = atob(data.slice(0, 4096));
  const word = i => header.charCodeAt(i) * 256 + header.charCodeAt(i + 1);
  if (word(0) !== 0xffd8) return;
  for (let i = 2; i + 9 < header.length;) {
    const marker = word(i);
    const length = word(i + 2);
    if (marker < 0xffc0 || marker === 0xffda || length < 2) return;
    if (marker === 0xffc0 || marker === 0xffc2) {
      const components = header.charCodeAt(i + 9);
      if (!components || length !== 8 + 3 * components || i + 2 + length > header.length) return;
      const width = word(i + 7), height = word(i + 5);
      if (width && height && Math.max(width, height) <= 1600) return { width, height };
      return;
    }
    i += 2 + length;
  }
}

async function captureFrame(lease, target, retry) {
  let timedOut = false;
  const ready = lease.debuggerReady;
  const metadata = { media_type: 'image/jpeg', captured_at: new Date().toISOString() };
  // Prefer a true surface capture: it composites every layer. A backgrounded tab
  // can push a screencast frame that omits fixed or separately composited layers
  // (a page's own navigation chrome renders black or missing). Issuing the
  // capture also forces a full composite, which refreshes the streamed frame, so
  // when the surface capture is slow the fresh screencast pixels are still whole.
  try {
    const { data } = await tabDeadline(chrome.debugger.sendCommand(target, 'Page.captureScreenshot', {
      format: 'jpeg', quality: 85, captureBeyondViewport: false,
    }), 1200);
    if (!leaseIsLive(lease) || ready !== lease.debuggerReady) return;
    const size = data && previewSize(data);
    if (size) return { data, ...size, ...metadata };
    if (data) {
      const encoded = await encodeCapturedFrame(data, metadata);
      if (encoded) return encoded;
    }
  } catch (error) {
    // Retry a rejected command immediately on the same attachment. A hung
    // command may still own the compositor, so first wait for pushed pixels.
    timedOut = error instanceof TabDeadlineError;
    if (retry && !timedOut && !lease.screencastImage) throw error;
  }
  const streamed = lease.screencastImage || (await waitForScreencastFrame(lease, 800), lease.screencastImage);
  if (!leaseIsLive(lease) || ready !== lease.debuggerReady) return;
  if (!streamed) {
    if (timedOut) {
      // Release the hung command before issuing another capture.
      stopPreview(lease);
      throw new TabDeadlineError('Capture timed out.');
    }
    return;
  }
  // CDP device dimensions describe the viewport, not the scaled JPEG. The
  // provider verifies the encoded dimensions and rejects oversized frames.
  const size = previewSize(streamed.data);
  if (size) return { data: streamed.data, ...size, ...metadata };
  return encodeCapturedFrame(streamed.data, metadata);
}

async function encodeCapturedFrame(data, metadata) {
  const bytes = Uint8Array.fromBase64 ? Uint8Array.fromBase64(data) : Uint8Array.from(atob(data), c => c.charCodeAt(0));
  const frame = await createImageBitmap(new Blob([bytes], { type: 'image/jpeg' }));
  try {
    const scale = Math.min(1, 1600 / Math.max(frame.width, frame.height));
    const width = Math.round(frame.width * scale);
    const height = Math.round(frame.height * scale);
    if (width < 1 || height < 1) return;
    let encoded = data;
    if (scale < 1 || data.length > maxJPEGLength) {
      const canvas = new OffscreenCanvas(width, height);
      canvas.getContext('2d').drawImage(frame, 0, 0, width, height);
      const blob = await canvas.convertToBlob({ type: 'image/jpeg', quality: 0.72 });
      const jpeg = new Uint8Array(await blob.arrayBuffer());
      if (jpeg.toBase64) {
        encoded = jpeg.toBase64();
      } else {
        let binary = '';
        for (let i = 0; i < jpeg.length; i += 32768) binary += String.fromCharCode(...jpeg.subarray(i, i + 32768));
        encoded = btoa(binary);
      }
    }
    if (encoded.length > maxJPEGLength) return;
    return { data: encoded, width, height, ...metadata };
  } finally {
    frame.close();
  }
}

async function observe(requestId, lease = active, articleURL = null) {
  if (!leaseIsLive(lease)) return revokeLease(lease);
  if (!lease.profile.view) return send({ type: 'denied', request_id: requestId, reason: 'view_disabled' });
  const tab = await commandTab(lease, requestId);
  if (!tab) return;
  const epoch = lease.epoch;
  if (articleURL && tab.url !== articleURL) return send({type:'denied',request_id:requestId,reason:'page_changed'});
  const [proof] = await tabDeadline(chrome.scripting.executeScript({
    target: { tabId: lease.tabId }, args: [tab.url, fieldPolicyFor(lease), articleURL ? 'article' : true], func: inspectPage,
  }));
  if (!leaseIsLive(lease)) return;
  if (proof?.result?.private) return send({ type: 'denied', request_id: requestId, reason: 'private_content' });
  if (epoch !== lease.epoch || proof?.result?.url !== tab.url) return send({ type: 'error', request_id: requestId, error: 'page_changed' });
  send({ type: 'observed', request_id: requestId, selected_tab: proof.result });
}

// Verify both ends of the capture. Same-URL document replacements and viewport
// resizes also invalidate the frame. A missed read may be retried once.
async function preview(requestId, lease, retry = true) {
  if (!lease.profile.view) return send({ type: 'denied', request_id: requestId, reason: 'view_disabled' });
  const tab = await commandTab(lease, requestId);
  if (!tab) return;
  const epoch = lease.epoch;
  const socket = lease.socket;
  const same = () => leaseIsLive(lease) && lease.socket === socket && socket?.readyState === WebSocket.OPEN;
  const changed = () => {
    lease.previewFrame = null;
    send({ type: 'error', request_id: requestId, error: 'page_changed' });
  };
  const verify = async documentId => {
    const [proof] = await chrome.scripting.executeScript({
      target: { tabId: tab.id, ...(documentId && { documentIds: [documentId] }) },
      func: inspectPage, args: [tab.url, fieldPolicyFor(lease)],
    });
    return proof;
  };
  async function capture() {
    const began = Date.now();
    const target = await attachDebugger(lease);
    if (!target || !same() || epoch !== lease.epoch) return;
    const proof = await verify();
    if (!same() || epoch !== lease.epoch || !proof?.documentId) return;
    // Pixels from a previous document are not valid for this one: drop them and
    // let the screencast supply a frame for the current document.
    if (proof.documentId !== lease.captureDocumentId) {
      lease.captureDocumentId = proof.documentId;
      lease.screencastImage = null;
    }
    const { pageWidth, pageHeight, origin, private: hidden } = proof.result || {};
    if (hidden) return { hidden };
    if (origin !== new URL(tab.url).origin || !(pageWidth > 0 && pageHeight > 0)) return;
    // Page.captureScreenshot forces a fresh frame for a backgrounded tab on its
    // own, so no focus override is needed around the capture.
    const screenshot = await captureFrame(lease, target, retry);
    if (!same() || epoch !== lease.epoch) return;
    if (!screenshot?.data) throw new Error('Capture unavailable.');
    const current = await verify(proof.documentId);
    if (current?.result?.private) return { hidden: true };
    if (current?.documentId !== proof.documentId || current.result?.origin !== origin ||
        current.result?.pageWidth !== pageWidth || current.result?.pageHeight !== pageHeight) return;
    return { screenshot, frame: { documentId: proof.documentId, pageWidth, pageHeight, url: tab.url, width: screenshot.width, height: screenshot.height } };
  }
  try {
    const result = await tabDeadline(capture(), 4000);
    if (!same()) return;
    const after = await sharedTab(lease);
    if (!after) return revokeLease(lease);
    if (!same()) return;
    if (!result || after.url !== tab.url || epoch !== lease.epoch) return changed();
    if (result.hidden) {
      lease.previewFrame = null;
      return send({ type: 'denied', request_id: requestId, reason: 'private_content' });
    }
    const { screenshot, frame } = result;
    lease.previewFrame = frame;
    send({ type: 'previewed', request_id: requestId, selected_tab: {
      url: tab.url, screenshot, preview_source: [frame.documentId, frame.pageWidth, frame.pageHeight].join('/'),
    } });
  } catch (error) {
    if (!same()) return;
    lease.previewFrame = null;
    if (epoch !== lease.epoch) return changed();
    const timeout = error instanceof TabDeadlineError;
    // A single slow capture is retried on the same attachment; detaching
    // immediately creates an attach race and drops the next preview cycle.
    if (timeout && !retry) stopPreview(lease);
    if (retry && (timeout || await lease.debuggerReady?.catch(() => null))) return preview(requestId, lease, false);
    stopPreview(lease);
    send({ type: 'error', request_id: requestId, error: timeout ? 'preview_timeout' : 'preview_unavailable' });
  }
}

// A view-only share can inspect labels without debugger attachment. Bind all
// probes to the same top-level document, URL, live socket and permission epoch.
async function observeControls(requestId, lease) {
  lease.controls = null;
  const epoch = lease.epoch;
  const socket = lease.socket;
  const live = () => leaseIsLive(lease) && lease.socket === socket && socket?.readyState === WebSocket.OPEN;
  const deny = reason => live() && send({ type: 'denied', request_id: requestId, reason });
  if (!lease.profile.view) return deny('view_disabled');
  const tab = await commandTab(lease, requestId);
  if (!tab) return;
  if (!live() || epoch !== lease.epoch) return deny('page_changed');
  const target = { tabId: tab.id };
  const inspect = async (func, args) => {
    const [proof] = await tabDeadline(chrome.scripting.executeScript({ target, func, args }), 1500);
    if (!live() || epoch !== lease.epoch || !proof?.documentId || proof.frameId !== 0 ||
        (target.documentIds && proof.documentId !== target.documentIds[0])) return;
    target.documentIds = [proof.documentId];
    return proof.result;
  };
  try {
    const policy = fieldPolicyFor(lease);
    const before = await inspect(inspectPage, [tab.url, policy]);
    if (!before || before.private) return deny(before ? 'private_content' : 'page_changed');
    const controls = await inspect(inspectInput, [{ type: 'accessibility_tree', url: tab.url, policy }]);
    if (!controls) return deny('controls_unavailable');
    const after = await inspect(inspectPage, [tab.url, policy]);
    if (!after || after.private || after.origin !== before.origin) return deny('private_content');
    const current = await sharedTab(lease);
    if (!live() || !current || current.url !== tab.url || epoch !== lease.epoch) return deny('page_changed');
    lease.controls = {
      documentId: target.documentIds[0], epoch, url: tab.url,
      expires: Math.min(lease.expiresAt, Date.now() + 60000),
      refs: new Set(controls.nodes.map(item => item.ref).filter(Boolean)),
    };
    send({ type: 'accessibility_tree', request_id: requestId, url: tab.url, controls });
  } catch {
    deny('controls_unavailable');
  }
}
