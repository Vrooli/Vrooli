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
