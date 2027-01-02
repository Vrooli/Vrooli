import test from 'node:test';
import assert from 'node:assert/strict';
import { generatePassword, isGeneratedPassword, fillNewPassword } from './generator.js';

test('password defaults to 24 characters and supports the entire slider range', () => {
  assert.equal(generatePassword().length, 24);
  for (let length = 12; length <= 48; length++) {
    const password = generatePassword(length);
    assert.equal(password.length, length);
    assert.ok(isGeneratedPassword(password));
  }
});

test('regeneration draws fresh random bytes and maps them to 64 distinct symbols', (t) => {
  let start = 0;
  t.mock.method(crypto, 'getRandomValues', (bytes) => bytes.map(() => start++));
  const first = generatePassword(32);
  const second = generatePassword(32);
  assert.equal(new Set(first + second).size, 64);
});

test('invalid lengths and malformed fill requests are rejected', () => {
  for (const value of [11, 49, 24.5, NaN, '24']) {
    assert.throws(() => generatePassword(value), RangeError);
  }
  for (const value of [undefined, null, {}, 'x'.repeat(11), 'x'.repeat(49), ' '.repeat(24)]) {
    assert.equal(isGeneratedPassword(value), false);
  }
});

test('local generator fills only a new field on the original document without vault or submit', async () => {
  const target = { origin: 'https://example.test', tabId: 42 };
  const tab = { id: 42, url: target.origin + '/create' };
  const password = generatePassword();
  const form = { documentId: 'form', fields: ['new'], hasPassword: false };
  const writes = [];
  let changed = false;
  const browser = {
    scripting: { executeScript: async () => [{ documentId: 'doc' }] },
    tabs: {
      query: async () => [tab],
      sendMessage: async (id, message, options) => {
        assert.equal(id, 42);
        assert.deepEqual(options, { documentId: 'doc' });
        if (message.type === 'DISCOVER') {
          if (changed) tab.id = 43;
          return form;
        }
        writes.push(message);
        return { filled: true };
      },
    },
  };
  const fill = () => fillNewPassword(browser, target, password);
  await fill();
  assert.deepEqual(writes, [{ type: 'APPLY', origin: target.origin, documentId: 'form',
    values: { new: password }, signIn: false, emptyOnly: true }]);
  form.hasPassword = true;
  await assert.rejects(fill, /empty/);
  form.hasPassword = false;
  form.fields = ['password'];
  await assert.rejects(fill, /empty/);
  form.fields = ['new'];
  changed = true;
  await assert.rejects(fill, /changed/);
  tab.id = 42;
  tab.url = 'https://other.test/';
  await assert.rejects(fill, /changed/);
  assert.equal(writes.length, 1);
});
