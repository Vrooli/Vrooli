// Read the same seed that ships in the API. A fault test copies the seed
// beside this module so it can change one fact without changing the app.
import fs from 'node:fs';

const local = file => new URL(file, import.meta.url);
const locate = (name, folder) => fs.existsSync(local(name)) ? local(name) : local(`../api/internal/${folder}/${name}`);
export const read = path => JSON.parse(fs.readFileSync(path, 'utf8'));
export const rules = read(locate('rules.json', 'safety'));
export const seed = locate('manifests.seed.json', 'capability');

export function catalog(path = seed) {
  const doc = read(path);
  if (!Array.isArray(doc.manifests)) throw new Error('Expected a capability manifest');
  const tools = doc.manifests.map(m => ({
    ...m,
    takes: m.io?.inputs ?? [{ name: 'image', kind: 'image', required: true }],
    gives: m.io?.output?.kind ?? 'image',
    makes_with: m.mechanism === 'infer' ? 'model' : 'arithmetic',
    consent_today: m.consent_weight ?? 'none',
  }));
  return { ...doc, tools };
}

export function gaps(candidate = seed) {
  const known = catalog();
  const { tools, groups, retired } = catalog(candidate);
  const missing = [], ids = new Set();
  const report = s => missing.push(s);
  for (const tool of tools) {
    const { id, settings } = tool;
    if (ids.has(id)) report(`${id}: listed twice`);
    ids.add(id);
    if (!known.tools.some(t => t.id === id) && !known.retired[id]) report(`${id}: undeclared tool`);
    if (retired?.[id]) report(`${id}: both active and retired`);
    if (!tool.name || !tool.line || !groups?.[tool.group]) report(`${id}: missing card text or group`);
    if (!tool.act || !tool.made || !tool.likeness) report(`${id}: missing decision facts`);
    if (!Array.isArray(settings)) { report(`${id}: missing settings`); continue; }
    const seen = new Set();
    for (const s of settings) {
      const key = `${id}.${s.id}`;
      if (seen.has(s.id)) report(`${key}: repeated control`);
      seen.add(s.id);
      if (!s.name || s.name === s.id || !s.type || !('default' in s)) report(`${key}: missing label, type or default`);
      if (s.type === 'pick' && !s.options?.includes(String(s.default))) report(`${key}: no matching choice`);
      if (['number','slider'].includes(s.type) && !(s.min <= s.default && s.default <= s.max && s.step > 0 && s.max > s.min))
        report(`${key}: invalid range or default`);
      if (tool.engine === 'compute' && !tool.layered && !s.wire) report(`${key}: no wire type`);
    }
    for (const prop of Object.keys(tool.params_schema?.properties ?? {})) {
      if (!settings.some(s => s.id === prop && s.parameter)) report(`${id}.${prop}: engine setting has no control`);
    }
  }
  for (const t of known.tools) if (!ids.has(t.id) && !retired?.[t.id]) report(`${t.id}: missing tool`);
  return missing;
}
