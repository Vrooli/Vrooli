#!/usr/bin/env node
// Build the two human documents and discovery files from the validated,
// versioned Offer Desk proposal. The script has no release or billing authority.
import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {readFileSync, writeFileSync} from 'node:fs';
import {resolve, relative} from 'node:path';
import {fileURLToPath} from 'node:url';

const suite = fileURLToPath(new URL('..', import.meta.url));
const publicDir = resolve(suite, 'ui/public');
const offer = 'website-verification';
const landing = '/services/' + offer + '/';
const service = resolve(publicDir, '.' + landing);
const read = path => readFileSync(path, 'utf8');
const digest = text => createHash('sha256').update(text).digest('hex');
const json = value => JSON.stringify(value, null, 2) + '\n';
const escape = value => String(value).replace(/[&<>"']/g, key =>
  ({'&':'&amp;', '<':'&lt;', '>':'&gt;', '"':'&quot;', "'":'&#39;'})[key]);

export function loadSources() {
  const id = ['-id', offer, '-version', '1'];
  const data = execFileSync('go', ['run', '-mod=readonly', './cmd/project-service-offer', ...id], {
    cwd: resolve(suite, '../offer-desk/api'), env:{...process.env, GOWORK:'off'}, encoding:'utf8',
  });
  const {plugin} = JSON.parse(read(resolve(suite, '../device-control/.vrooli/service.json')));
  return {record:JSON.parse(data), plugin};
}

// A changed release, SKU or sales posture requires review. Nothing in the
// static build can turn an operator proposal into a checkout or executable.
export function project({record, plugin}) {
  const {surfaces, version, delivery_format, sample, sample_sha256} = record;
  const {page, mcp, checkout, openapi} = surfaces;
  assert.equal(version, 1);
  assert.equal(page.slug, offer);
  assert.equal(page.publication_state, 'staged');
  assert.equal(page.legal_status, 'open');
  assert.equal(page.operator_approval, 'pending');
  assert.equal(page.proposed_price.currency, 'USD');
  assert(Number.isSafeInteger(page.proposed_price.amount_minor) && page.proposed_price.amount_minor > 0);
  assert.equal(checkout.offer_id, offer);
  assert.equal(page.checkout_path, landing+'#service');
  assert.equal(checkout.mode, 'test');
  assert.equal(checkout.payment_mode, 'authorize-then-capture');
  assert.equal(checkout.capture_when, 'after-delivery-verification');
  assert.equal(checkout.refund_rule, page.refund_rule);
  assert.equal(checkout.delivery_target_minutes, page.delivery_target_minutes);
  assert.equal(page.retrieval_hours, 24);
  assert.equal(checkout.retrieval_hours, page.retrieval_hours);
  assert.equal(page.free_sample_path, landing + 'sample/website-verification.md');
  assert.equal(sample_sha256, digest(sample));
  assert.equal(surfaces.plugin.disposition, 'free-discovery-only');
  assert.equal(surfaces.plugin.landing_path, landing);
  assert(!surfaces.plugin.checkout_path);
  assert.deepEqual(page.input_schema, mcp.input_schema);
  assert.equal(mcp.name, offer);
  assert.equal(plugin.slug, offer);
  assert.equal(plugin.mcp.name, mcp.name);
  assert.deepEqual(plugin.mcp.args, ['--service']);
  assert.equal(plugin.mcp.authentication, 'user_config');
  assert.equal(plugin.standalone.install_script, 'verification/install.sh');
  assert.equal(plugin.mcp.command, './verification/bin/device-control-verification');
  assert.deepEqual(plugin.standalone.runtime_binaries, [plugin.mcp.command.slice(2)]);
  assert.deepEqual(plugin.skills.map(skill => skill.name), ['verify-website']);
  const {amount_minor, currency} = page.proposed_price;
  const displayPrice = new Intl.NumberFormat('en-US', {style:'currency', currency}).format(amount_minor/100) + ' ' + currency;
  const base = '/api/v1/service-orders';
  const paths = openapi.paths;
  const result = base + '/{order_id}/result';
  assert.equal(paths[result]?.delete?.operationId, 'eraseVerification');
  assert.equal(paths[result].get.responses['200'].headers['X-Verification-Expires-At'].schema.format, 'date-time');
  for (const endpoint of ['/offer','/availability']) {
    assert.equal(paths[base+endpoint].get.responses['200'].headers['X-Verification-Retention-Hours'].schema.const, page.retrieval_hours);
  }
  const retention = 'After the seller confirms the ledger receipt, you have ' + page.retrieval_hours +
      ' hours to retrieve the test report. Delete it sooner with your buyer key. Accounting receipts and your own downloads remain.';
  const observe = Object.entries(paths).find(([,value]) => value.get?.operationId === 'verificationCapacity');
  assert.equal(observe?.[0], base + '/availability');
  const fields = observe[1].get.responses['200'].content['application/json'].schema.properties;
  const identity = {offer_id:page.slug, offer_version:version};
  for (const [key,value] of Object.entries({...identity, ...page.proposed_price, mode:'sandbox'})) {
    assert.equal(fields[key].const, value);
  }
  const doors = paths[base].post.requestBody.content['application/json'].schema.properties.door.enum;
  const schema = page.input_schema;
  const props = schema.properties;
  assert.deepEqual(props.profile.enum, ['quick', 'standard']);
  assert.deepEqual(props.interaction.required, ['click', 'expect_text']);
  const publicPlugin = {
    ...identity, disposition:surfaces.plugin.disposition, landing_page:landing,
    guide:landing + 'agents/#install', skill:plugin.skills[0].name,
    executable:plugin.mcp.command.split('/').pop(), transport:'stdio',
    private_owner:{args:[], tools:[mcp.name, mcp.name+'-result', mcp.name+'-repeat']},
    service:{
      args:plugin.mcp.args, authentication:plugin.mcp.authentication, public_checkout:false,
      discovery:'Before configuration, tools/list advertises rehearsal tools but cannot run checks. Read tools/list again after host configuration. Keep credentials out of tool arguments.',
      quote_only:[mcp.name+'-quote'],
      authorized_read_only:[mcp.name+'-quote', mcp.name+'-order', mcp.name+'-result'],
      local_rehearsal:['', '-result', '-repeat', '-quote', '-site-challenge', '-preflight', '-accept'].map(suffix => mcp.name+suffix),
    },
    release:{
      status:'awaiting_public_release', platform:{os:'linux', arch:'amd64'},
      role:'website-verification-client', archive:'client.tar.gz',
      manifest:'release-manifest.json', signature:'release-manifest.sig.json',
      verification:'Verify the detached signature and approved archive hash with an independently trusted key and verifier before extraction. A rehearsal role cannot authorize a public release.',
    },
  };
  const manifest = {
    ...identity, name:page.title, description:page.description, audience:page.audience,
    page:'./', guide:'agents/', methodology:'./#method', plugin:'agents/plugin.json',
    publication_state:page.publication_state, legal_status:page.legal_status, operator_approval:page.operator_approval,
    proposed_price:page.proposed_price,
    inputs:{
      required:schema.required, url:props.url.description,
      profiles:{quick:['1440x900'], standard:['1440x900','390x844 emulated']},
      optional:['expect_text','interaction.click and interaction.expect_text together'],
      assertion_max_characters:props.expect_text.maxLength, example:'agents/check.json', schema:'agents/input.schema.json',
    },
    limits:{
      browser_seconds:45, pages:1, read_only_button_clicks_per_viewport:1,
      delivery_target_minutes:page.delivery_target_minutes, terms:page.limits,
      exclusions:['sign-in','private networks','third-party resources','forms','physical device coverage','accessibility certification'],
    },
    delivery:{
      format:delivery_format, acceptance:page.verification_promise, privacy:page.privacy_terms, failure:page.refund_rule,
      retrieval_hours:page.retrieval_hours, retrieval_starts:'seller_reconciliation', retention, expires_at_header:'X-Verification-Expires-At',
      removal:{method:'DELETE',path:result,authorization:'buyer bearer',pending:202,confirmed:200},
    },
    sample:{
      kind:'isolated synthetic page', notes:page.free_sample_path.slice(landing.length), notes_sha256:sample_sha256,
      input:'sample/check.json', before:'sample/before/report.json', after:'sample/after/report.json', comparison:'sample/after/comparison.json',
    },
    seller_quote:{
      guide:'agents/#quote', method:'GET', path:observe[0]+'?'+new URLSearchParams(identity),
      origin:'Independently approved HTTPS seller only. No seller is configured here.',
      authentication:'none', reserves_capacity:false, authorizes_payment:false,
      command:publicPlugin.executable, args:['--service','--service-origin','${SELLER}','--ready'],
      mcp_tool:publicPlugin.service.quote_only[0],
      unset_env:['ORDER_FILE','SANDBOX_CA','SANDBOX_ORIGIN'].map(key=>'DEVICE_CONTROL_VERIFICATION_'+key),
      fields:['offer.amount_minor','offer.currency','offer.capacity.status','offer.capacity.available'],
    },
    local:{
      private_owner:true, service_fee:false, stdio_command:publicPlugin.executable, tools:publicPlugin.private_owner.tools,
      ci_exit_codes:{0:'passed',1:'defect with evidence',2:'inconclusive or unavailable'},
    },
    checkout:{
      live:false, mode:fields.mode.const, availability:observe[0]+'?'+new URLSearchParams(identity), test_doors:doors,
      site_authorization:{
        guide:'agents/#hosted', applies_to:'Hosted HTTPS rehearsal only. Private owner checks and built-in fixtures need no grant.',
        tools:[mcp.name+'-site-challenge',mcp.name+'-preflight'], scope:'One buyer and exact input. Keep the proof and session file private.',
        grant_minutes:60, admission:'Require ready preflight. The worker checks the site grant again before running. No reservation.',
      },
      access:'Only the directly mounted local rehearsal accepts a test order. Read current terms and capacity before authorizing. No funds move.',
      terms:'Review the private ZIP, report and JPEGs before acknowledging the verified SHA-256. '+page.verification_promise+' '+page.refund_rule,
    },
  };
  return {manifest, publicPlugin, schema, displayPrice, sample};
}

// Only the explicitly delimited fragments are generated. Editors own the
// surrounding story, buyer interaction, accessibility and responsive layout.
function fragment(html, name, content, count = 1) {
  const open = '<!-- offer:' + name + ' -->';
  const close = '<!-- /offer:' + name + ' -->';
  assert.equal(html.split(open).length, count + 1, 'unexpected ' + name + ' fragments');
  assert.equal(html.split(close).length, count + 1, 'missing ' + name + ' closure');
  return html.replace(new RegExp(open + '[\\s\\S]*?' + close, 'g'), () => open + content + close);
}

export function generate(input) {
  const {manifest:m, publicPlugin, schema, displayPrice:price, sample} = project(input);
  const docs = new Map();
  const generateFile = (path, contents) => docs.set(resolve(service, path), contents);
  // The public sample uses the same private report writer as fulfillment.
  // The writer validates each digest and never emits an order credential.
  const archives = JSON.parse(execFileSync('go', ['run', '-mod=readonly', './cmd/project-verification-sample'], {
    cwd:resolve(suite, 'api'), env:{...process.env, GOWORK:'off'}, encoding:'utf8',
  }));
  const before = JSON.parse(read(resolve(service, m.sample.before)));
  const after = JSON.parse(read(resolve(service, m.sample.after)));
  assert.match(before.browser, /^Chromium [0-9]+(?:\.[0-9]+){3}$/);
  assert.equal(after.browser, before.browser);
  assert.equal(before.status, 'failed');
  assert.equal(after.status, 'passed');
  m.sample.browser = before.browser;
  m.sample.downloads = {};
  for (const stage of ['before','after']) {
    const bytes = Buffer.from(archives[stage], 'base64');
    const path = 'sample/'+stage+'/report.zip';
    assert(bytes.length > 0);
    generateFile(path, bytes);
    m.sample.downloads[stage] = {path, bytes:bytes.length, sha256:digest(bytes)};
  }
  generateFile('offer.json', json(m));
  generateFile('agents/plugin.json', json(publicPlugin));
  generateFile('agents/input.schema.json', json({$schema:'https://json-schema.org/draft/2020-12/schema', ...schema}));
  generateFile(m.sample.notes, sample);
  const title = escape(m.name);
  const info = {
    '@context':'https://schema.org', '@type':'Service', name:m.name,
    serviceType:'Website verification in Chromium',
    description:m.description + ' Proposed price ' + price + ' per report. Public checkout is closed.',
    audience:{'@type':'Audience', audienceType:m.audience},
  };
  const safeJSON = JSON.stringify(info).replace(/</g, '\\u003c');
  const terms = '<data value="'+m.proposed_price.amount_minor+'" data-currency="'+m.proposed_price.currency+'" data-version="'+m.offer_version+'">'+escape(price)+'</data>';
  const homepage = read(resolve(service, 'index.html'));
  const commercial = '\n        <p><strong>' + terms + ' per report</strong> · Proposed price</p>\n' +
      '        <p>One page. Choose desktop or add mobile emulation. The browser runs for up to ' + m.limits.browser_seconds +
      ' seconds. Target delivery is ' + m.limits.delivery_target_minutes + ' minutes.</p>\n' +
      '        <p>Keep the ' + escape(m.delivery.format) + '. Review the checks and screenshots before accepting the report. ' +
      escape(m.delivery.acceptance) + '</p>\n' +
      '        <p>' + escape(m.delivery.failure) + '</p>\n' +
      '        <p>' + escape(m.delivery.retention) + '</p>\n      ';
  let html = fragment(homepage, 'terms', commercial);
  html = fragment(html, 'summary', '<span>Proposed ' + escape(price) + ' per report</span> <span>Test checkout only</span>');
  html = fragment(html, 'browser', 'Checks passed in ' + m.sample.browser.split('.')[0]);
  html = fragment(html, 'service', '<script type="application/ld+json">'+safeJSON+'</script>');
  generateFile('index.html', html);
  const q = m.seller_quote;
  const continuation = ' \\\n    ';
  const quote = [
    'env ' + q.unset_env.map(key => '-u ' + key).join(continuation),
    q.command+' '+q.args.join(' ').replace('${SELLER}', '"${SELLER:?Set the approved HTTPS seller origin}"'),
  ].join(continuation);
  const guide = fragment(read(resolve(service, 'agents/index.html')), 'quote', escape(quote));
  generateFile('agents/index.html', fragment(guide, 'proposal',
    '<p>Proposed price per report <strong>' + escape(price) + '</strong>. Public checkout is closed. ' +
    'A private owner run carries no service fee. ' + escape(m.delivery.acceptance) + ' ' + escape(m.delivery.retention) + '</p>'));
  const note = read(resolve(publicDir, 'llms.txt'));
  const section = '## Device Control website verification';
  const at = note.indexOf(section);
  assert(at >= 0 && at === note.lastIndexOf(section));
  const rest = note.slice(at + section.length);
  const end = rest.indexOf('\n## ');
  const path = input.record.surfaces.plugin.landing_path;
  const line = (label,url) => '- ['+label+']('+path+url+')';
  const body = [
    '## '+title+' (version '+m.offer_version+')','',
    '[' + m.name + ']('+path+'). '+m.description,
    'Proposed price '+price+' per report. Public checkout is closed. The included example runs free in the browser.',
    m.delivery.retention,
    'Each private order needs an authorized, anonymous page. Target delivery is '+m.limits.delivery_target_minutes+' minutes. '+m.delivery.acceptance,
    '',line('Method and exclusions', '#method'),line('Example ZIP with a failed check', m.sample.downloads.before.path),line('Before and after comparison',m.sample.comparison),
    line('Agent setup, MCP calls and CI exit codes',m.guide),line('Read an approved seller quote without a wallet',m.seller_quote.guide),line('Machine-readable offer','offer.json'),
    line('Input schema',m.inputs.schema),line('Safe local fixture input',m.inputs.example),
    line('Plugin discovery and release trust',m.plugin),'',
    'The plugin is for discovery. No public archive is available. Verify a trusted signed client before installing. Local rehearsal signatures do not authorize distribution.','',
  ].join('\n');
  docs.set(resolve(publicDir, 'llms.txt'), note.slice(0, at) + body + (end < 0 ? '' : rest.slice(end)));
  return docs;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const mode = process.argv[2] ?? '--check';
  assert(['--check','--write'].includes(mode) && process.argv.length <= 3,
    'use sync-verification-offer.mjs [--check|--write]');
  const stale = [];
  for (const [path, output] of generate(loadSources())) {
    if (mode === '--write') writeFileSync(path, output);
    else if (!readFileSync(path).equals(Buffer.from(output))) stale.push(relative(suite, path));
  }
  assert.equal(stale.length, 0, 'Offer Desk projection changed. Sync and review '+stale.join(', '));
  console.log('Verified website-verification v1 pricing, intake, public terms, guide, sample and free plugin discovery.');
}
