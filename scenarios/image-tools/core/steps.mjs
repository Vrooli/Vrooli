/* The step rules, in the language the studio runs in. Same rules as Steps.lean; replay.mjs proves they agree on every vector.
   Nothing here knows a tool, a model or a screen by name. */
const look=prev=>u=>u[0]==='blob'?`b${u[1]}`:`s${prev[u[1]]??0}`;
/** What the picture is after each step: everything that went into it, as one string. Swap in a real hash on the server. */
export function recipes(photo,steps,hash=x=>x){let base=String(photo);const all=[];for(const s of steps){if(!s.off)base=hash(`(${s.tool}|${s.conf}|${s.maker}|${base}|${s.uses.map(look(all))})`);all.push(base)}return all}
export const stateOf=(recipe,s)=>s.off?'off':!s.slow?'quick':s.made==null?'waiting':s.made===recipe?'good':'old';
export const states=(photo,steps,hash)=>recipes(photo,steps,hash).map((r,i)=>stateOf(r,steps[i]));
/** The steps that "make what is missing" would run, in order. */
export const todo=(photo,steps,hash)=>states(photo,steps,hash).map((x,i)=>x==='waiting'||x==='old'?i:-1).filter(i=>i>=0);
export const remake=(photo,steps,hash)=>{const r=recipes(photo,steps,hash);return steps.map((s,i)=>['waiting','old'].includes(stateOf(r[i],s))?{...s,made:r[i]}:s)};
/** May this maker start now? If not, the reason the person reads. */
export const may=(a,m)=>!a.brings.every(k=>m.can.includes(k))?'clash':m.online&&a.private?'staysHome':m.online&&!a.allowed?'notAllowed':!m.room?'tooBig':!m.here?'getIt':a.limit<m.cents?'askFirst':'ok';
const better=(a,b)=>(b.wins+1)*(a.tries+2)<(a.wins+1)*(b.tries+2);
/** Picked for you: the best record among those that may start now. On a tie the first in the list. */
export const choose=(a,makers)=>makers.filter(m=>may(a,m)==='ok').reduceRight((b,m)=>b&&better(b,m)?b:m,null);
/** Oldest first, drop spare results until enough is free. What is shown or kept is never touched. */
export function sweep(need,results){const left=[];for(const r of results){if(need>0&&!r.picked&&!r.kept)need-=r.size;else left.push(r)}return left}
