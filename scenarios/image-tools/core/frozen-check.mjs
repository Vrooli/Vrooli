// Replay the six groups driven through the former Go gate, route, cost and
// reviewer code. Freeze order separately from the order of today's tools.
import fs from 'node:fs';
import { decide } from './rules.mjs';
import { lines, factsOf, fits } from './differences.mjs';
const read = file => JSON.parse(fs.readFileSync(new URL(file,import.meta.url)));
const set = read('../api/internal/safety/rules.json');
const { tools: ids, answers } = read('frozen.json');
const differences = read('differences.json');
const manifest = read('../api/internal/capability/manifests.seed.json').manifests;
const catalog = new Map(manifest.map(m => [m.id, {...m, consent_today:m.consent_weight}]));
const tools = {tools:ids.map(id => catalog.get(id))};
const counts = {}, used = new Set();
let n=0, changed=0;
for (const [group,x] of lines(differences,tools)) {
 const index=counts[group]||0, old=answers[group][index];
 counts[group]=index+1;
 if (!old) throw new Error('missing frozen answer '+group+' '+index);
 n++;
 const facts=factsOf(differences,tools,x);
 const result=decide(set,facts);
 const level={allow:0,ask:1,refuse:2}[result.verdict], prior={'.':0,'?':1,'!':2,'*':0}[old];
 const reasons=result.because.map(r=>r.id);
 if (level<prior) throw new Error(`unexpected loosening at ${group} ${index}: ${old} -> ${result.verdict} ${JSON.stringify(x)}`);
 if (old==='*' && level===0 && !decide(set,{...facts,stage:'kept',act:'show'}).must.includes('cover'))
   throw new Error('removed cover at '+group+' '+index);
 const matching=differences.may.filter(d=>d.way==='tighter'&&fits(d.when,x)&&d.rows.some(id=>reasons.includes(id)||id==='mark-made'&&result.must.includes('mark')));
 if (level>prior) {
  changed++;
  if (!matching.length)
   throw new Error(`unexpected restriction at ${group} ${index}: ${old} -> ${reasons} ${JSON.stringify(x)}`);
 }
 for(const d of matching)if(level>prior||result.must.some(m=>['discard','mark','record'].includes(m)))used.add(d.id);
 if(process.argv.includes('--cases'))process.stdout.write(JSON.stringify({facts,verdict:result.verdict,must:result.must})+'\n');
}
for(const [key,expected] of Object.entries(answers)) if(counts[key]!==expected.length)throw new Error('dropped cases: '+key);
for(const d of differences.may)if(d.way==='tighter'&&!used.has(d.id))throw new Error('unused difference: '+d.id);
if(!process.argv.includes('--cases'))console.log(n+' frozen answers, '+changed+' stricter decisions, no loosened safeguards');
