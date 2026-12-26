import { test } from 'node:test';
import assert from 'node:assert/strict';
import { linkSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { checkTelemetryCoverageFile, coverageMatrixDigest, evaluateTelemetryCoverage, parseNativeProfileRoster, readCatalogSignalIds, readMetricContractSignalDefinitions, readNativeProfileIds, REQUIRED_TRANSITIONS, REQUIRED_CONSUMERS, sha256, validateSignalDefinitions } from './telemetry-coverage.mjs';
import { combinedMachineReplay, incidentCorpus } from './incident-corpus.mjs';

const repositoryRoot = resolve(fileURLToPath(new URL('../../../../', import.meta.url)));
const healthFromLevel = level => ({ normal: 'unknown', clear: 'unknown', warning: 'incident', critical: 'incident', unknown: 'unknown' })[level];
const validCorpusSummary = build => ({
  schema: 'system-monitor.dti7.corpus-run/v1', build,
  results: [
    ...incidentCorpus.map(item => ({ id: item.id, observed_outcomes: [healthFromLevel(item.expected.level)] })),
    { id: combinedMachineReplay.id, observed_outcomes: combinedMachineReplay.expected.outcomes },
  ],
});
const evaluatorOptions = {
  authoritativeSignalIds: ['usage_percent'], authoritativeNativeProfileIds: ['linux-amd64'], verifyEvidence: () => true, verifyReview: () => true,
  // Unit harness only: production has no identity-backed reviewer receipt provider yet.
  // Unit harness simulates an external trusted receipt verifier. The file
  // checker intentionally has no such provider and therefore fails closed.
  verifyTrustedProvenance: () => true,
  readCorpusSummary: () => validCorpusSummary('sha256:fixture-build'),
};

const validMatrix = () => ({
  schema_version: 2,
  build: `sha256:${'a'.repeat(64)}`,
  build_artifact: { kind: 'build', root: 'artifact', path: 'candidate.tar', sha256: 'a'.repeat(64) },
  author_id: 'author-a',
  review: { status: 'accepted', independent: true, reviewer_id: 'reviewer-b', receipt: { root: 'artifact', path: 'review.json', sha256: 'a'.repeat(64) } },
  catalog_signal_ids: ['usage_percent'],
  signals: [{ id: 'usage_percent' }],
  transitions: REQUIRED_TRANSITIONS.map(id => ({ id })),
  consumers: REQUIRED_CONSUMERS.map(id => ({ id })),
  coverage_cells: REQUIRED_TRANSITIONS.flatMap((transition, ti) => REQUIRED_CONSUMERS.map((consumer, ci) => ({
    id: `usage_percent|${transition}|${consumer}`, signal: 'usage_percent', transition, consumer,
    disposition: ti === 0 && ci === 0 ? 'required' : 'excluded',
    ...(ti === 0 && ci === 0 ? {} : { reason: 'Fixture exclusion for a focused structural checker test' }),
    evidence: [{ kind: 'history', root: 'repository', path: 'scenarios/system-monitor/ui/src/features/monitoring/hooks/useMetricHistory.test.ts', sha256: 'b'.repeat(64), scope: 'fixture reference only; not product qualification', independent: true }],
  }))),
  native_profiles: [{ id: 'linux-amd64', os: 'Linux', arch: 'amd64', disposition: 'excluded', reason: 'No named native host receipt in this review', evidence: { kind: 'independent', root: 'repository', path: 'scenarios/system-monitor/docs/reference/platform-capabilities.md', sha256: 'c'.repeat(64) } }],
  false_healthy: { evidence: { root: 'artifact', path: 'corpus-summary.json', sha256: 'd'.repeat(64) } },
});

test('excluding most tuples cannot pass as comprehensive coverage', () => {
  const result = evaluateTelemetryCoverage(validMatrix(), evaluatorOptions);
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(failure => failure.kind === 'coverage_exclusions_present'));
  assert.equal(result.summary.mandatory_cells.count, 1);
  assert.equal(result.summary.excluded_cells.count, REQUIRED_TRANSITIONS.length * REQUIRED_CONSUMERS.length - 1);
  assert.match(result.summary.mandatory_cells.sha256, /^[a-f0-9]{64}$/);
});

test('missing mandatory evidence, catalog signals, review, or profile disposition fails closed', () => {
  const matrix = validMatrix();
  matrix.catalog_signal_ids.push('gpu.usage');
  matrix.coverage_cells[0].evidence = [];
  matrix.review.independent = false;
  matrix.native_profiles[0].disposition = 'pending';
  const result = evaluateTelemetryCoverage(matrix, evaluatorOptions);
  assert.equal(result.status, 'fail');
  for (const kind of ['signal_missing', 'cell_evidence_missing', 'coverage_incomplete', 'review_missing', 'native_profile_unresolved']) {
    assert.ok(result.failures.some(failure => failure.kind === kind), `${kind} is required`);
  }
  assert.equal(result.summary.all_required_cells_evidenced, false);
});

test('false-healthy outcomes and malformed evidence cannot pass', () => {
  const matrix = validMatrix();
  const summary = validCorpusSummary(matrix.build);
  summary.results.find(row => row.id === incidentCorpus.find(item => item.expected.level === 'critical').id).observed_outcomes = ['healthy'];
  matrix.coverage_cells[0].evidence = [{ kind: 'synthetic', path: 'fixture.json', scope: 'scenario input only', independent: false }];
  const result = evaluateTelemetryCoverage(matrix, { ...evaluatorOptions, readCorpusSummary: () => summary });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(failure => failure.kind === 'false_healthy_outcome'));
  assert.ok(result.failures.some(failure => failure.kind === 'cell_evidence_invalid'));
});

test('false-healthy count is computed from canonical corpus outcomes', () => {
  const matrix = validMatrix();
  const summary = validCorpusSummary(matrix.build);
  summary.results.find(row => row.id === incidentCorpus.find(item => item.expected.level === 'critical').id).observed_outcomes = ['healthy'];
  const result = evaluateTelemetryCoverage(matrix, { ...evaluatorOptions, readCorpusSummary: () => summary });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(failure => failure.kind === 'false_healthy_outcome'));
  assert.equal(result.summary.false_healthy_count, 1);
});

test('every mandatory cell needs an independent evidence reference', () => {
  const matrix = validMatrix();
  matrix.coverage_cells[0].evidence[0].independent = false;
  const result = evaluateTelemetryCoverage(matrix, evaluatorOptions);
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(failure => failure.kind === 'cell_evidence_invalid'));
  assert.ok(result.failures.some(failure => failure.kind === 'coverage_incomplete'));
});

test('cell identity must encode the declared signal, transition, and consumer', () => {
  const matrix = validMatrix();
  matrix.coverage_cells[0].id = 'usage_percent|unsupported|alerts';
  const result = evaluateTelemetryCoverage(matrix, evaluatorOptions);
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(failure => failure.kind === 'cell_id_mismatch'));
});

test('matrix cannot omit required lifecycle or consumer dimensions or a cell disposition', () => {
  const matrix = validMatrix();
  matrix.transitions = matrix.transitions.filter(row => row.id !== 'legacy_data');
  matrix.consumers = matrix.consumers.filter(row => row.id !== 'reports');
  matrix.coverage_cells = matrix.coverage_cells.filter(row => row.id !== 'usage_percent|legacy_data|reports');
  const result = evaluateTelemetryCoverage(matrix, evaluatorOptions);
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(failure => failure.kind === 'transitions_omitted'));
  assert.ok(result.failures.some(failure => failure.kind === 'consumers_omitted'));
  assert.ok(result.failures.some(failure => failure.kind === 'coverage_disposition_missing'));
});

test('an unreviewed draft cannot be presented as a passing matrix', () => {
  const matrix = validMatrix();
  matrix.review.status = 'draft';
  assert.equal(evaluateTelemetryCoverage(matrix, evaluatorOptions).status, 'fail');
});

test('digest-bound JSON cannot prove reviewer identity without a trusted provider', () => {
  const result = evaluateTelemetryCoverage(validMatrix(), { ...evaluatorOptions, verifyTrustedProvenance: undefined });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(failure => failure.kind === 'review_provenance_unverified'));
  assert.equal(result.summary.review_provenance, 'unverified');
});

test('trusted provenance provider errors fail closed', () => {
  const result = evaluateTelemetryCoverage(validMatrix(), {
    ...evaluatorOptions,
    verifyTrustedProvenance: () => { throw new Error('identity source unavailable'); },
  });
  assert.equal(result.status, 'fail');
  assert.ok(result.failures.some(failure => failure.kind === 'review_provenance_unverified'));
  assert.equal(result.summary.review_provenance, 'unverified');
});

test('native matrix must account for every platform roster slot', () => {
  const matrix = validMatrix();
  const result = evaluateTelemetryCoverage(matrix, {
    ...evaluatorOptions,
    authoritativeNativeProfileIds: ['linux-amd64', 'linux-arm64', 'macos-amd64', 'macos-arm64', 'windows-amd64'],
  });
  assert.equal(result.status, 'fail');
  assert.equal(result.failures.filter(failure => failure.kind === 'native_profile_omitted').length, 4);
});

test('native profile identity must agree with its roster id', () => {
  const matrix = validMatrix();
  matrix.native_profiles[0].os = 'Windows';
  const result = evaluateTelemetryCoverage(matrix, evaluatorOptions);
  assert.ok(result.failures.some(failure => failure.kind === 'native_profile_identity_mismatch'));
});

test('a build label must be the digest of the evidenced product artifact', () => {
  const matrix = validMatrix();
  matrix.build = `sha256:${'b'.repeat(64)}`;
  const result = evaluateTelemetryCoverage(matrix, evaluatorOptions);
  assert.ok(result.failures.some(failure => failure.kind === 'build_artifact_mismatch'));
});

test('native roster parsing rejects silently ignored and duplicate profile rows', () => {
  const capabilities = readFileSync(join(repositoryRoot, 'scenarios/system-monitor/docs/reference/platform-capabilities.md'), 'utf8');
  const unknown = capabilities.replace('| Linux amd64 |', '| FreeBSD riscv64 | unknown | no |\n| Linux amd64 |');
  assert.throws(() => parseNativeProfileRoster(unknown), /unrecognized profile slot/);
  const marker = '## Native qualification roster';
  const [prefix, section] = capabilities.split(marker);
  const roster = `${prefix}${marker}${section.replace('| Windows amd64 |', '| Linux amd64 | duplicate | no |\n| Windows amd64 |')}`;
  assert.throws(() => parseNativeProfileRoster(roster), /repeats a profile slot/);
});

test('canonical signal definitions distinguish duplicate field names by domain', () => {
  const definitions = readMetricContractSignalDefinitions(repositoryRoot);
  const usage = definitions.filter(signal => signal.catalog_key === 'usage_percent');
  assert.deepEqual(usage.map(signal => signal.id).sort(), ['cpu.usage_percent', 'memory.usage_percent']);
  assert.equal(new Set(definitions.map(signal => signal.id)).size, definitions.length);
  assert.equal(new Set(definitions.map(signal => signal.catalog_key)).size, readCatalogSignalIds(repositoryRoot).length);
});

test('typed signal gate rejects platform source drift even when catalog keys match', () => {
  const definitions = readMetricContractSignalDefinitions(repositoryRoot);
  const rows = structuredClone(definitions);
  rows.find(signal => signal.id === 'network.bandwidth_in_mbps').source_by_platform.linux = 'GetIfTable2Ex';
  const failures = validateSignalDefinitions(rows, definitions, readCatalogSignalIds(repositoryRoot));
  assert.ok(failures.some(failure => failure.kind === 'signal_source_mismatch' && failure.signalId === 'network.bandwidth_in_mbps'));
  assert.ok(!failures.some(failure => failure.kind === 'signal_definition_missing'));
});

test('coverage file check writes the exact required/evidenced sets and fails incomplete matrices', () => {
  const dir = mkdtempSync(join(tmpdir(), 'system-monitor-dti7-'));
  try {
    const matrixPath = join(dir, 'coverage-matrix.json');
    const summaryPath = join(dir, 'summary.json');
    const matrix = validMatrix();
    matrix.coverage_cells.find(cell => cell.disposition === 'required').evidence = [];
    writeFileSync(matrixPath, JSON.stringify(matrix));
    const result = checkTelemetryCoverageFile({ inputPath: matrixPath, outputPath: summaryPath, repositoryRoot });
    assert.equal(result.status, 'fail');
    const summary = JSON.parse(readFileSync(summaryPath, 'utf8'));
    assert.equal(summary.summary.mandatory_cells.count, 1);
    assert.equal(summary.summary.evidenced_cells.count, 0);
    assert.match(summary.summary.mandatory_cells.sha256, /^[a-f0-9]{64}$/);
    assert.equal(summary.summary.false_healthy_count, null);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('coverage file check refuses to overwrite its source matrix', () => {
  const dir = mkdtempSync(join(tmpdir(), 'system-monitor-dti7-overwrite-'));
  try {
    const matrixPath = join(dir, 'coverage-matrix.json');
    const bytes = JSON.stringify(validMatrix());
    writeFileSync(matrixPath, bytes);
    const result = checkTelemetryCoverageFile({ inputPath: matrixPath, outputPath: matrixPath, repositoryRoot });
    assert.equal(result.status, 'fail');
    assert.ok(result.failures.some(failure => failure.kind === 'output_overwrites_input'));
    assert.equal(readFileSync(matrixPath, 'utf8'), bytes);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('coverage file check refuses hard-link and symlink aliases of the matrix', () => {
  const dir = mkdtempSync(join(tmpdir(), 'system-monitor-dti7-alias-'));
  try {
    const matrixPath = join(dir, 'coverage-matrix.json');
    const bytes = JSON.stringify(validMatrix());
    writeFileSync(matrixPath, bytes);
    const hardLink = join(dir, 'matrix-hardlink.json');
    const symbolicLink = join(dir, 'matrix-symlink.json');
    linkSync(matrixPath, hardLink);
    symlinkSync(matrixPath, symbolicLink);
    for (const alias of [hardLink, symbolicLink]) {
      const result = checkTelemetryCoverageFile({ inputPath: matrixPath, outputPath: alias, repositoryRoot });
      assert.ok(result.failures.some(failure => failure.kind === 'output_overwrites_input'));
      assert.equal(readFileSync(matrixPath, 'utf8'), bytes);
    }
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test('coverage file check rejects self-asserted reviewer identity after verifying all artifact bindings', () => {
  const dir = mkdtempSync(join(tmpdir(), 'system-monitor-dti7-valid-'));
  try {
    const catalogIds = readCatalogSignalIds(repositoryRoot);
    const definitions = readMetricContractSignalDefinitions(repositoryRoot);
    const nativeProfileIds = readNativeProfileIds(repositoryRoot);
    const matrix = validMatrix();
    matrix.catalog_signal_ids = catalogIds;
    matrix.signals = definitions;
    const writeArtifact = (name, bytes) => {
      writeFileSync(join(dir, name), bytes);
      return { root: 'artifact', path: name, sha256: sha256(bytes) };
    };
    const buildBytes = Buffer.from('exact product build artifact fixture');
    const buildReference = writeArtifact('candidate.tar', buildBytes);
    matrix.build = `sha256:${buildReference.sha256}`;
    matrix.build_artifact = { kind: 'build', ...buildReference };
    const historyEvidence = {
      kind: 'history', ...writeArtifact('history-proof.txt', 'independent assertion fixture'),
      scope: 'unit fixture', independent: true,
    };
    matrix.coverage_cells = definitions.flatMap(signal => REQUIRED_TRANSITIONS.flatMap((transition, ti) => REQUIRED_CONSUMERS.map((consumer, ci) => ({
      id: `${signal.id}|${transition}|${consumer}`, signal: signal.id, transition, consumer,
      disposition: 'required',
      evidence: [{ ...historyEvidence, scope: 'fixture reference only; not product qualification' }],
    }))));
    const platformReceipt = {
      kind: 'independent', root: 'repository', path: 'scenarios/system-monitor/docs/reference/platform-capabilities.md',
      sha256: sha256(readFileSync(join(repositoryRoot, 'scenarios/system-monitor/docs/reference/platform-capabilities.md'))),
    };
    matrix.native_profiles = nativeProfileIds.map(id => ({
      id, os: id.split('-')[0], arch: id.split('-').at(-1), disposition: 'excluded',
      reason: 'No named native host receipt in this review', evidence: platformReceipt,
    }));
    matrix.false_healthy.evidence = writeArtifact('corpus-summary.json', JSON.stringify(validCorpusSummary(matrix.build)));
    const reviewPayload = {
      decision: 'accept', reviewer_id: matrix.review.reviewer_id, build: matrix.build,
      matrix_sha256: coverageMatrixDigest(matrix),
    };
    const reviewBytes = JSON.stringify(reviewPayload);
    matrix.review.receipt = writeArtifact('review.json', reviewBytes);
    const matrixPath = join(dir, 'coverage-matrix.json');
    const summaryPath = join(dir, 'summary.json');
    writeFileSync(matrixPath, JSON.stringify(matrix));
    const result = checkTelemetryCoverageFile({ inputPath: matrixPath, outputPath: summaryPath, repositoryRoot });
    assert.equal(result.status, 'fail');
    assert.ok(result.failures.some(failure => failure.kind === 'review_provenance_unverified'));
    assert.ok(result.failures.some(failure => failure.kind === 'build_provenance_unverified'));
    assert.ok(result.failures.some(failure => failure.kind === 'cell_evidence_provenance_unverified'));
    assert.ok(result.failures.some(failure => failure.kind === 'native_provenance_unverified'));
    assert.ok(result.failures.some(failure => failure.kind === 'corpus_provenance_unverified'));
    const summary = JSON.parse(readFileSync(summaryPath, 'utf8'));
    assert.equal(summary.summary.all_required_cells_evidenced, false);
    assert.equal(summary.summary.review_provenance, 'unverified');
    assert.equal(summary.summary.false_healthy_count, null);

    matrix.coverage_cells[0].evidence[0].sha256 = '0'.repeat(64);
    writeFileSync(matrixPath, JSON.stringify(matrix));
    const tampered = checkTelemetryCoverageFile({ inputPath: matrixPath, repositoryRoot });
    assert.equal(tampered.status, 'fail');
    assert.ok(tampered.failures.some(failure => failure.kind.startsWith('cell_evidence_') && failure.kind.endsWith('_unverified')));

    matrix.coverage_cells[0].evidence[0].path = 'missing-evidence.txt';
    writeFileSync(matrixPath, JSON.stringify(matrix));
    const missing = checkTelemetryCoverageFile({ inputPath: matrixPath, repositoryRoot });
    assert.equal(missing.status, 'fail');
    assert.ok(missing.failures.some(failure => failure.kind.startsWith('cell_evidence_') && failure.kind.endsWith('_unverified')));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
