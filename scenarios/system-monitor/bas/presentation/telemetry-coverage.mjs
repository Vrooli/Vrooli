import fs from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { combinedMachineReplay, incidentCorpus } from './incident-corpus.mjs';

const EVIDENCE_KINDS = new Set(['api', 'cli', 'collector', 'history', 'service', 'synthetic', 'ui', 'native', 'independent']);
const CATALOG_FILES = [
  'scenarios/system-monitor/api/internal/collectors/cpu_catalog.go',
  'scenarios/system-monitor/api/internal/collectors/memory_catalog.go',
  'scenarios/system-monitor/api/internal/collectors/memory_pressure_catalog.go',
  'scenarios/system-monitor/api/internal/collectors/memory_pressure.go',
  'scenarios/system-monitor/api/internal/collectors/disk_catalog.go',
  'scenarios/system-monitor/api/internal/collectors/network_catalog.go',
  'scenarios/system-monitor/api/internal/collectors/gpu_catalog.go',
  'scenarios/system-monitor/api/internal/collectors/process_catalog.go',
  'scenarios/system-monitor/api/internal/infrastructure/storage_io_catalog.go',
];
// DTI7's contract names these lifecycle transitions and durable consumers.
// Keep this inventory in the executable gate so a matrix cannot silently
// narrow its own dimensions. Applicability still requires independent review.
export const REQUIRED_TRANSITIONS = Object.freeze([
  'measured', 'measured_zero', 'failed', 'unsupported', 'stale', 'not_yet_sampled', 'invalid', 'recovery', 'legacy_data',
]);
export const REQUIRED_CONSUMERS = Object.freeze([
  'collection', 'storage', 'api_cli', 'history_charts', 'alerts', 'reports',
]);
// `normal` and `clear` are signal-local conclusions. They cannot establish
// whole-machine health from a partial diagnostic fixture, so the cohort
// outcome remains unknown unless a complete, independently judged task says
// otherwise.
const healthFromLevel = level => ({ normal: 'unknown', clear: 'unknown', warning: 'incident', critical: 'incident', unknown: 'unknown' })[level];
const EXPECTED_CORPUS_OUTCOMES = new Map([
  ...incidentCorpus.map(item => [item.id, [healthFromLevel(item.expected.level)]]),
  [combinedMachineReplay.id, combinedMachineReplay.expected.outcomes],
]);

export function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function summarizeIdSet(ids) {
  const sorted = [...ids].sort();
  return { count: sorted.length, sha256: sha256(sorted.join('\n')) };
}

function stableValue(value) {
  if (Array.isArray(value)) return value.map(stableValue);
  if (!value || typeof value !== 'object') return value;
  return Object.fromEntries(Object.keys(value).sort().map(key => [key, stableValue(value[key])]));
}

/** Digest the reviewed matrix payload without its receipt block. */
export function coverageMatrixDigest(matrix) {
  const payload = { ...matrix };
  delete payload.review;
  return sha256(JSON.stringify(stableValue(payload)));
}

/** Read the expected signal inventory from the shipped Go collector catalogs. */
export function readCatalogSignalIds(repositoryRoot) {
  const sources = CATALOG_FILES.map(relative => fs.readFileSync(path.join(repositoryRoot, relative), 'utf8'));
  const constants = new Map();
  for (const match of sources[3].matchAll(/^\s*(Signal[A-Za-z0-9_]+)\s*=\s*"([^"]+)"/gm)) constants.set(match[1], match[2]);
  const found = new Set();
  for (const [index, source] of sources.entries()) {
    if (index === 3) continue;
    for (const match of source.matchAll(/\bKey:\s*(?:"([^"]+)"|([A-Za-z_][A-Za-z0-9_]*))/g)) {
      const key = match[1] || constants.get(match[2]);
      if (!key) throw new Error(`catalog key ${match[2]} has no literal definition`);
      found.add(key);
    }
  }
  const contract = fs.readFileSync(path.join(repositoryRoot, 'scenarios/system-monitor/docs/internal/METRIC_CONTRACT.md'), 'utf8');
  const contractIds = new Set([...contract.matchAll(/^\| `?([a-z][a-z0-9_.-]*)`? \|/gm)].map(match => match[1]));
  for (const stateName of ['measured', 'failed', 'unsupported', 'stale', 'not_yet_sampled']) contractIds.delete(stateName);
  const absentFromContract = [...found].filter(id => !contractIds.has(id));
  const absentFromCode = [...contractIds].filter(id => !found.has(id));
  if (absentFromContract.length || absentFromCode.length) {
    throw new Error(`metric contract and executable catalog differ; missing in contract: ${absentFromContract.join(', ') || 'none'}; missing in code: ${absentFromCode.join(', ') || 'none'}`);
  }
  return [...found].sort();
}

const SIGNAL_DOMAIN_BY_SECTION = new Map([
  ['primary memory observation', 'memory'],
  ['network telemetry', 'network'],
  ['process snapshot signals', 'process'],
  ['cpu signal catalog', 'cpu'],
  ['memory-pressure signal catalog', 'memory-pressure'],
  ['disk signal catalog', 'disk'],
  ['gpu signal catalog', 'gpu'],
]);

const contractText = value => value.replaceAll('`', '').replace(/\s+/g, ' ').trim();

/** Read complete semantic definitions from the operator-facing metric contract. */
export function readMetricContractSignalDefinitions(repositoryRoot) {
  const contract = fs.readFileSync(path.join(repositoryRoot, 'scenarios/system-monitor/docs/internal/METRIC_CONTRACT.md'), 'utf8');
  const definitions = [];
  let section = '';
  let headers = null;
  for (const line of contract.split(/\r?\n/)) {
    if (line.startsWith('## ')) {
      section = line.slice(3).trim().toLowerCase();
      headers = null;
      continue;
    }
    if (!line.startsWith('|')) {
      headers = null;
      continue;
    }
    const cells = line.trim().replace(/^\||\|$/g, '').split('|').map(cell => cell.trim());
    if (!headers && cells[0]?.replaceAll('`', '').trim().toLowerCase() === 'signal key') {
      headers = cells.map(cell => cell.replaceAll('`', '').trim().toLowerCase());
      continue;
    }
    if (!headers || cells.length !== headers.length || cells.every(cell => /^[-:\s]+$/.test(cell))) continue;
    const row = Object.fromEntries(headers.map((header, index) => [header, cells[index] ?? '']));
    const catalogKey = contractText(row['signal key'] ?? '');
    if (!catalogKey) continue;
    const domain = SIGNAL_DOMAIN_BY_SECTION.get(section);
    if (!domain) throw new Error(`signal catalog appears under an unrecognized contract section: ${section}`);
    const required = (name) => {
      const value = row[name];
      if (typeof value !== 'string' || !value.trim()) throw new Error(`metric contract ${domain}.${catalogKey} is missing ${name}`);
      return contractText(value);
    };
    const capabilityColumn = row['required capability'] ? 'required capability' : 'capability';
    definitions.push({
      id: `${domain}.${catalogKey}`,
      domain,
      catalog_key: catalogKey,
      meaning: required('meaning'),
      kind: required('kind'),
      unit: required('unit'),
      freshness: required('freshness'),
      capability: required(capabilityColumn),
      source_by_platform: {
        linux: required('linux'),
        macos: required('macos'),
        windows: required('windows'),
      },
    });
  }
  const identities = new Set();
  for (const definition of definitions) {
    if (identities.has(definition.id)) throw new Error(`metric contract repeats domain signal ${definition.id}`);
    identities.add(definition.id);
  }
  if (definitions.length === 0) throw new Error('metric contract contains no typed signal definitions');
  return definitions;
}

export function validateSignalDefinitions(rows, canonicalDefinitions, declaredCatalogIds) {
  const failures = [];
  const fail = (kind, message, signalId) => failures.push({ kind, message, ...(signalId ? { signalId } : {}) });
  const canonicalById = new Map(canonicalDefinitions.map(definition => [definition.id, definition]));
  const expectedCatalogIds = new Set(canonicalDefinitions.map(definition => definition.catalog_key));
  const actualCatalogIds = new Set(declaredCatalogIds);
  for (const id of expectedCatalogIds) if (!actualCatalogIds.has(id)) fail('catalog_signal_missing', `Matrix omits contract signal key ${id}`);
  for (const id of actualCatalogIds) if (!expectedCatalogIds.has(id)) fail('catalog_signal_unknown', `Matrix declares unknown contract signal key ${id}`);

  const actualById = new Map();
  for (const [index, row] of (Array.isArray(rows) ? rows : []).entries()) {
    if (!row || typeof row !== 'object' || typeof row.id !== 'string') {
      fail('signal_definition_invalid', `signals[${index}] must include a stable, namespaced id`);
      continue;
    }
    if (actualById.has(row.id)) fail('signal_definition_duplicate', `Matrix repeats signal definition ${row.id}`, row.id);
    actualById.set(row.id, row);
    const expected = canonicalById.get(row.id);
    if (!expected) {
      fail('signal_definition_unknown', `Signal ${row.id} is not defined by the metric contract`, row.id);
      continue;
    }
    for (const field of ['domain', 'catalog_key', 'meaning', 'kind', 'unit', 'freshness', 'capability']) {
      if (contractText(String(row[field] ?? '')) !== expected[field]) {
        fail('signal_contract_mismatch', `${row.id} ${field} disagrees with METRIC_CONTRACT.md`, row.id);
      }
    }
    const sources = row.source_by_platform;
    for (const platform of ['linux', 'macos', 'windows']) {
      if (contractText(String(sources?.[platform] ?? '')) !== expected.source_by_platform[platform]) {
        fail('signal_source_mismatch', `${row.id} ${platform} source disagrees with METRIC_CONTRACT.md`, row.id);
      }
    }
  }
  for (const id of canonicalById.keys()) if (!actualById.has(id)) fail('signal_definition_missing', `Matrix omits typed contract signal ${id}`, id);
  return failures;
}

export function readNativeProfileIds(repositoryRoot) {
  const capabilities = fs.readFileSync(path.join(repositoryRoot, 'scenarios/system-monitor/docs/reference/platform-capabilities.md'), 'utf8');
  return parseNativeProfileRoster(capabilities);
}

export function parseNativeProfileRoster(capabilities) {
  const section = capabilities.split(/^## Native qualification roster\s*$/m)[1] || '';
  const lines = section.split('\n');
  const headerIndex = lines.findIndex(line => /^\|\s*Profile slot\s*\|/i.test(line));
  if (headerIndex < 0) throw new Error('native qualification roster has no Profile slot table');
  const ids = [];
  for (const line of lines.slice(headerIndex + 1)) {
    if (!line.trim() || !line.trimStart().startsWith('|')) break;
    if (/^\|\s*:?-{3,}/.test(line)) continue;
    const cell = line.split('|')[1]?.trim();
    if (!cell) throw new Error(`native qualification roster has an empty profile slot: ${line}`);
    const profile = /^(Linux|macOS|Windows)\s+(amd64|arm64)$/i.exec(cell);
    if (!profile) throw new Error(`native qualification roster has an unrecognized profile slot: ${cell}`);
    ids.push(`${profile[1]} ${profile[2]}`.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/-+$/g, ''));
  }
  if (ids.length === 0) throw new Error('native qualification roster has no profile slots');
  if (new Set(ids).size !== ids.length) throw new Error('native qualification roster repeats a profile slot');
  return ids.sort();
}

function createEvidenceVerifier(repositoryRoot, artifactRoot) {
  const roots = { repository: path.resolve(repositoryRoot), artifact: path.resolve(artifactRoot) };
  const resolveReference = ref => {
    if (!ref || !roots[ref.root] || typeof ref.path !== 'string' || !ref.path.trim() || path.isAbsolute(ref.path)) return null;
    const root = roots[ref.root];
    const absolute = path.resolve(root, ref.path);
    const relative = path.relative(root, absolute);
    if (!relative || relative.startsWith(`..${path.sep}`) || relative === '..' || path.isAbsolute(relative)) return null;
    try {
      const realRoot = fs.realpathSync(root);
      const realFile = fs.realpathSync(absolute);
      const realRelative = path.relative(realRoot, realFile);
      if (!realRelative || realRelative.startsWith(`..${path.sep}`) || realRelative === '..' || path.isAbsolute(realRelative)) return null;
      return realFile;
    } catch { return null; }
  };
  const readReference = ref => {
    const absolute = resolveReference(ref);
    if (!absolute || !/^[a-f0-9]{64}$/.test(ref.sha256 || '')) return null;
    try {
      const bytes = fs.readFileSync(absolute);
      return sha256(bytes) === ref.sha256 ? bytes : null;
    } catch { return null; }
  };
  return {
    verifyEvidence: ref => readReference(ref) !== null,
    readReferenceJSON: ref => {
      const bytes = readReference(ref);
      if (!bytes) return null;
      try { return JSON.parse(bytes.toString('utf8')); } catch { return null; }
    },
  };
}

function trustedProvenance(options, ref, claim, matrix) {
  if (typeof options.verifyTrustedProvenance !== 'function') return false;
  try { return options.verifyTrustedProvenance(ref, claim, matrix) === true; }
  catch { return false; }
}

/** Validate a matrix against repository catalogs and digest-bound evidence files. */
export function checkTelemetryCoverage(matrix, { repositoryRoot, artifactRoot } = {}) {
  if (!repositoryRoot || !artifactRoot) return evaluateTelemetryCoverage(matrix);
  const evidence = createEvidenceVerifier(repositoryRoot, artifactRoot);
  const reviewReceipt = evidence.readReferenceJSON(matrix?.review?.receipt);
  const verifyReview = candidate => Boolean(reviewReceipt
    && reviewReceipt.decision === 'accept'
    && reviewReceipt.reviewer_id === candidate.review?.reviewer_id
    && reviewReceipt.reviewer_id !== candidate.author_id
    && reviewReceipt.build === candidate.build
    && reviewReceipt.matrix_sha256 === coverageMatrixDigest(candidate));
  const readCorpusSummary = ref => evidence.readReferenceJSON(ref);
  try {
    const signalDefinitions = readMetricContractSignalDefinitions(repositoryRoot);
    const result = evaluateTelemetryCoverage(matrix, {
      authoritativeSignalIds: readCatalogSignalIds(repositoryRoot),
      authoritativeSignalDefinitions: signalDefinitions,
      authoritativeNativeProfileIds: readNativeProfileIds(repositoryRoot),
      verifyEvidence: evidence.verifyEvidence,
      verifyReview,
      // The file checker can verify byte digests, but no trusted producer or
      // identity service is currently wired into this local DTI7 workflow.
      readCorpusSummary,
    });
    return result;
  } catch (error) {
    return { status: 'fail', failures: [{ kind: 'catalog_read_failed', message: error.message }] };
  }
}

/** Read a matrix, write its suite summary, and return the gate result. */
export function checkTelemetryCoverageFile({ inputPath, outputPath, repositoryRoot }) {
  if (outputPath && sameFilePath(inputPath, outputPath)) {
    return {
      status: 'fail',
      failures: [{ kind: 'output_overwrites_input', message: 'Coverage summary output must not overwrite its input matrix' }],
    };
  }
  let result;
  try {
    const bytes = fs.readFileSync(inputPath);
    const matrix = JSON.parse(bytes.toString('utf8'));
    result = checkTelemetryCoverage(matrix, { repositoryRoot, artifactRoot: path.dirname(path.resolve(inputPath)) });
    result.matrix_sha256 = sha256(bytes);
    result.reviewed_payload_sha256 = coverageMatrixDigest(matrix);
  } catch (error) {
    result = { status: 'fail', failures: [{ kind: 'matrix_read_failed', message: error.message }] };
  }
  const serialized = `${JSON.stringify(result, null, 2)}\n`;
  if (outputPath) fs.writeFileSync(outputPath, serialized);
  return result;
}

function sameFilePath(left, right) {
  if (path.resolve(left) === path.resolve(right)) return true;
  try {
    const leftStat = fs.statSync(left);
    const rightStat = fs.statSync(right);
    if (leftStat.dev === rightStat.dev && leftStat.ino === rightStat.ino) return true;
  } catch { /* The output may not exist yet. */ }
  const resolvedIdentity = candidate => {
    try { return fs.realpathSync(candidate); }
    catch {
      try { return path.join(fs.realpathSync(path.dirname(candidate)), path.basename(candidate)); }
      catch { return path.resolve(candidate); }
    }
  };
  return resolvedIdentity(left) === resolvedIdentity(right);
}

/** Fail closed when a DTI7 matrix, its receipts, or its referenced evidence is incomplete. */
export function evaluateTelemetryCoverage(matrix, options = {}) {
  const failures = [];
  const fail = (kind, message, cellId) => failures.push({ kind, message, ...(cellId ? { cellId } : {}) });
  const cellFailureCounts = new Map();
  const failCell = (kind, message, cellId) => {
    const count = (cellFailureCounts.get(kind) ?? 0) + 1;
    cellFailureCounts.set(kind, count);
    if (count <= 12) fail(kind, message, cellId);
  };
  if (!matrix || typeof matrix !== 'object' || Array.isArray(matrix)) {
    return { status: 'fail', failures: [{ kind: 'invalid_matrix', message: 'Coverage matrix must be an object' }] };
  }
  if (matrix.schema_version !== 2) fail('schema_version', 'Coverage matrix schema_version must be 2');
  if (typeof matrix.build !== 'string' || !matrix.build.trim()) fail('build_missing', 'Coverage matrix must identify the exact build');
  if (typeof matrix.author_id !== 'string' || !matrix.author_id.trim()) fail('author_missing', 'Coverage matrix must identify its author');
  const review = matrix.review;
  if (review?.status !== 'accepted' || review?.independent !== true || !review.reviewer_id || review.reviewer_id === matrix.author_id) {
    fail('review_missing', 'Coverage matrix needs an accepted review from a reviewer distinct from its author');
  }
  const reviewerIdentityVerified = trustedProvenance(options, review?.receipt, {
    kind: 'independent-review',
    author_id: matrix.author_id,
    reviewer_id: review?.reviewer_id,
    build: matrix.build,
    matrix_sha256: coverageMatrixDigest(matrix),
  }, matrix);
  if (!reviewerIdentityVerified) fail('review_provenance_unverified', 'Reviewer identity is self-declared; a trusted identity-backed receipt is not available');
  if (typeof options.verifyReview !== 'function') {
    fail('review_verifier_missing', 'Independent review receipt was not verified');
  } else if (!options.verifyReview(matrix)) {
    fail('review_receipt_invalid', 'Independent review receipt does not bind this matrix, build, and reviewer');
  }

  const ids = (rows, label) => {
    if (!Array.isArray(rows) || rows.length === 0) {
      fail(`${label}_missing`, `${label} must be a nonempty list`);
      return new Set();
    }
    const found = new Set();
    for (const [index, row] of rows.entries()) {
      const id = typeof row === 'string' ? row : row?.id;
      if (typeof id !== 'string' || !id.trim()) fail(`${label}_invalid`, `${label}[${index}] has no stable id`);
      else if (found.has(id)) fail(`${label}_duplicate`, `${label} repeats ${id}`);
      else found.add(id);
    }
    return found;
  };

  const signalIds = ids(matrix.signals, 'signals');
  const declaredCatalogIds = ids(matrix.catalog_signal_ids, 'catalog_signal_ids');
  if (!Array.isArray(options.authoritativeSignalIds)) {
    fail('catalog_verifier_missing', 'Authoritative collector catalog inventory was not loaded');
  } else {
    const authoritative = new Set(options.authoritativeSignalIds);
    for (const id of authoritative) if (!declaredCatalogIds.has(id)) fail('catalog_signal_missing', `Matrix omits shipped catalog signal ${id}`);
    for (const id of declaredCatalogIds) if (!authoritative.has(id)) fail('catalog_signal_unknown', `Matrix declares unknown catalog signal ${id}`);
  }
  const signalCatalogKeys = new Set((Array.isArray(matrix.signals) ? matrix.signals : []).map(signal => signal?.catalog_key ?? signal?.id).filter(id => typeof id === 'string'));
  for (const id of declaredCatalogIds) if (!signalCatalogKeys.has(id)) fail('signal_missing', `Catalog signal ${id} is absent from the matrix`);
  for (const id of signalCatalogKeys) if (!declaredCatalogIds.has(id)) fail('signal_unregistered', `Matrix signal ${id} is absent from the catalog inventory`);
  if (Array.isArray(options.authoritativeSignalDefinitions)) {
    failures.push(...validateSignalDefinitions(matrix.signals, options.authoritativeSignalDefinitions, matrix.catalog_signal_ids));
  }
  const transitionIds = ids(matrix.transitions, 'transitions');
  const consumerIds = ids(matrix.consumers, 'consumers');
  const requireExactInventory = (actual, expected, label) => {
    for (const id of expected) if (!actual.has(id)) fail(`${label}_omitted`, `Matrix omits required ${label.slice(0, -1)} ${id}`);
    for (const id of actual) if (!expected.includes(id)) fail(`${label}_unknown`, `Matrix declares unsupported ${label.slice(0, -1)} ${id}`);
  };
  requireExactInventory(transitionIds, options.requiredTransitions || REQUIRED_TRANSITIONS, 'transitions');
  requireExactInventory(consumerIds, options.requiredConsumers || REQUIRED_CONSUMERS, 'consumers');

  const verifyRef = (ref, label, cellSpecific = false) => {
    const report = cellSpecific ? failCell : fail;
    if (!ref || typeof ref !== 'object' || !['repository', 'artifact'].includes(ref.root)
      || typeof ref.path !== 'string' || !ref.path.trim() || !/^[a-f0-9]{64}$/.test(ref.sha256 || '')) {
      report(`${label}_invalid`, `${label} must include a rooted path and SHA-256 receipt`);
      return false;
    }
    if (typeof options.verifyEvidence !== 'function') {
      report('evidence_verifier_missing', 'Evidence files were not opened and digest-checked');
      return false;
    }
    try {
      if (!options.verifyEvidence(ref)) {
        report(`${label}_unverified`, `${label} file is missing, outside its allowed root, or has a digest mismatch`);
        return false;
      }
      return true;
    } catch {
      report(`${label}_unverified`, `${label} file could not be read or verified`);
      return false;
    }
  };

  const buildArtifact = matrix.build_artifact;
  const buildArtifactVerified = Boolean(buildArtifact && buildArtifact.kind === 'build' && verifyRef(buildArtifact, 'build_artifact'));
  if (!buildArtifactVerified) {
    fail('build_artifact_missing', 'Exact build identity must be bound to a digest-verified build artifact');
  } else if (matrix.build !== `sha256:${buildArtifact.sha256}`) {
    fail('build_artifact_mismatch', 'Matrix build id must equal the SHA-256 digest of its build artifact');
  } else if (!trustedProvenance(options, buildArtifact, { kind: 'product-build', build: matrix.build }, matrix)) {
    fail('build_provenance_unverified', 'Artifact bytes are digest-checked, but no trusted producer proves this is the identified product build');
  }

  if (!Array.isArray(matrix.coverage_cells) || matrix.coverage_cells.length === 0) fail('coverage_cells_missing', 'Coverage matrix must contain coverage dispositions');
  const cellIds = new Set();
  const evidenced = new Set();
  const expectedCells = new Set([...signalIds].flatMap(signal =>
    [...(options.requiredTransitions || REQUIRED_TRANSITIONS)].flatMap(transition =>
      [...(options.requiredConsumers || REQUIRED_CONSUMERS)].map(consumer => [signal, transition, consumer].join('|')))));
  for (const [index, cell] of (Array.isArray(matrix.coverage_cells) ? matrix.coverage_cells : []).entries()) {
    if (!cell || typeof cell !== 'object' || typeof cell.id !== 'string' || !cell.id.trim()) {
      fail('cell_invalid', `coverage_cells[${index}] has no stable id`);
      continue;
    }
    if (cellIds.has(cell.id)) failCell('cell_duplicate', `Mandatory cell ${cell.id} is duplicated`, cell.id);
    cellIds.add(cell.id);
    if (!signalIds.has(cell.signal)) failCell('cell_signal_unknown', `Cell refers to unknown signal ${cell.signal}`, cell.id);
    if (!transitionIds.has(cell.transition)) failCell('cell_transition_unknown', `Cell refers to unknown transition ${cell.transition}`, cell.id);
    if (!consumerIds.has(cell.consumer)) failCell('cell_consumer_unknown', `Cell refers to unknown consumer ${cell.consumer}`, cell.id);
    const expectedCellId = [cell.signal, cell.transition, cell.consumer].join('|');
    if (cell.id !== expectedCellId) failCell('cell_id_mismatch', `Cell id must match its signal/transition/consumer tuple (${expectedCellId})`, cell.id);
    if (!['required', 'excluded'].includes(cell.disposition)) failCell('cell_disposition_invalid', `Cell ${cell.id} needs required or excluded disposition`, cell.id);
    if (!expectedCells.has(cell.id)) failCell('cell_not_in_required_inventory', `Cell ${cell.id} is outside the canonical signal/transition/consumer inventory`, cell.id);
    if (cell.disposition === 'excluded' && (typeof cell.reason !== 'string' || !cell.reason.trim())) {
      failCell('cell_exclusion_unexplained', `Excluded cell ${cell.id} needs a reason`, cell.id);
    }
    const refs = cell.evidence;
    const validRefs = Array.isArray(refs) ? refs.filter(ref => ref && typeof ref === 'object'
      && EVIDENCE_KINDS.has(ref.kind) && typeof ref.scope === 'string' && ref.scope.trim() && ref.independent === true) : [];
    let allReferencesVerified = validRefs.length > 0;
    if (!Array.isArray(refs) || refs.length === 0) failCell('cell_evidence_missing', `Cell ${cell.id} has no evidence reference`, cell.id);
    else if (validRefs.length !== refs.length) {
      failCell('cell_evidence_invalid', `Cell ${cell.id} has malformed, untyped, or non-independent evidence references`, cell.id);
      allReferencesVerified = false;
    }
    for (const ref of validRefs) {
      const bytesVerified = verifyRef(ref, `cell_evidence_${cell.id}`, true);
      const provenanceVerified = bytesVerified && trustedProvenance(options, ref, {
        kind: 'independent-cell-evidence',
        build: matrix.build,
        signal: cell.signal,
        transition: cell.transition,
        consumer: cell.consumer,
        scope: ref.scope,
      }, matrix);
      if (bytesVerified && !provenanceVerified) {
        failCell('cell_evidence_provenance_unverified', `Cell ${cell.id} evidence has no trusted independent provenance receipt`, cell.id);
      }
      allReferencesVerified = bytesVerified && provenanceVerified && allReferencesVerified;
    }
    if (allReferencesVerified && cell.disposition === 'required') evidenced.add(cell.id);
  }
  for (const expectedCell of expectedCells) if (!cellIds.has(expectedCell)) failCell('coverage_disposition_missing', `Matrix has no required or excluded disposition for ${expectedCell}`, expectedCell);
  for (const actualCell of cellIds) if (!expectedCells.has(actualCell)) failCell('coverage_disposition_unexpected', `Matrix contains an unexpected disposition ${actualCell}`, actualCell);

  const profiles = matrix.native_profiles;
  if (!Array.isArray(profiles) || profiles.length === 0) fail('native_profiles_missing', 'Native profile slots need explicit dispositions');
  const profileIds = Array.isArray(profiles) ? profiles.map(profile => profile?.id).filter(id => typeof id === 'string') : [];
  if (!Array.isArray(options.authoritativeNativeProfileIds)) fail('native_profile_inventory_missing', 'Authoritative platform profile roster was not loaded');
  else {
    const actual = new Set(profileIds);
    const expected = new Set(options.authoritativeNativeProfileIds);
    for (const id of expected) if (!actual.has(id)) fail('native_profile_omitted', `Matrix omits platform profile ${id}`);
    for (const id of actual) if (!expected.has(id)) fail('native_profile_unregistered', `Matrix declares unknown platform profile ${id}`);
  }
  if (Array.isArray(profiles)) for (const [index, profile] of profiles.entries()) {
    if (!profile || typeof profile !== 'object' || !profile.id || !profile.os || !profile.arch) {
      fail('native_profile_invalid', `native_profiles[${index}] must name an OS, architecture, and profile id`);
      continue;
    }
    if (profiles.slice(0, index).some(previous => previous?.id === profile.id)) fail('native_profile_duplicate', `Native profile ${profile.id} is duplicated`);
    const os = String(profile.os).toLowerCase();
    const arch = String(profile.arch).toLowerCase();
    if (profile.id !== `${os}-${arch}`) fail('native_profile_identity_mismatch', `Native profile ${profile.id} must match its declared OS and architecture (${os}-${arch})`);
    const profileEvidenceBytes = profile.evidence && verifyRef(profile.evidence, `native_profile_${profile.id}`);
    const profileEvidence = Boolean(profileEvidenceBytes && trustedProvenance(options, profile.evidence, {
      kind: 'native-profile',
      build: matrix.build,
      profile_id: profile.id,
      os: os,
      arch: arch,
      disposition: profile.disposition,
    }, matrix));
    if (profileEvidenceBytes && !profileEvidence) fail('native_provenance_unverified', `Native profile ${profile.id} evidence has no trusted provenance receipt`);
    if (profile.disposition === 'qualified') {
      if (!profileEvidence || profile.evidence.kind !== 'native') fail('native_receipt_missing', `Qualified profile ${profile.id} needs a verified native receipt`);
    } else if (profile.disposition === 'excluded') {
      if (typeof profile.reason !== 'string' || !profile.reason.trim() || !profileEvidence) fail('native_exclusion_unexplained', `Excluded profile ${profile.id} needs a reason and verified evidence`);
    } else fail('native_profile_unresolved', `Profile ${profile.id} is neither qualified nor explicitly excluded`);
  }

  const falseHealthy = matrix.false_healthy;
  const corpusEvidenceBytes = Boolean(falseHealthy?.evidence && verifyRef(falseHealthy.evidence, 'corpus_evidence'));
  if (!corpusEvidenceBytes) fail('corpus_evidence_missing', 'Digest-verified corpus outcome evidence is required');
  const corpusProvenanceVerified = corpusEvidenceBytes && trustedProvenance(options, falseHealthy.evidence, {
    kind: 'incident-corpus-results',
    build: matrix.build,
    case_ids: [...EXPECTED_CORPUS_OUTCOMES.keys()].sort(),
  }, matrix);
  if (corpusEvidenceBytes && !corpusProvenanceVerified) fail('corpus_provenance_unverified', 'Corpus result bytes are digest-checked but have no trusted run or independent-judgment receipt');
  const corpusSummary = corpusProvenanceVerified && typeof options.readCorpusSummary === 'function'
    ? options.readCorpusSummary(falseHealthy.evidence)
    : null;
  let falseHealthyCount = null;
  let discrepancyCount = null;
  if (!corpusSummary || corpusSummary.schema !== 'system-monitor.dti7.corpus-run/v1'
    || corpusSummary.build !== matrix.build || !Array.isArray(corpusSummary.results)) {
    fail('corpus_summary_invalid', 'Corpus summary must identify this exact build and use the DTI7 result schema');
  } else {
    const expectedIds = [...EXPECTED_CORPUS_OUTCOMES.keys()].sort();
    const resultIds = corpusSummary.results.map(row => row?.id).sort();
    if (expectedIds.length !== resultIds.length || expectedIds.some((id, index) => id !== resultIds[index])) {
      fail('corpus_case_inventory', 'Corpus results do not exactly cover the canonical incident corpus');
    }
    falseHealthyCount = 0;
    discrepancyCount = 0;
    for (const [index, row] of corpusSummary.results.entries()) {
      const expected = EXPECTED_CORPUS_OUTCOMES.get(row?.id);
      const observed = row?.observed_outcomes;
      if (!expected || !Array.isArray(observed) || observed.some(outcome => !['incident', 'healthy', 'unknown'].includes(outcome))) {
        fail('corpus_outcome_invalid', `Corpus result ${row?.id ?? index} has invalid observed outcomes`);
        discrepancyCount++;
        continue;
      }
      const outcomeCount = Math.max(expected.length, observed.length);
      for (let i = 0; i < outcomeCount; i++) {
        if (expected[i] !== 'healthy' && observed[i] === 'healthy') falseHealthyCount++;
        if (expected[i] !== observed[i]) discrepancyCount++;
      }
    }
    if (falseHealthyCount > 0) fail('false_healthy_outcome', `Corpus contains ${falseHealthyCount} false-healthy outcome(s)`);
    if (discrepancyCount > 0) fail('corpus_semantic_discrepancy', `Corpus has ${discrepancyCount} outcome mismatch(es)`);
  }

  const mandatoryCells = (Array.isArray(matrix.coverage_cells) ? matrix.coverage_cells : [])
    .filter(cell => cell?.disposition === 'required').map(cell => cell.id).sort();
  const evidencedCells = [...evidenced].filter(id => cellIds.has(id)).sort();
  const allRequiredCellsEvidenced = mandatoryCells.length > 0 && mandatoryCells.length === evidencedCells.length
    && mandatoryCells.every((id, index) => id === evidencedCells[index]);
  if (!allRequiredCellsEvidenced) fail('coverage_incomplete', `${mandatoryCells.length - evidencedCells.length} mandatory cell(s) lack verified evidence`);
  const excludedCells = (Array.isArray(matrix.coverage_cells) ? matrix.coverage_cells : [])
    .filter(cell => cell?.disposition === 'excluded').map(cell => cell.id).sort();
  if (excludedCells.length) fail('coverage_exclusions_present', `${excludedCells.length} signal/transition/consumer cell(s) are excluded and cannot establish complete coverage`);
  for (const [kind, count] of cellFailureCounts) {
    if (count > 12) failures.push({ kind: 'cell_failure_details_truncated', message: `${count - 12} additional ${kind} details omitted; counts remain exact`, failure_kind: kind, total: count });
  }

  return {
    status: failures.length === 0 && allRequiredCellsEvidenced ? 'pass' : 'fail',
    failures,
    summary: {
      mandatory_cells: summarizeIdSet(mandatoryCells),
      evidenced_cells: summarizeIdSet(evidencedCells),
      excluded_cells: summarizeIdSet(excludedCells),
      cell_failure_counts: Object.fromEntries([...cellFailureCounts.entries()].sort(([a], [b]) => a.localeCompare(b))),
      all_required_cells_evidenced: allRequiredCellsEvidenced,
      review_provenance: reviewerIdentityVerified ? 'verified' : 'unverified',
      false_healthy_count: falseHealthyCount,
      corpus_discrepancy_count: discrepancyCount,
    },
  };
}
