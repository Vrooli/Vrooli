export function primaryVersion(w) {
  if (!w) return null;
  if (w.primaryLabel) {
    const v = w.versions.find(x => x.label === w.primaryLabel);
    if (v) return v;
  }
  return w.versions[0] || null;
}

export function quickVersions(w, v) {
  if (w.versions.length <= 5) return w.versions;
  const related = w.versions.filter(x => x.label === v.revises || x.revises === v.label);
  return [...new Set([primaryVersion(w), v, ...related, ...w.versions])].slice(0, 3);
}

export function traceFor(w, v) {
  if (!w || !v) return null;
  const t = v.trace;
  if (!t) return null;
  const imported = t.kind === 'import' || t.agent === 'web-studio import';
  const prompt = typeof t.prompt === 'string' ? t.prompt : '';
  const rows = Array.isArray(t.blocks) ? t.blocks.filter(b => b && typeof b.prompt === 'string') : [];
  if (!rows.length && prompt) rows.push({ prompt, kind: 'brief', title: 'Prompt' });
  if (!rows.length) return null;
  const blocks = rows.map((b, i) => ({
    ...b, id: String(b.id || i), title: b.title || 'Context', source: b.source || 'Recorded input',
    linked: Array.isArray(b.linked) ? b.linked : [],
    tokens: Math.max(1, Number(b.tokens) || Math.ceil(b.prompt.length / 4))
  }));
  return { ...t, imported, prompt, blocks, changes: Array.isArray(t.changes) ? t.changes : [],
    excluded: Array.isArray(t.excluded) ? t.excluded.filter(Array.isArray) : [] };
}

export function tracePromptText(trace) {
  return trace.prompt || trace.blocks.map((b, i) => `### ${i + 1}. ${b.title} — ${b.source} (${b.tokens} tokens)\n${b.prompt}`).join('\n\n');
}

// Retain the exact recorded values even when the current design catalog changes.
export function decisionSummary(trace) {
  const fields = trace?.designDecisions?.fields;
  if (trace?.imported || !Array.isArray(fields)) return null;
  const groups = new Map();
  let seed = trace.seed;
  let count = 0;
  for (const field of fields) {
    if (!field?.id || field.value === undefined) continue;
    if (field.id === 'replay') seed ??= field.value?.seed;
    const group = field.group || 'Other choices';
    if (!groups.has(group)) groups.set(group, []);
    groups.get(group).push(field);
    count++;
  }
  return count ? { groups, count, seed } : null;
}

// Only order the picker. The curated entry point and API order serve other views.
export function versionRows(versions, branches = false) {
  const newest = [...versions].sort((a,b) =>
    (Date.parse(b.createdAt) || 0) - (Date.parse(a.createdAt) || 0) ||
    (b.sequence || 0) - (a.sequence || 0));
  if (!branches) return newest.map(version => ({version, depth: 0}));
  const labels = new Set(newest.map(v => v.label));
  const children = new Map();
  for (const v of newest) {
    const parent = labels.has(v.revises) ? v.revises : null;
    if (!children.has(parent)) children.set(parent, []);
    children.get(parent).push(v);
  }
  const rows = [];
  const seen = new Set();
  // Imported or incomplete histories may have missing parents or cycles.
  for (const root of [...(children.get(null) || []), ...newest]) {
    const pending = [{version: root, depth: 0}];
    while (pending.length) {
      const row = pending.pop();
      if (seen.has(row.version.label)) continue;
      seen.add(row.version.label);
      rows.push(row);
      const next = children.get(row.version.label) || [];
      for (let i = next.length - 1; i >= 0; i--) pending.push({version: next[i], depth: row.depth + 1});
    }
  }
  return rows;
}
