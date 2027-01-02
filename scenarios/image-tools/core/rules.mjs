// May this go ahead? One function, for every restriction. The rows are in rules.json; Rules.lean proves what the function promises.
// A fact that is missing, or has a value nobody listed, counts as the worst it could be: every row that reads it holds.
const VERDICT = ['allow', 'ask', 'refuse'];
const read = (set, facts, k) => set.facts[k]?.includes(facts[k]) ? facts[k] : undefined;
export const match = (set, rule, facts) => {
  const missing = [];
  for (const k in rule.when) { const v = read(set, facts, k); if (v === undefined) missing.push(k); else if (!rule.when[k].includes(v)) return null; }
  return missing;
};
export const decide = (set, facts) => {
  let level = 0; const because = [], must = new Set();
  for (const r of set.rules) {
    const missing = match(set, r, facts); if (!missing) continue;
    const v = VERDICT.indexOf(r.then), unsure = missing.length > 0; level = Math.max(level, v);
    (r.must || []).forEach(x => (!unsure || !set.duties[x].only_when_certain) && must.add(x));     // nothing is thrown away on a guess
    if (v) because.push({ id: r.id, level: v, floor: !!r.floor, missing, why: unsure ? set.unsure.why : r.why, ways: unsure ? set.unsure.ways : r.ways });
  }
  because.sort((a, b) => b.level - a.level || b.floor - a.floor || a.missing.length - b.missing.length);
  return { verdict: VERDICT[level], because, must: [...must] };
};
// What a picture is, worked out from everything that went into it. Each part says its kind and must state every fact of that kind.
// The answer is as limited as the most limited part. A fact that a part should have stated and did not is left out, so decide counts it as the worst
// and never mistakes "nobody knows" for "someone found". parts: [{ kind, facts }]. stage: before, after or kept; rules.json says what each needs.
export const derive = (set, stage, parts) => {
  const at = set.stages[stage], out = { stage };
  for (const k of new Set(Object.values(set.parts).flat())) {
    const scale = set.facts[k], measured = at.measured?.includes(k);
    const held = parts.filter(p => measured ? p.kind === 'result' : p.kind !== 'result' && set.parts[p.kind].includes(k)).map(p => scale.indexOf(p.facts[k]));
    const owed = at.needs.some(n => set.parts[n].includes(k) && !parts.some(p => p.kind === n));
    if (!owed && !held.includes(-1)) out[k] = scale[Math.max(0, ...held)];
  }
  return out;
};
