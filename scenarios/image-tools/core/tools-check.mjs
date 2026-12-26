// The tool list, the differences list and the thresholds must agree with the rules.
import {catalog,gaps,read,rules as set} from './catalog.mjs'; import { match } from './rules.mjs'; import { lines, factsOf, fits } from './differences.mjs';
const T = catalog(), D = read(new URL('differences.json',import.meta.url)), bad = gaps(), say = m => bad.push(m);
const ids = new Set(set.rules.map(r => r.id)), floors = set.rules.filter(r => r.floor).map(r => r.id);
for (const t of T.tools) {
  if (!set.facts.act.includes(t.act)) say(`${t.id} does not say what kind of work it is`);
  if (!set.facts['picture.made'].includes(t.made)) say(`${t.id} does not say what it makes of a picture`);
  if (!['yes', 'if-brought', 'no'].includes(t.likeness)) say(`${t.id} does not say whether it can use someone's looks`);
  if (['look', 'adjust'].includes(t.act) && t.makes_with === 'model' && t.gives === 'image' && t.act === 'adjust') say(`${t.id} uses a model but calls itself plain arithmetic`);
  if (['adjust', 'mend'].includes(t.act) && t.takes.filter(x => ['image', 'video'].includes(x.kind)).length > 1 && !T.joins_nothing[t.id]) say(`${t.id} takes two pictures but skips the floors for made pictures`);
}
const cols = { ...D.columns, ...Object.fromEntries(Object.keys(D.from_tool).map(k => [k, null])) };
for (const k in set.facts) if (!D.facts[k]) say(`${k} cannot be worked out from today's answers`);
for (const d of D.may) {
  if (!['tighter', 'looser'].includes(d.way) || !d.when.length) say(`difference ${d.id} is not exact`);
  for (const w of d.when) for (const k in w) if (!(k in cols)) say(`difference ${d.id}: no column ${k}`); else for (const v of w[k]) if (Array.isArray(cols[k]) && !cols[k].includes(v)) say(`difference ${d.id}: no ${k} ${v}`);
  for (const r of d.rows) { if (!ids.has(r)) say(`difference ${d.id}: no row ${r}`); if (d.way === 'looser' && floors.includes(r)) say(`difference ${d.id} loosens a floor`); }
}
let n = 0; const used = new Set(), stray = new Map(), rowsOf = (f, l = []) => { for (const r of set.rules) if (match(set, r, f)) l.push(r.id); return l; };
for (const [g, x] of lines(D, T)) {
  n++; const f = factsOf(D, T, x); for (const k in f) if (!set.facts[k].includes(f[k])) { say(`${g}: ${k} became ${f[k]}`); break; }
  const may = D.may.filter(d => fits(d.when, x)); may.forEach(d => used.add('d' + d.id));
  for (const r of rowsOf(f)) { used.add(r); if (!D.same.includes(r) && !may.some(d => d.rows.includes(r)) && set.rules.find(q => q.id === r).then !== 'allow') stray.set(r, x); }
}
for (const [r, x] of stray) say(`${r} speaks on a line no difference covers: ${JSON.stringify(x)}`);
for (const d of D.may) if (!used.has('d' + d.id)) say(`difference ${d.id} fits no line`);
for (const r of ids) if (!used.has(r) && !D.unreached?.[r]) say(`${r} is never reached by the table`);
for (const k in set.yes) if (k !== 'about' && (!set.facts[k] || set.yes[k].by.includes('app'))) say(`${k}: an app may not say yes for the owner`);
if (bad.length) { console.error(bad.join('\n')); process.exit(1); }
console.log(`${T.tools.length} tools placed, ${D.may.length} differences cover every line of ${n}`);
