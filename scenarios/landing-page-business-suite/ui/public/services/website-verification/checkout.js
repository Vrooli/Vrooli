// Test checkout belongs to the same LPBS origin as the pages. Never accept a
// caller-supplied API address, authorization, price, buyer key or target URL
// for a new order. A saved order file supports same-origin retrieval only.
const orders = '/api/v1/service-orders';
const gone = new Error('delivery closed');
const element = id => document.getElementById(id);
const hex = bytes => Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('');
const uuid = /^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$/;
const price = minor => new Intl.NumberFormat('en-US', {style:'currency', currency:'USD'}).format(minor / 100) + ' USD';

async function request(path, method, ticket, data) {
  const headers = {};
  if (ticket) headers.Authorization = 'Bearer ' + ticket.proof;
  if (data) headers['Content-Type'] = 'application/json';
  const response = await fetch(orders + path, {
    method, headers, body: data && JSON.stringify(data), redirect:'error', credentials:'omit',
    mode:'same-origin', cache:'no-store', signal:AbortSignal.timeout(ticket ? 65000 : 6000),
  });
  if (path === '/recover' && response.status === 404) return null;
  if (ticket && response.status === 410) throw gone;
  if (!response.ok) throw Error();
  return response;
}

function validTerms(data) {
  return data.offer_id === 'website-verification' && data.offer_version === 1 &&
    data.mode === 'sandbox' && data.currency === 'USD' && Number.isSafeInteger(data.amount_minor) && data.amount_minor > 0;
}

async function quote() {
  const response = await request('/availability?offer_id=website-verification&offer_version=1', 'GET');
  if (response.headers.get('X-Verification-Retention-Hours') !== '24') throw Error();
  const data = await response.json();
  const {status, slots, available} = data.capacity;
  if (!validTerms(data) || !Number.isSafeInteger(slots) || !Number.isSafeInteger(available) ||
    !(status === 'ready' && available > 0 && available <= slots ||
      status === 'busy' && available === 0 && slots > 0 ||
      status === 'unavailable' && available === 0 && slots === 0)) throw Error();
  return data;
}

function newTicket(amount, url) {
  if (!['fixture://healthy', 'fixture://broken'].includes(url)) throw Error();
  return {
    amount,
    proof: hex(crypto.getRandomValues(new Uint8Array(32))),
    body: {
      offer_id:'website-verification', offer_version:1, door:'browser', idempotency_key:crypto.randomUUID(),
      job_input:{url, profile:'standard', expect_text:'Ready', interaction:{click:'Show details', expect_text:'Details'}},
    },
  };
}

function recordOrder(ticket, next) {
  const prior = ticket.order;
  const job = next.job_input;
  if (!validTerms(next) || next.amount_minor !== ticket.amount || next.door !== ticket.body.door ||
    !uuid.test(next.order_id) || !uuid.test(next.job_id) || (prior && (next.order_id !== prior.order_id || next.job_id !== prior.job_id)) ||
    job.url !== ticket.body.job_input.url || job.profile !== 'standard' || job.expect_text !== 'Ready' ||
    job.interaction.click !== 'Show details' || job.interaction.expect_text !== 'Details') throw Error();
  ticket.order = next;
}

async function advance(ticket, operation) {
  const path = operation ? '/' + ticket.order.order_id + '/' + operation : '';
  const response = await request(path, 'POST', ticket, operation ? undefined : ticket.body);
  recordOrder(ticket, await response.json());
}

// A response can be lost after a successful checkout or reconciliation.
// Retrieve the original order before considering a new authorization.
async function recover(ticket) {
  const response = await request('/recover', 'POST', ticket, {idempotency_key:ticket.body.idempotency_key});
  if (response) recordOrder(ticket, await response.json());
  else if (ticket.order) throw Error();
  if (!ticket.order || ticket.order.state === 'created') {
    const fresh = await quote();
    if (fresh.amount_minor !== ticket.amount || fresh.capacity.status !== 'ready') throw Error();
  }
}

async function download(ticket) {
  const response = await request('/' + ticket.order.order_id + '/result', 'GET', ticket);
  if (response.headers.get('Content-Type') !== 'application/zip') throw Error();
  const expires = new Date(response.headers.get('X-Verification-Expires-At') || '');
  if (!Number.isFinite(expires.valueOf())) throw Error();
  const zip = await response.blob();
  if (!zip.size || zip.size > 3 * 1024 * 1024) throw Error();
  const digest = hex(new Uint8Array(await crypto.subtle.digest('SHA-256', await zip.arrayBuffer())));
  if (digest !== response.headers.get('X-Content-SHA256')) throw Error();
  // The browser fixture always requests seven checks on both screens.
  // Keep the digest-verified ZIP available even if the summary is absent.
  const counts = /^([0-9]|1[0-4])\/14$/.exec(response.headers.get('X-Verification-Checks'));
  if (counts) ticket.passed = Number(counts[1]);
  ticket.digest = digest;
  element('expires').textContent = 'Available until ' + expires.toUTCString() + '. Save the ZIP before closing this tab.';
  element('expires').hidden = false;
  element('erase-form').hidden = !!ticket.readOnly;
  element('delivery').href = URL.createObjectURL(zip);
  element('delivery').hidden = false;
}

export function connectCheckout(offer) {
  const terms = document.querySelector('#service data');
  if (offer.offer_id !== 'website-verification' || offer.offer_version !== 1 || offer.checkout?.live !== false ||
      offer.delivery?.retrieval_hours !== 24 || offer.checkout.mode !== 'sandbox' || offer.publication_state !== 'staged' || !terms ||
      offer.legal_status !== 'open' || offer.operator_approval !== 'pending' ||
      offer.proposed_price?.amount_minor !== Number(terms.value) || offer.proposed_price?.currency !== 'USD' ||
      terms.dataset.currency !== 'USD' || Number(terms.dataset.version) !== offer.offer_version) return;
  const form = element('checkout');
  const refresh = element('refresh');
  const available = element('availability');
  const progress = element('progress');
  const consent = element('consent');
  const resume = element('resume');
  const accept = element('accept');
  const erase = element('erase');
  const confirm = element('erase-confirm');
  const eraseForm = element('erase-form');
  const handoff = element('handoff');
  const reopen = element('reopen');
  const fileReader = element('order-file');
  const reopenButton = element('reopen-order');
  const saveConfirm = element('save-confirm');
  const save = element('save-order');
  const fileAccess = location.protocol === 'https:' && ['127.0.0.1', '[::1]'].includes(location.hostname);
  let reopening = false;
  let amount;
  let ticket;

  function reportMessage(message) {
    progress.textContent = message;
    if (ticket.passed === undefined) return;
    const summary = document.createElement('strong');
    const failed = 14 - ticket.passed;
    summary.className = failed ? 'defect' : 'success';
    summary.textContent = ticket.passed + ' of 14 checks passed' +
      (failed ? ' · ' + failed + ' failed' : '');
    progress.prepend(summary, ' ');
  }

  async function update() {
    if (reopening || ticket) return;
    form.hidden = reopen.hidden = true;
    consent.checked = false;
    progress.textContent = '';
    refresh.hidden = false;
    refresh.disabled = true;
    available.textContent = 'Checking the current test quote…';
    try {
      const result = await quote();
      if (result.amount_minor !== offer.proposed_price.amount_minor) {
        available.textContent = 'The test price has changed. Reload the page to review the current terms.';
        return;
      }
      const {status, available: free, slots} = result.capacity;
      amount = result.amount_minor;
      const open = slots === 1 ? 'One browser slot is open now.' : free + ' of ' + slots + ' browser slots open now.';
      const full = slots === 1 ? 'The browser slot is busy.' : 'All ' + slots + ' browser slots are busy.';
      available.textContent = price(amount) + ' per test report. ' + (status === 'ready'
        ? open + ' No slot reserved.'
        : status === 'busy' ? full : 'Browser capacity is unavailable.');
      element('consent-label').textContent = 'Simulate one ' + price(amount) + ' order. No funds move.';
      form.hidden = status !== 'ready';
    } catch {
      available.textContent = 'No verified test quote. Retry or use the private client.';
    } finally {
      refresh.disabled = false;
      reopen.hidden = !fileAccess;
    }
  }

  // Closing a delivery also revokes the temporary local URL. A saved file
  // belongs to the buyer and cannot be recalled by this page.
  function closeDelivery(message, retry = false) {
    const delivery = element('delivery');
    if (delivery.hasAttribute('href')) URL.revokeObjectURL(delivery.href);
    delivery.removeAttribute('href');
    delivery.hidden = accept.hidden = resume.hidden = element('expires').hidden = true;
    handoff.hidden = save.disabled = true;
    saveConfirm.checked = false;
    eraseForm.hidden = !retry;
    available.textContent = retry ? 'Checking deletion of the test report.' : 'Private delivery closed.';
    if (retry) {
      confirm.disabled = true;
      erase.textContent = 'Confirm deletion status';
      erase.disabled = false;
    } else {
      ticket.proof = '';
    }
    progress.textContent = message;
  }
  const expired = 'This report has expired or was removed. Any saved copy remains on your device.';

  async function run() {
    if (!ticket || ticket.busy || ticket.readOnly) return;
    ticket.busy = true;
    resume.hidden = true;
    progress.textContent = ticket.attempted ? 'Looking up your original order…' : 'Starting your test order…';
    try {
      if (ticket.attempted) await recover(ticket);
      ticket.attempted = true;
      if (!ticket.order || ticket.order.state === 'created') await advance(ticket);
      if (['authorized', 'verified', 'capture_pending'].includes(ticket.order.state)) {
        progress.textContent = 'Checking desktop and mobile. Keep this tab open.';
        await advance(ticket, 'verify-capture');
      }
      if (['ledger_pending', 'captured'].includes(ticket.order.state)) {
        progress.textContent = 'Confirming the test receipt…';
        await advance(ticket, 'reconcile');
      }
      if (['declined', 'voided', 'verification_failed'].includes(ticket.order.state)) {
        progress.textContent = 'The order ended without a usable report. No funds moved.';
        return;
      }
      if (ticket.order.state !== 'reconciled') throw Error();
      await download(ticket);
      handoff.hidden = !fileAccess;
      reportMessage('Report ready. Save the ZIP and review the results and screenshots. Verified SHA-256 ' + ticket.digest);
    } catch (error) {
      if (error === gone) return closeDelivery(expired);
      progress.textContent = 'No verified delivery yet. Resume with the same order and key.';
      resume.hidden = false;
    } finally {
      ticket.busy = false;
    }
  }

  form.onsubmit = async event => {
    event.preventDefault();
    if (ticket || reopening || form.hidden || !consent.checked) return;
    const target = element('target').value;
    form.hidden = refresh.hidden = reopen.hidden = true;
    try {
      const fresh = await quote();
      if (fresh.amount_minor !== amount || fresh.capacity.status !== 'ready') throw Error();
      ticket = newTicket(amount, target);
    } catch {
      await update();
      progress.textContent = 'Confirm the current test terms again before starting.';
      return;
    }
    available.textContent = price(amount) + ' simulated order. Keep this tab open for your private delivery.';
    await run();
  };
  element('target').onchange = () => { consent.checked = false; };
  element('delivery').onclick = () => { if (!ticket.readOnly && !ticket.accepted) accept.hidden = false; };
  accept.onclick = async () => {
    if (!ticket || ticket.readOnly || ticket.busy || accept.hidden) return;
    ticket.busy = accept.disabled = erase.disabled = true;
    try {
      const response = await request('/' + ticket.order.order_id + '/accept', 'POST', ticket, {result_sha256:ticket.digest});
      const receipt = await response.json();
      if (receipt.mode !== 'sandbox' || receipt.order_id !== ticket.order.order_id ||
        receipt.result_sha256 !== ticket.digest || !receipt.receipt_id) throw Error();
      ticket.accepted = true;
      accept.hidden = true;
      reportMessage('Test report accepted. Receipt ' + receipt.receipt_id);
    } catch (error) {
      if (error === gone) return closeDelivery(expired);
      progress.textContent = 'Acceptance is unconfirmed. Retry with this same report.';
      accept.disabled = false;
    } finally {
      ticket.busy = false;
      erase.disabled = !confirm.checked;
    }
  };
  confirm.onchange = () => { erase.disabled = ticket?.busy || !confirm.checked; };
  eraseForm.onsubmit = async event => {
    event.preventDefault();
    if (!ticket || ticket.readOnly || ticket.busy || eraseForm.hidden || !confirm.checked) return;
    ticket.busy = erase.disabled = accept.disabled = true;
    try {
      const response = await request('/' + ticket.order.order_id + '/result', 'DELETE', ticket);
      const result = await response.json();
      if (result.order_id !== ticket.order.order_id || !result.seller_erased_at) throw Error();
      if (response.status === 202 && result.status === 'worker_pending' && result.worker_confirmed === false) {
        return closeDelivery('Access ended. The seller’s copy is gone. Worker deletion is still pending.', true);
      }
      if (response.status !== 200 || result.status !== 'erased' || result.worker_confirmed !== true) throw Error();
      closeDelivery('Test report deleted. Accounting receipts and any saved files remain.');
    } catch (error) {
      if (error === gone) return closeDelivery(expired);
      closeDelivery('Deletion is unconfirmed. Check again with the original order.', true);
    } finally {
      ticket.busy = false;
    }
  };
  // Explicit opt-in only. The buyer receives the installed client's existing
  // order-file format. No URL parameter, cookie or browser storage holds it.
  saveConfirm.onchange = () => { save.disabled = !saveConfirm.checked; };
  save.onclick = () => {
    if (!fileAccess || !ticket || ticket.busy || ticket.readOnly || handoff.hidden ||
        !saveConfirm.checked || !ticket.digest || ticket.order.state !== 'reconciled') return;
    const data = {origin:location.origin, order_id:ticket.order.order_id, buyer_proof:ticket.proof};
    const link = document.createElement('a');
    link.download = 'verification-order.json';
    link.href = URL.createObjectURL(new Blob([JSON.stringify(data)], {type:'application/json'}));
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    saveConfirm.checked = false;
    save.disabled = true;
  };

  fileReader.onchange = () => {
    reopenButton.disabled = fileReader.files.length !== 1;
    element('reopen-status').textContent = '';
  };
  reopenButton.onclick = async () => {
    if (!fileAccess || reopen.hidden || reopening || ticket || fileReader.files.length !== 1) return;
    const status = element('reopen-status');
    reopening = refresh.disabled = fileReader.disabled = reopenButton.disabled = true;
    const prior = form.hidden;
    form.hidden = true;
    status.textContent = 'Looking up the existing test report…';
    try {
      const file = fileReader.files[0];
      if (!file.size || file.size > 1024) throw Error();
      const raw = (await file.text()).trim();
      const saved = JSON.parse(raw);
      if (raw !== JSON.stringify(saved) || Object.keys(saved).sort().join() !== 'buyer_proof,order_id,origin' ||
          saved.origin !== location.origin || typeof saved.order_id !== 'string' || !uuid.test(saved.order_id) ||
          typeof saved.buyer_proof !== 'string' || !/^[0-9a-f]{64}$/.test(saved.buyer_proof)) throw Error();
      const existing = {readOnly:true, proof:saved.buyer_proof};
      const response = await request('/' + saved.order_id, 'GET', existing);
      const record = await response.json();
      if (record.order_id !== saved.order_id || record.state !== 'reconciled' ||
          !['fixture://healthy', 'fixture://broken'].includes(record.job_input?.url)) throw Error();
      existing.amount = record.amount_minor;
      existing.body = {door:'browser', job_input:{url:record.job_input.url}};
      recordOrder(existing, record);
      await download(existing);
      ticket = existing;
      ticket.proof = '';
      reopen.hidden = refresh.hidden = true;
      available.textContent = 'Saved test order · Read only';
      reportMessage('Report reopened. Verified SHA-256 ' + ticket.digest);
    } catch (error) {
      form.hidden = prior;
      status.textContent = error === gone ? expired : 'Unable to open this file. Use the original private order file on the same checkout.';
    } finally {
      fileReader.value = '';
      reopening = refresh.disabled = fileReader.disabled = false;
    }
  };
  resume.onclick = run;
  refresh.onclick = update;
  void update();
}
