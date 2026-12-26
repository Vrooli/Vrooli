import test from 'node:test';
import assert from 'node:assert/strict';
import { generatePassword, isGeneratedPassword } from './generator.js';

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
