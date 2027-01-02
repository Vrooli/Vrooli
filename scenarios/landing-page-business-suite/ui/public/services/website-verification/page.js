const item = id => document.getElementById(id);

function enableCopy(button, text) {
  button.hidden = false;
  const label = button.textContent;
  button.addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(text);
      button.textContent = 'Copied';
      setTimeout(() => { button.textContent = label; }, 2500);
    } catch {
      const field = document.createElement('textarea');
      field.readOnly = true;
      field.setAttribute('aria-label', 'Select and copy this text');
      field.rows = 5;
      field.value = text;
      button.replaceWith(field);
      field.focus();
      field.select();
    }
  });
}

for (const button of document.querySelectorAll('[data-copy]')) {
  enableCopy(button, item(button.dataset.copy).textContent);
}

// Only load these two first-party documents. This local exercise measures the
// post-click geometry. It never accepts a URL or calls the browser worker.
const samples = new Map();
async function measureShop(fixed) {
  const shop = samples.get(fixed) ?? await loadShop(fixed);
  samples.set(fixed, shop);
  const button = shop.querySelector('button');
  if (button.getAttribute('aria-expanded') === 'true') button.click();
  button.click();
  const row = shop.querySelector('#hours');
  if (row.hidden || !row.offsetWidth || !row.textContent.includes('Saturday')) throw Error();
  return Math.max(0, shop.documentElement.scrollWidth - shop.defaultView.innerWidth);
}

async function loadShop(fixed) {
  const frame = document.createElement('iframe');
  frame.width = 390;
  frame.height = 844;
  frame.className = 'measure';
  frame.inert = true;
  frame.title = 'Coffee shop layout measurement';
  frame.src = fixed ? 'sample/shop.html?fixed' : 'sample/shop.html';
  try {
    await new Promise((resolve, reject) => {
      const timer = setTimeout(reject, 6000);
      frame.onload = () => { clearTimeout(timer); resolve(); };
      document.body.append(frame);
    });
    if (!frame.contentDocument?.querySelector('button')) throw Error();
    return frame.contentDocument;
  } catch (error) {
    frame.remove();
    throw error;
  }
}

const replay = item('replay');
if (replay) {
  enableBuilder();
  enableCopy(item('copy-fix'), 'On the sample Weekend pickup page at 390 × 844, click “Show hours”. Saturday appears but the times are offscreen. The row has a 492 px minimum width and the page overflows by 126 px. Make the hours fit at 390 px without changing desktop, then repeat the same input. Return both screenshots, the layout check and any incomplete axe checks.');
  replay.hidden = false;
  replay.addEventListener('click', async () => {
    const result = item('replay-result');
    replay.disabled = true;
    result.textContent = 'Opening the sample and measuring both versions…';
    try {
      const [before, after] = await Promise.all([measureShop(false), measureShop(true)]);
      result.textContent = 'Measured here at 390 px. The original overflowed by ' + before + ' px. After the fix, overflow was ' + after + ' px.';
      result.dataset.done = '';
    } catch {
      result.textContent = 'This browser could not measure the shop. Open the saved screenshots or retry.';
    } finally {
      replay.disabled = false;
    }
  });

  // The ordinary site never receives order credentials, even when served by
  // a loopback UI proxy. Only the direct rehearsal mount emits this header.
  if (self === top && isSecureContext && ['127.0.0.1', '[::1]', 'localhost'].includes(location.hostname)) {
    fetch('offer.json', {cache:'no-store', credentials:'omit', redirect:'error', mode:'same-origin'})
      .then(async response => {
        if (response.ok && response.headers.get('X-Verification-Rehearsal') === 'sandbox') {
          const offer = await response.json();
          const { connectCheckout } = await import('./checkout.js');
          connectCheckout(offer);
        }
      })
      .catch(() => { item('availability').textContent = 'The test checkout is unavailable. Your local checks are unaffected.'; });
  }
}

// This convenience check catches common mistakes locally. Only the worker
// can authorize an exact origin, resolve DNS and enforce network restrictions.
function enableBuilder() {
  const url = item('url');
  const click = item('click');
  const revealed = item('revealed');
  const saved = item('saved');
  item('prepare').oninput = () => {
    url.setCustomValidity('');
    click.required = Boolean(revealed.value.trim());
    revealed.required = Boolean(click.value.trim());
    saved.textContent = '';
  };
  item('prepare').onsubmit = event => {
    event.preventDefault();
    const input = {url:url.value.trim(), profile:'standard', expect_text:item('expect').value.trim()};
    try {
      const parsed = new URL(input.url);
      const hostname = /^https:\/\/([^/]+)/.exec(input.url)?.[1];
      if (hostname !== parsed.hostname || !/^[a-z0-9.-]+\.[a-z]{2,}$/.test(hostname) ||
         /\.(local|localhost|internal|lan|home|arpa|onion)$/.test(parsed.hostname) ||
         /[?#\\\s]/.test(input.url)) throw Error();
    } catch {
      url.setCustomValidity('Use an approved public HTTPS hostname and path. Omit credentials, ports, query strings and fragments.');
      url.reportValidity();
      return;
    }
    if (!input.expect_text || Boolean(click.value.trim()) !== Boolean(revealed.value.trim())) {
      saved.textContent = 'Add visible text. If you want to test a button, fill in both button fields.';
      return;
    }
    if (click.value.trim()) input.interaction = {click:click.value.trim(), expect_text:revealed.value.trim()};
    const file = new Blob([JSON.stringify(input, null, 2)], {type:'application/json'});
    const link = document.createElement('a');
    link.href = URL.createObjectURL(file);
    link.download = 'check.json';
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 10000);
    saved.textContent = 'Use the file in a fresh directory for both runs. Keep it private.';
  };
  item('builder').hidden = false;
}
