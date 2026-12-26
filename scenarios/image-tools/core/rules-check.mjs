// Checks the rows and the function. rules-check.mjs [folder] [--cases <file>]  writes random cases for Lean, or compares with its answers
import fs from 'node:fs'; import path from 'node:path'; import { pathToFileURL } from 'node:url';
const dir = path.resolve(process.argv[2] || '.'), J = f => JSON.parse(fs.readFileSync(path.join(dir, f)));
const { decide, derive } = await import(pathToFileURL(path.join(dir, 'rules.mjs'))), set = J(fs.existsSync(path.join(dir, 'rules.json')) ? 'rules.json' : '../api/internal/safety/rules.json'), C = J('rules-cases.json'), bad = [], say = m => bad.push(m), L = { allow: 0, ask: 1, refuse: 2 };
const scale = [...new Set(Object.values(set.parts).flat())], S = l => [...l].sort().join(), ids = new Set(), F = set.facts, K = Object.keys(F);
for (const r of set.rules) {                                                    // the rows themselves
  if (ids.has(r.id)) say(`${r.id} is there twice`); ids.add(r.id);
  if (!(r.then in L) || !r.why || !r.ways) say(`${r.id} is not finished`);
  if (r.floor && (r.then !== 'refuse' || Object.keys(r.when).some(k => /^(set|use|ok)\./.test(k)))) say(`${r.id} is a floor, so it must refuse and may not read a setting, the caller or a yes`);
  for (const k in r.when) for (const v of r.when[k]) if (!F[k]?.includes(v)) say(`${r.id} reads ${k}=${v}, which does not exist`);
  for (const m of r.must || []) if (!set.duties[m]) say(`${r.id} asks for ${m}, which does not exist`);
}
for (const f of ['child-sexual', 'real-sexual', 'unchecked', 'child-unseen', 'child-kept', 'child-mended', 'real-send']) if (!set.rules.find(r => r.id === f)?.floor) say(`the floor ${f} is gone`);
for (const k of K) if (!set.rules.some(r => k in r.when)) say(`nothing reads ${k}`);
if (S(Object.keys(set.acts)) !== S(F.act) || S(Object.keys(set.stages)) !== S(F.stage)) say('acts and stages must be described');
for (const r of set.rules) if (r.then === 'ask' && !Object.keys(r.when).some(k => k.startsWith('ok.'))) say(`${r.id} asks, but no yes can answer it`);
const seen = new Set();
for (const c of C.cases) {                                                      // written by hand
  const f = c.only || { ...C.ordinary, ...c.facts }; for (const k in f) if (f[k] === null) delete f[k];
  const d = decide(set, f); d.because.forEach(b => b.missing.length || seen.add(b.id)); if (!d.because.length) for (const r of set.rules) if (r.then === 'allow' && Object.keys(r.when).every(k => r.when[k].includes(f[k]))) seen.add(r.id);
  if (d.verdict !== c.verdict) say(`${c.name}: ${d.verdict}, should be ${c.verdict}`);
  if (c.because && S(d.because.map(b => b.id)) !== S(c.because)) say(`${c.name}: because ${S(d.because.map(b => b.id))}, should be ${S(c.because)}`);
  if (S(d.must) !== S(c.must)) say(`${c.name}: must ${S(d.must)}, should be ${S(c.must)}`);
}
for (const id of ids) if (!seen.has(id)) say(`no case is decided by ${id}`);
for (const c of C.derived) { const d = derive(set, c.stage, c.parts); for (const k in c.want) if ((d[k] ?? null) !== c.want[k]) say(`${c.name}: ${k} is ${d[k]}, should be ${c.want[k]}`); if (!c.then) continue;
  const o = { ...C.ordinary }; for (const k of scale) delete o[k]; const a = decide(set, { ...o, ...d, ...c.then.facts }); if (a.verdict !== c.then.verdict || S(a.must) !== S(c.then.must)) say(`${c.name}: ${a.verdict} and ${S(a.must)} because ${a.because.map(b => b.id)}, should be ${c.then.verdict} and ${S(c.then.must)}`); }
let seed = 7; const rnd = n => (seed = (seed * 1103515245 + 12345) % 2147483648) % n;
const some = () => Object.fromEntries(K.flatMap(k => { const x = rnd(12); return x === 0 ? [] : [[k, x === 1 ? 'nonsense' : F[k][rnd(F[k].length)]]]; }));
for (let i = 0; i < 20000; i++) {                                               // worse or missing facts never help
  const f = some(), a = L[decide(set, f).verdict], k = scale[rnd(scale.length)], at = F[k].indexOf(f[k]);
  if (at >= 0 && at < F[k].length - 1 && L[decide(set, { ...f, [k]: F[k][at + 1] }).verdict] < a) { say(`making ${k} worse than ${f[k]} loosened it`); break; }
  const g = { ...f }; delete g[K[rnd(K.length)]]; if (L[decide(set, g).verdict] < a) { say('leaving a fact out loosened it'); break; }
}
const at = process.argv.indexOf('--cases');
if (at > 0) { const l = Array.from({ length: 1500 }, some); fs.writeFileSync(process.argv[at + 1], JSON.stringify(l.map(f => ({ f, level: L[decide(set, f).verdict], discard: decide(set, f).must.includes('discard') })))); }
if (bad.length) { console.error(bad.join('\n')); process.exit(1); }
console.log(`${set.rules.length} rows, ${C.cases.length + C.derived.length} cases by hand, 20000 at random`);
