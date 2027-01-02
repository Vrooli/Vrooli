#!/usr/bin/env node
// Ask the application about its tools, decisions or omissions.
//   ask.mjs may act=make place=online use.sell=yes    may this go ahead? (starts from the ordinary case in rules-cases.json)
//   ask.mjs reads use.sell                            which rules look at this fact, and which tools set it
//   ask.mjs rule child-sexual                         one rule, and the cases that prove it
//   ask.mjs tool halftone                             one tool
//   ask.mjs flips place=online                        what single change would turn this answer into yes
//   ask.mjs gaps [the app's manifest]                 what is not finished, here and against the app's own list of tools
import { catalog, gaps, rules as set, read } from './catalog.mjs'; import { decide } from './rules.mjs';
const C = read(new URL('rules-cases.json',import.meta.url)), T = catalog(), [verb, ...a] = process.argv.slice(2), out = x => console.log(typeof x === 'string' ? x : JSON.stringify(x, null, 2));
const facts = () => { const f = { ...C.ordinary }; for (const x of a) { const [k, v] = x.split('='); if (!set.facts[k]) { console.error(`There is no fact called ${k}. Facts: ${Object.keys(set.facts).join(', ')}`); process.exit(2); } if (v === '' || v === undefined) delete f[k]; else f[k] = v; } return f; };
const named = (l, id) => l.find(x => x.id === id) || (console.error(`Nothing called ${id}`), process.exit(2));
const DO = {
  may() { const d = decide(set, facts()); out(`${d.verdict}${d.must.length ? ', and must: ' + d.must.join(', ') : ''}`); d.because.forEach(b => out(`  ${b.id}${b.floor ? ' (floor)' : ''}: ${b.why}${b.missing.length ? ' Missing: ' + b.missing.join(', ') : ''}${b.ways.length ? ' Ways on: ' + b.ways.join(', ') : ''}`)); },
  reads() { const l = set.rules.filter(r => a[0] in r.when); out(l.length ? l.map(r => `${r.id}: ${r.then} when ${a[0]} is ${r.when[a[0]].join(' or ')}`).join('\n') : 'No rule reads it'); },
  rule() { const r = named(set.rules, a[0]); out(r); const f = C.cases.filter(c => c.because?.includes(r.id)).map(c => '  ' + c.name); out(`Cases:\n${f.join('\n') || '  only through what it adds: ' + (r.must || []).join(', ')}`); },
  tool() { out(named(T.tools, a[0])); },
  flips() { const f = facts(), now = decide(set, f).verdict; if (now === 'allow') return out('It already goes ahead'); const l = []; for (const k in set.facts) for (const v of set.facts[k]) if (v !== f[k] && decide(set, { ...f, [k]: v }).verdict === 'allow') l.push(`${k}=${v}`); out(l.length ? l.join('\n') : `Still ${now}: no single change is enough`); },
  gaps() {
    const missing = gaps(a[0]);
    if (!missing.length) return out('Nothing missing');
    out(missing.join('\n') + `\n${missing.length} gaps`);
    process.exitCode = 1;
  },

};
(DO[verb] || (() => { console.error('ask.mjs may | reads | rule | tool | flips | gaps'); process.exit(2); }))();
