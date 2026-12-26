import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {fileURLToPath} from 'node:url';
import {basename, join} from 'node:path';
import test from 'node:test';
import {generate, loadSources, project} from './sync-verification-offer.mjs';

const source = loadSources();

test('the public verification page, guide, samples and discovery files match one staged offer', () => {
  const {manifest, publicPlugin} = project(source);
  const surfaces = source.record.surfaces;
  const quote = manifest.seller_quote;
  assert.equal(quote.method, 'GET');
  assert.equal(quote.path, manifest.checkout.availability);
  assert.equal(quote.command, publicPlugin.executable);
  assert.deepEqual(quote.args, ['--service', '--service-origin', '${SELLER}', '--ready']);
  assert.deepEqual([quote.mcp_tool], publicPlugin.service.quote_only);
  assert(quote.unset_env.includes('DEVICE_CONTROL_VERIFICATION_ORDER_FILE'));
  assert.equal(quote.authorizes_payment, false);
  assert.equal(quote.reserves_capacity, false);
  assert.equal(manifest.checkout.live, false);
  assert.equal(manifest.checkout.mode, 'sandbox');
  assert.deepEqual(manifest.proposed_price, surfaces.page.proposed_price);
  assert.equal(manifest.delivery.failure, surfaces.checkout.refund_rule);
  assert.equal(manifest.delivery.retrieval_hours, 24);
  assert.equal(manifest.delivery.retrieval_starts, 'seller_reconciliation');
  assert.equal(manifest.delivery.removal.method, 'DELETE');
  assert.equal(manifest.delivery.removal.path, '/api/v1/service-orders/{order_id}/result');
  assert.equal(publicPlugin.service.public_checkout, false);
  assert.equal(publicPlugin.release.status, 'awaiting_public_release');
  assert.equal(publicPlugin.release.role, 'website-verification-client');
  assert.equal(publicPlugin.disposition, 'free-discovery-only');
  assert(!('checkout_path' in publicPlugin));
  assert(!('download_url' in publicPlugin.release));
  const docs = generate(source);
  assert.equal(docs.size, 9);
  for (const [path, expected] of docs) {
    assert(readFileSync(path).equals(Buffer.from(expected)), 'stale file '+path);
    if (['index.html','llms.txt'].includes(basename(path))) {
      assert(expected.includes('$1.00 USD'));
      assert(!expected.includes('verified_private_rehearsal'));
    }
  }
});

test('fail closed on authority, pricing, bounded input or plugin drift', () => {
  for (const [name, change] of Object.entries({
    publication: s => { s.page.publication_state = 'published'; },
    billing: s => { s.checkout.mode = 'live'; },
    window: s => { s.page.retrieval_hours = s.checkout.retrieval_hours = 168; },
    headerRetention: s => { s.openapi.paths['/api/v1/service-orders/offer'].get.responses['200'].headers['X-Verification-Retention-Hours'].schema.const++; },
    checkoutRetention: s => { s.checkout.retrieval_hours++; },
    revoke: s => { delete s.openapi.paths['/api/v1/service-orders/{order_id}/result'].delete; },
    capture: s => { s.checkout.capture_when = 'before-execution'; },
    payment: s => { s.checkout.payment_mode = 'capture'; },
    checkout: s => { s.page.checkout_path = 'https://other.invalid/'; },
    pricing: s => { s.page.proposed_price.amount_minor += 1; },
    rights: s => { s.page.legal_status = 'failed'; },
    operator: s => { s.page.operator_approval = 'approved'; },
    discovery: s => { s.plugin.checkout_path = '/buy'; },
    plugin: s => { s.plugin.disposition = 'sale'; },
    target: s => { s.mcp.input_schema.properties.url.maxLength = 99999; },
    release: (_, plugin) => { plugin.mcp.args = ['--public']; },
    command: (_, plugin) => { plugin.mcp.command = 'https://unknown.invalid/tool'; },
    sample: (_, __, record) => { record.sample += 'Unreviewed content'; },
  })) {
    const copy = structuredClone(source);
    change(copy.record.surfaces, copy.plugin, copy.record);
    assert.throws(() => project(copy), assert.AssertionError, name);
  }
});

test('a verifier or key from inside the incoming package is never trusted', t => {
  const root = mkdtempSync(join(tmpdir(), 'verification-trust-'));
  t.after(() => rmSync(root,{recursive:true,force:true}));
  const incoming = join(root,'incoming');
  mkdirSync(incoming);
  const marker = join(root,'executed');
  const trusted = join(root,'verifier');
  const nested = join(incoming,'unexpected');
  const linked = join(root,'linked');
  for (const file of [nested,trusted]) {
    writeFileSync(file, '#!/bin/sh\n: > '+JSON.stringify(marker)+'\nexit 1\n',{mode:0o700});
  }
  symlinkSync(nested, linked);
  const script = fileURLToPath(new URL('./verify-client-discovery.mjs', import.meta.url));
  for (const [verifier,key,flag] of [[linked,trusted,'verifier'],[trusted,linked,'public-key']]) {
    const proc = spawnSync(process.execPath,[script,'--dir',incoming,'--verifier',verifier,'--public-key',key,
      '--key-id','outside','--sha256','3'.repeat(64)],{env:{},encoding:'utf8'});
    assert.equal(proc.status,1);
    assert(proc.stderr.includes('keep --'+flag+' outside the incoming release'));
    assert(!existsSync(marker));
  }
});
