import test from 'node:test';
import assert from 'node:assert/strict';
import { renderAsk, summary } from './request.js';
import { renderAgents } from './agents.js';

test('the request list preserves signed decimal text, currency and purpose', () => {
  const payment = (amount, currency) =>
    summary({ kind: 'money', proposal: { purpose: 'Refund', amount, currency } });
  assert.equal(payment('38.00', 'USD'), 'Refund · $38.00 USD');
  assert.equal(payment('123456789012345.123456', 'EUR'), 'Refund · 123456789012345.123456 EUR');
});

test('a human step distinguishes taking over from giving control back', () => {
  assert.equal(summary({ kind: 'hands', status: 'pending' }), 'Needs your hands');
  assert.equal(summary({ kind: 'hands', status: 'owner_turn' }), 'Your turn');
});

function popup() {
  const el = (tag, text, cls) => ({
    tag,
    text,
    cls,
    children: [],
    append(...nodes) {
      this.children.push(...nodes);
    },
    querySelectorAll() {
      return [];
    },
  });
  const buttons = new Map();
  const proof = { value: 'proof' };
  return {
    el,
    buttons,
    proof,
    main: el('main'),
    notice: {},
    input: () => proof,
    banner: (...args) => el('div', args),
    say() {},
    button(label, action, cls) {
      buttons.set(label, action);
      return el('button', label, cls);
    },
    act: (type, payload) => [type, payload],
  };
}

const request = {
  requested_by: 'Echo',
  id: 'a',
  request_digest: 'signed',
  reason: 'Check inbox',
  places: [{ item_id: 'mail', operation: 'use' }],
};
const items = [{ item_id: 'mail', name: 'Mail', uri: 'https://mail.example', username: 'alex' }];

test('review shows account and binds approval to this request, clearing proof', () => {
  const ui = popup();
  renderAsk(request, { items }, ui);
  const scope = ui.main.children.find((node) => node.cls === 'note');
  assert.equal(scope.children[1].text, 'https://mail.example · alex');
  assert.deepEqual(ui.buttons.get('Yes, for this job')(), [
    'DECIDE',
    {
      id: 'a',
      digest: 'signed',
      yes: true,
      returning: false,
      passphrase: 'proof',
    },
  ]);
  assert.equal(ui.proof.value, '');
});

test('sensitive, unknown and rolling requests can be declined but require full review for approval', () => {
  for (const changes of [
    { rolling: true },
    { places: [{ item_id: 'other' }] },
    { places: [{ ...request.places[0], sensitive: true }] },
  ]) {
    const ui = popup();
    renderAsk({ ...request, ...changes }, { items }, ui);
    assert.equal(ui.buttons.has('Yes, for this job'), false);
    assert.equal(ui.buttons.get('Decline')()[1].yes, false);
  }
});

test('Device Control actions follow the current driver and grant', () => {
  for (const driver of ['driving', 'paused']) {
    const ui = popup();
    renderAgents({ asks: [], items, access: [{ actor: 'Echo', driver, id: 'session', item: 'mail' }] }, ui);
    if (driver === 'driving') {
      assert.deepEqual(ui.buttons.get('Pause Echo')(), ['PAUSE', { id: 'session' }]);
    } else {
      assert.deepEqual(ui.buttons.get('Give control back to Echo')(), [
        'RESUME',
        { id: 'session', passphrase: 'proof' },
      ]);
      assert.equal(ui.proof.value, '');
    }
    assert.deepEqual(ui.buttons.get('Everyone out')(), ['EXIT', {}]);
  }
});
