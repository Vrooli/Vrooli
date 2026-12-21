#!/usr/bin/env node
// Produce a private release review from the same validated metadata as the
// storefront. No publication, signing or shipment. Never execute the client.
import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';
import {mkdtempSync, realpathSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {isAbsolute, join, relative, sep} from 'node:path';
import {parseArgs} from 'node:util';
import {loadSources, project} from './sync-verification-offer.mjs';

const {values:args} = parseArgs({options:{
  dir:{type:'string'}, verifier:{type:'string'}, 'key-id':{type:'string'},
  'public-key':{type:'string'}, sha256:{type:'string'}, rehearsal:{type:'boolean', default:false},
}});
for (const flag of ['dir','verifier','public-key']) {
  assert(isAbsolute(args[flag] ?? ''), 'provide absolute --'+flag+' from the release owner');
}
assert(/^[0-9a-f]{64}$/.test(args.sha256 ?? ''), 'provide the approved --sha256');
assert(args['key-id'] && (args['key-id'] === 'website-verification-ephemeral-rehearsal') === args.rehearsal,
  'key identity and release role must agree');
// Never execute or trust an artifact that came with the unverified package.
// Resolve links before comparing locations, then use those resolved paths.
args.dir = realpathSync(args.dir);
for (const flag of ['verifier','public-key']) {
  const trusted = realpathSync(args[flag]);
  assert(relative(args.dir, trusted).startsWith('..'+sep), 'keep --'+flag+' outside the incoming release');
  args[flag] = trusted;
}
const {publicPlugin} = project(loadSources());
const temp = mkdtempSync(join(tmpdir(), 'verification-discovery-'));
try {
  const out = join(temp, 'client.tar.gz');
  const verify = flags => execFileSync(args.verifier, [...(args.rehearsal ? ['--rehearsal'] : []), ...flags], {
    encoding:'utf8', cwd:temp, env:{}, maxBuffer:16*1024, timeout:30000,
  });
  verify(['--dir',args.dir,'--public-key',args['public-key'],'--key-id',args['key-id'],'--sha256',args.sha256,'--out',out]);
  // Derive the artifact from verified private bytes, never a second read of
  // the untrusted incoming directory after verification has returned.
  const envelope = JSON.parse(verify(['--prepare','--dir',temp]));
  assert.equal(envelope.schema_version, 'v1');
  assert.equal(envelope.artifacts.length, 1);
  const artifact = envelope.artifacts[0];
  const expected = publicPlugin.release;
  assert.equal(artifact.role, expected.role + (args.rehearsal ? '-rehearsal' : ''));
  assert.equal(artifact.name, expected.archive);
  assert.equal(artifact.os, expected.platform.os);
  assert.equal(artifact.arch, expected.platform.arch);
  assert.equal(artifact.sha256, args.sha256);
  assert(artifact.upstream_provenance.startsWith('scenario-to-plugin/'+publicPlugin.offer_id+'@'));
  const review = {
    ...publicPlugin, release:{
      status:args.rehearsal ? 'verified_private_rehearsal' : 'verified_pending_publication_review',
      published:false, signing_key_id:args['key-id'], artifact,
    },
  };
  process.stdout.write(JSON.stringify(review, null, 2)+'\n');
} finally {
  rmSync(temp,{recursive:true,force:true});
}
