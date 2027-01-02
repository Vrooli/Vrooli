// One isolated world per top-level document. No menu, account data or
// authorisation lives in the page.
if (!globalThis.vaultFieldsInstalled && window.top === window) {
  globalThis.vaultFieldsInstalled = true;
  const documentId = Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-');
  const filled = new Set();
  let expiry;
  addEventListener('pagehide', clear);
  let lastInput;
  let star;
  let enabled = true;
  chrome.storage?.onChanged?.addListener((changes, area) => {
    if (area === 'local' && changes[location.origin]) {
      enabled = Boolean(changes[location.origin].newValue);
      if (!enabled) {
        star?.remove();
        star = null;
      }
    }
  });

  function kind(input) {
    if (
      !(input instanceof HTMLInputElement) ||
      input.disabled ||
      input.readOnly ||
      !input.isConnected ||
      !input.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true }) ||
      input.getBoundingClientRect().width < 24
    )
      return;
    if (input.form && new URL(input.form.action, location.href).origin !== location.origin) return;
    const payment = { 'cc-name': 'cardholder', 'cc-number': 'number', 'cc-exp': 'expiry', 'cc-csc': 'cvc' }[
      input.autocomplete.split(' ').at(-1)
    ];
    if (payment) return payment;
    const hint = [input.autocomplete, input.id, input.name].join(' ').toLowerCase();
    if (/one-time-code|totp|\botp\b/.test(hint)) return 'totp';
    if (input.type === 'password') return input.autocomplete === 'new-password' ? 'new' : 'password';
    if (input.type === 'email' || (input.type === 'text' && /user|email|login/.test(hint))) return 'username';
  }

  function login() {
    const inputs = [...document.querySelectorAll('input')].filter(kind);
    const anchor = inputs.includes(lastInput)
      ? lastInput
      : inputs.find((input) => kind(input) === 'password') ||
        inputs.find((input) => kind(input) === 'totp') ||
        inputs[0];
    const group = inputs.filter((input) => input.form === anchor?.form);
    return Object.fromEntries(
      ['username', 'password', 'totp', 'new', 'number', 'cardholder', 'expiry', 'cvc'].map((key) => [
        key,
        group.find((input) => kind(input) === key),
      ]),
    );
  }

  function clear() {
    clearTimeout(expiry);
    for (const input of filled) {
      input.value = '';
      input.dispatchEvent(new Event('input', { bubbles: true }));
    }
    filled.clear();
  }

  // The explicit Sign in action can submit only a conventional login.
  // Recovery, payment, registration and ambiguous forms remain fill-only.
  function loginSubmitter(boxes) {
    const form = boxes.password?.form;
    if (
      !form ||
      !window.isSecureContext ||
      boxes.password.autocomplete !== 'current-password' ||
      form.method !== 'post' ||
      new URL(form.action, location.href).origin !== location.origin ||
      (form.target && form.target !== '_self') ||
      boxes.new ||
      boxes.number
    )
      return;
    const controls = [...form.elements].filter((c) => !c.disabled && c.type !== 'hidden');
    const buttons = controls.filter((c) => c.type === 'submit');
    if (
      buttons.length !== 1 ||
      controls.some((c) => c !== buttons[0] && ![boxes.username, boxes.password, boxes.totp].includes(c))
    )
      return;
    const button = buttons[0];
    if (
      ['formaction', 'formmethod', 'formtarget'].some((attr) => button.hasAttribute(attr)) ||
      !button.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true }) ||
      !/^(sign in|log in|login)$/i.test((button.innerText || button.value || '').trim())
    )
      return;
    return button;
  }

  function apply(boxes, values, signIn) {
    const setValue = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set;
    for (const [key, value] of Object.entries(values)) {
      const input = boxes[key];
      if (!value || !input || kind(input) !== key) {
        clear();
        return { error: 'The form changed. Try again.' };
      }
      setValue.call(input, value);
      filled.add(input);
      for (const type of ['input', 'change'])
        input.dispatchEvent(new Event(type, { bubbles: true, composed: true }));
    }
    clearTimeout(expiry);
    expiry = setTimeout(clear, 90000);
    if (signIn && values.password && (!boxes.totp || values.totp)) {
      const submitter = loginSubmitter(boxes);
      if (
        submitter &&
        Object.entries(values).every(
          ([key, value]) => boxes[key].value === value && kind(boxes[key]) === key,
        ) &&
        submitter.form.checkValidity()
      ) {
        HTMLFormElement.prototype.requestSubmit.call(submitter.form, submitter);
        return { filled: true, submitted: true };
      }
    }
    return { filled: true };
  }

  chrome.runtime.onMessage.addListener((message, _, reply) => {
    if (location.origin !== message.origin) return;
    const boxes = login();
    if (message.type === 'DISCOVER') {
      reply({
        documentId,
        fields: Object.keys(boxes).filter((key) => boxes[key]),
        hasPassword: Boolean((boxes.new || boxes.password)?.value),
        canSubmit: Boolean(loginSubmitter(boxes)),
      });
    } else if (message.documentId === documentId) {
      if (message.type === 'CLEAR') {
        clear();
        reply({ cleared: true });
      }
      if (message.type === 'SELECTION') reply({ selection: window.getSelection()?.toString().trim() });
      if (message.type === 'COLLECT')
        reply({ username: boxes.username?.value, password: (boxes.new || boxes.password)?.value });
      if (message.type === 'APPLY') {
        if (message.emptyOnly && boxes.new?.value) return reply({ filled: false });
        reply(apply(boxes, message.values, message.signIn));
      }
    }
  });

  function position() {
    if (!star) return;
    if (!kind(lastInput)) {
      star.remove();
      star = null;
      return;
    }
    const rect = lastInput.getBoundingClientRect();
    star.style.left = rect.right - 32 + 'px';
    star.style.top = rect.top + (rect.height - 26) / 2 + 'px';
  }
  document.addEventListener(
    'focusin',
    (event) => {
      if (event.target === star) return;
      star?.remove();
      star = null;
      if (!enabled || !event.isTrusted || !kind(event.target)) return;
      lastInput = event.target;
      star = document.createElement('button');
      star.type = 'button';
      star.title = 'Open the vault';
      star.textContent = '✦';
      star.style.cssText =
        'all:initial;position:fixed;z-index:2147483647;width:26px;height:26px;border-radius:50%;background:#12475a;color:#ff8f47;text-align:center;font:22px/26px sans-serif;cursor:pointer';
      star.addEventListener('click', (e) => {
        if (e.isTrusted) chrome.runtime.sendMessage({ type: 'OPEN' });
      });
      document.documentElement.append(star);
      position();
    },
    true,
  );
  addEventListener('resize', position);
  addEventListener('scroll', position, true);
  document.addEventListener(
    'input',
    (event) => {
      if (event.isTrusted) filled.delete(event.target);
    },
    true,
  );
  document.addEventListener(
    'invalid',
    (event) => {
      if (filled.has(event.target)) clear();
    },
    true,
  );
  new MutationObserver((records) => {
    if (!filled.size) return;
    if (
      records.some(
        ({ target }) =>
          target instanceof Element &&
          ((target.matches('input[aria-invalid=true]') && filled.has(target)) ||
            target.closest('[role=alert]')?.textContent.trim() ||
            target.querySelector('[role=alert]')?.textContent.trim()),
      )
    ) {
      clear();
      chrome.runtime.sendMessage({ type: 'REJECTED', documentId });
    }
  }).observe(document.documentElement, {
    subtree: true,
    childList: true,
    attributes: true,
    attributeFilter: ['aria-invalid'],
  });
}
