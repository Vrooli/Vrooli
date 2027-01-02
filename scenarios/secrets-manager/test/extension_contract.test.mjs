import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import vm from 'node:vm';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const read = (file) => readFileSync(resolve(root, 'extension', file), 'utf8');

test('unpacked build retains the registered id and starts without access to sites', (t) => {
  const temp = mkdtempSync(resolve(tmpdir(), 'extension-'));
  t.after(() => rmSync(temp, { recursive: true, force: true }));
  const output = resolve(temp, 'build');
  execFileSync(process.execPath, [resolve(root, 'test/build-extension.mjs'), output]);
  const manifest = JSON.parse(readFileSync(resolve(output, 'manifest.json')));
  const id = createHash('sha256')
    .update(Buffer.from(manifest.key, 'base64'))
    .digest('hex')
    .slice(0, 32)
    .replace(/./g, (c) => String.fromCharCode(97 + parseInt(c, 16)));
  assert.equal(id, 'glkbmfelkldgpbiogkcbagnifkiedgkb');
  assert.equal(manifest.manifest_version, 3);
  assert.ok(manifest.permissions.includes('nativeMessaging'));
  assert.ok(!manifest.host_permissions?.length);
  assert.ok(!manifest.content_scripts?.length);
  assert.equal(manifest.side_panel.default_path.split('?')[0], manifest.action.default_popup);
  for (const file of ['background.js', 'popup.js', 'content.js'])
    execFileSync(process.execPath, ['--check', resolve(root, 'extension', file)]);
});

test('the isolated page only fills visible matching fields on the bound document, never submits on fill, and clears rejected values', () => {
  let expire,
    receive,
    observe,
    submits = 0;
  const inputs = [];
  class Input {
    constructor(type, autocomplete) {
      Object.assign(this, {
        type,
        autocomplete,
        form: {
          action: 'https://bird.example/login',
          submit() {
            submits++;
          },
        },
        isConnected: true,
      });
      inputs.push(this);
    }
    checkVisibility() {
      return !this.hidden;
    }
    getBoundingClientRect() {
      return { width: 200 };
    }
    set value(v) {
      this.text = v;
    }
    get value() {
      return this.text || '';
    }
    dispatchEvent() {}
    matches() {
      return true;
    }
  }
  const password = new Input('password', 'current-password');
  const username = new Input('email', 'username');
  const code = new Input('text', 'one-time-code');
  username.form = code.form = password.form;
  const globals = {
    chrome: {
      runtime: {
        onMessage: {
          addListener(fn) {
            receive = fn;
          },
        },
        sendMessage() {},
      },
    },
    document: { querySelectorAll: () => inputs, addEventListener() {} },
    location: new URL('https://bird.example/login'),
    addEventListener() {},
    HTMLInputElement: Input,
    Element: Input,
    Event,
    URL,
    crypto,
    clearTimeout() {},
    setTimeout(fn, delay) {
      assert.equal(delay, 90000);
      expire = fn;
    },
    MutationObserver: class {
      constructor(fn) {
        observe = fn;
      }
      observe() {}
    },
  };
  globals.window = globals.top = globals;
  vm.runInNewContext(read('content.js'), globals);
  const origin = globals.location.origin;
  function send(type, options = {}) {
    let result;
    receive({ type, origin, ...options }, null, (value) => {
      result = value;
    });
    return result;
  }
  const { documentId } = send('DISCOVER');
  const values = { username: 'flower', password: 'invented', totp: '123456' };
  for (const wrong of [{ origin: 'https://other.example' }, { documentId: 'other' }]) {
    send('APPLY', { values, documentId, ...wrong });
    assert.equal(password.value, '');
  }
  password.hidden = true;
  assert.ok(send('APPLY', { values, documentId }).error);
  password.hidden = false;
  assert.ok(send('APPLY', { values, documentId }).filled);
  assert.equal(password.value, values.password);
  assert.equal(code.value, values.totp);
  assert.equal(username.value, values.username);
  assert.equal(submits, 0);
  observe([{ target: password }]);
  assert.equal(password.value, '');
  assert.equal(code.value, '');
  assert.equal(username.value, '');
  assert.ok(send('APPLY', { values, documentId }).filled);
  expire();
  assert.equal(password.value, '');
  assert.equal(code.value, '');
});
