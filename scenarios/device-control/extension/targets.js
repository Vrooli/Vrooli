// This function runs entirely inside Chrome's isolated world. References are
// random capabilities into a bounded, document-local set of weak node handles.
// Neither the handles nor field values are sent to the extension worker.
function inspectInput({ type, selector, ref, url, x, y, x2, y2, frame, policy, confirm, clearFirst }) {
  if (location.href !== url || (frame && (innerWidth !== frame.pageWidth || innerHeight !== frame.pageHeight))) return;
  const privateSelector = policy.markers + ',' + policy.selectors +
    ',iframe,frame,object,embed,[inert],[hidden],[aria-hidden="true"],input[type="hidden" i]';
  // Input only refuses areas we cannot safely target: private/secret markers,
  // fields we must not drive, embedded documents and inert content. A
  // decorative aria-hidden layer is not private and must not swallow clicks.
  const hitSelector = policy.markers + ',' + policy.selectors +
    ',iframe,frame,object,embed,[inert],[hidden],input[type="hidden" i]';
  const sensitive = new RegExp(policy.label, 'i');
  const disabledSelector = ':disabled,[aria-disabled="true" i]';
  const blocked = (node, labelOnly = false, selector = privateSelector) => {
    if (!node) return true;
    for (let e = node; e; e = e.getRootNode().host) {
      const masked = getComputedStyle(e).webkitTextSecurity;
      if (e.closest(selector) || (masked && masked !== 'none')) return true;
      if ((!labelOnly || e !== node) && (e.closest(disabledSelector) || e.disabled)) return true;
      // A custom element can hide the real hit target in a closed shadow tree.
      if (e.localName.includes('-') && !e.shadowRoot) return true;
      if (policy.attributes.some(key => sensitive.test(e.getAttribute(key) || '')) ||
          Array.from(e.labels || []).some(label => sensitive.test(label.textContent)) ||
          e.getAttribute('aria-labelledby')?.split(/\s+/).some(id => sensitive.test(e.getRootNode().getElementById(id)?.textContent || ''))) return true;
    }
    return false;
  };
  const hit = (x, y) => {
    if (!(x >= 0 && y >= 0 && x < innerWidth && y < innerHeight)) return;
    let element = document.elementFromPoint(x, y);
    while (element?.shadowRoot) {
      const inner = element.shadowRoot.elementFromPoint(x, y);
      if (!inner || inner === element || inner.getRootNode() !== element.shadowRoot) break;
      element = inner;
    }
    if (blocked(element, false, hitSelector)) return;
    const control = element.closest('label')?.control;
    if (control && blocked(control, false, hitSelector)) return;
    return element;
  };
  const focused = () => {
    let field = document.activeElement;
    while (field?.shadowRoot?.activeElement) field = field.shadowRoot.activeElement;
    return field;
  };
  const controls = 'button,a[href],input,textarea,[role="button"],[role="link"]';
  const plainField = 'textarea,input:is([type=text],[type=email],[type=search],[type=url],[type=tel],:not([type]))';
  // Read only the label of a plain control. Never derive a name from an
  // editable value or from the text of a sensitive or nested subtree.
  const plainText = (element, labelOnly = false) => {
    if (!element || blocked(element, labelOnly) || element.isContentEditable || element.shadowRoot ||
        element.querySelector(privateSelector + ',input,textarea,select,[contenteditable]')) return '';
    return element.innerText || '';
  };
  const describe = element => {
    // A completed step often changes a button to a disabled confirmation.
    // Retain its visible label without ever minting an action reference.
    const disabled = element.matches('button,[role="button"]') && element.matches(disabledSelector);
    if (!element.isConnected || blocked(element, disabled) || element.isContentEditable ||
        element.shadowRoot || !element.checkVisibility?.({ checkOpacity:true, checkVisibilityCSS:true })) return;
    const native = element.matches(plainField) ? (element.type === 'search' ? 'searchbox' : 'textbox') :
      element.matches('button,input[type=submit],input[type=button]') ? 'button' :
        element.matches('a[href]') ? 'link' : '';
    const role = element.getAttribute('role') || native;
    if (!role || (native && role !== native) || (!native && !['button','link'].includes(role))) return;
    if (element.matches('input,textarea') && !native) return;
    const field = role === 'textbox' || role === 'searchbox';
    if (field && (element.readOnly || element.hasAttribute('list'))) return;
    if (element.type === 'submit' && element.form && !['', '_self'].includes(element.formTarget || element.form.target)) return;
    const anchor = element.closest('a[href]');
    if (anchor && (!['https:','http:'].includes(anchor.protocol) || anchor.username || anchor.password ||
        anchor.hasAttribute('download') || (anchor.target && anchor.target !== '_self'))) return;
    const labelled = element.getAttribute('aria-labelledby');
    let label = element.getAttribute('aria-label') || '';
    if (labelled) {
      const ids = labelled.trim().split(/\s+/);
      if (ids.length > 4 || ids.some(id => !id || id.length > 128)) return;
      const parts = ids.map(id => {
        const matches = document.querySelectorAll('#' + CSS.escape(id));
        return matches.length === 1 ? plainText(matches[0]) : '';
      });
      if (parts.some(part => !part)) return;
      label = parts.join(' ');
    }
    if (!label && field) {
      const labels = [...(element.labels || [])];
      if (labels.length > 2) return;
      label = labels.map(item => item.contains(element) && !blocked(item) && !item.querySelector(privateSelector + ',textarea,select,[contenteditable]')
        ? Array.from(item.childNodes).filter(n=>n.nodeType===Node.TEXT_NODE).map(n=>n.textContent).join(' ') : plainText(item)).join(' ').trim();
      label ||= element.placeholder;
    }
    if (!label && !field) label = plainText(element, disabled);
    const name = (label || element.title || '').replace(/\s+/g, ' ').trim();
    if (name.length > 128 || sensitive.test(name) ||
        /[\u0000-\u001f\u007f-\u009f\u202a-\u202e\u2066-\u2069]|\S+@\S+|https?:|\d[\d ().-]{6,}\d|[A-Za-z0-9_-]{32,}/i.test(name)) return;
    if (!name && (disabled || (!element.id && !element.name))) return;
    const signature = JSON.stringify([role, name, element.id, element.name, element.type,
      element.getAttribute('data-testid'), element.getAttribute('aria-pressed'), element.getAttribute('aria-expanded'),
      element.form?.action, element.formAction, anchor?.href, element.form?.method, element.formTarget, element.form?.target]);
    const destination = anchor?.href || (element.type === 'submit' && element.form
      ? (element.hasAttribute('formaction') ? element.formAction : element.form.action) : undefined);
    return { element, role, name, disabled, signature, destination, key: role + ':' + name };
  };
  // Count before truncating so a later duplicate cannot turn an ambiguous
  // label into a seemingly unique choice. Refuse excessively large scans.
  const scan = () => {
    const matches = document.querySelectorAll(controls);
    if (matches.length > 1024) return;
    const entries = [];
    const counts = new Map();
    for (const element of matches) {
      const entry = describe(element);
      if (!entry) continue;
      entries.push(entry);
      counts.set(entry.key, (counts.get(entry.key) || 0) + 1);
    }
    return { entries, counts };
  };
  if (type === 'accessibility_tree') {
    const found = scan();
    if (!found) return;
    const items = new Map();
    const nodes = found.entries.slice(0,160).map(({ element, role, name, disabled, key, signature }) => {
      if (disabled) return { role, name, disabled: true };
      if (found.counts.get(key) !== 1) return { role, name };
      const bytes = crypto.getRandomValues(new Uint32Array(3));
      const ref = 'e' + Array.from(bytes, n => String(n).padStart(10,'0')).join('');
      items.set(ref, { node: new WeakRef(element), signature });
      return { role, name, ref };
    });
    const snapshot = { items, expires:performance.now()+60000 };
    const previous = globalThis.__vrooliControls;
    if (previous) clearTimeout(previous.timer);
    globalThis.__vrooliControls = snapshot;
    snapshot.timer = setTimeout(() => {
      if (globalThis.__vrooliControls === snapshot) delete globalThis.__vrooliControls;
    }, 60000);
    return { nodes, truncated:found.entries.length>160,
      viewport:{ width:innerWidth,height:innerHeight,deviceScaleFactor:Math.max(1,Math.round(devicePixelRatio)) } };
  }
  const resolve = () => {
    if (ref) {
      const snapshot = globalThis.__vrooliControls;
      const binding = snapshot?.items.get(ref);
      if (!binding || performance.now() >= snapshot.expires) return;
      const node = binding.node.deref();
      if (!node?.isConnected) return;
      const found = scan();
      const entry = found?.entries.find(e => e.element === node);
      if (!entry || found.counts.get(entry.key) !== 1 || entry.signature !== binding.signature) return;
      return entry;
    }
    try {
      const nodes = document.querySelectorAll(selector);
      if (nodes.length === 1) return { element:nodes[0] };
    } catch { return; }
  };
  if (selector || ref) {
    const { element, destination } = resolve() || {};
    if (blocked(element) || !element.checkVisibility?.({ checkOpacity: true, checkVisibilityCSS: true })) return;
    const rect = element.getBoundingClientRect();
    x = (Math.max(0, rect.left) + Math.min(innerWidth, rect.right)) / 2;
    y = (Math.max(0, rect.top) + Math.min(innerHeight, rect.bottom)) / 2;
    const target = hit(x, y);
    if (!target || (target !== element && !element.contains(target))) return;
    if (ref && target.closest(controls) !== element) return;
    if (type === 'click' || type === 'hover') return { x, y, width: innerWidth, height: innerHeight, destination, hidden: document.hidden };
    if (type === 'focus') {
      element.focus({preventScroll:true});
      return focused() === element && !blocked(element) && location.href === url &&
        resolve()?.element === element ? { focused:true, x, y, width: innerWidth, height: innerHeight } : null;
    }
    const editable = element.isContentEditable;
    if (element.readOnly || (!editable && !element.matches('textarea,input:is([type=text],[type=email],[type=search],[type=url],[type=tel],:not([type]))'))) return;
    if (confirm) return focused() === element ? { editable:true } : null;
    element.focus({ preventScroll: true });
    if (focused() !== element || blocked(element) || element.readOnly) return;
    if (clearFirst && editable) {
      const range = document.createRange();
      range.selectNodeContents(element);
      const selection = getSelection();
      if (!selection) return;
      selection.removeAllRanges();
      selection.addRange(range);
    } else if (clearFirst) {
      element.select();
    }
    return focused() === element && !blocked(element) && location.href === url &&
      resolve()?.element === element ? { editable: true } : null;
  }
  if (type.startsWith('pointer_') || type === 'scroll') {
    if (frame) {
      x *= innerWidth / frame.width;
      y *= innerHeight / frame.height;
    }
    if (!hit(x, y)) return;
    const point = { x, y, width: innerWidth, height: innerHeight, hidden: document.hidden === true };
    if (type !== 'pointer_drag') return point;
    const end = { x: x2 * innerWidth / frame.width, y: y2 * innerHeight / frame.height };
    // The worker replays only this short, preflighted path. A private field,
    // an embedded document or a disabled control interrupts the gesture.
    const steps = Math.max(2, Math.min(24, Math.ceil(Math.hypot(end.x - x, end.y - y) / 18)));
    const path = [];
    for (let i = 1; i <= steps; i++) {
      const next = { x: x + (end.x - x) * i / steps, y: y + (end.y - y) * i / steps };
      if (!hit(next.x, next.y)) return;
      path.push(next);
    }
    return { ...point, path };
  }
  const field = focused();
  if (blocked(field)) return;
  if (type === 'insert_text' && (field.readOnly || (!field.isContentEditable &&
      !field.matches('textarea,input:is([type=text],[type=email],[type=search],[type=url],[type=tel],:not([type]))')))) return;
  return { editable: true };
}
