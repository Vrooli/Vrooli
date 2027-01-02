import fs from 'node:fs';import * as K from './steps.mjs';
const V=JSON.parse(fs.readFileSync(new URL('./vectors.json',import.meta.url))),bad=[];const same=(n,a,b)=>JSON.stringify(a)===JSON.stringify(b)||bad.push(`${n}: ${JSON.stringify(a)} should be ${JSON.stringify(b)}`);
for(const c of V.changes){const done=K.remake(1,c.before),now=c.after.map(x=>({...x.step,made:x.from==null?null:done[x.from]?.made??null}));same(c.name,K.states(1,now),c.states)}
for(const c of V.makers){same(c.name+' (reasons)',c.makers.map(m=>K.may(c.ask,m)),c.why);same(c.name,K.choose(c.ask,c.makers)?.id??null,c.chosen)}
for(const c of V.sweeps)same('sweep '+c.need,K.sweep(c.need,c.results).map(r=>r.id),c.left);
if(bad.length){console.error(bad.join('\n'));process.exit(1)}console.log(`${V.changes.length+V.makers.length+V.sweeps.length} cases agree`);
