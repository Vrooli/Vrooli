// Every line of the table of today's answers, as facts, through the new rules. The Go test uses the same file with today's frozen answers beside it.
export function* lines(D, T) {
  const tools = Object.fromEntries(T.tools.map(t => [t.id, t])), all = c => c === 'tool' ? Object.keys(tools) : D.columns[c];
  for (const [group, vary] of Object.entries(D.groups)) {
    let l = [{ ...D.rest }]; for (const c in vary) l = l.flatMap(x => (vary[c] === '*' ? all(c) : vary[c]).map(v => ({ ...x, [c]: v })));
    for (const x of l) { const t = tools[x.tool]; for (const k in D.from_tool) x[k] = t[D.from_tool[k]] || 'none'; const away = ['rented','online'].includes(x.place), clip = (t.io?.output?.kind || t.gives) === 'video';
    x.confirm = x.stage==='before'&&((x.weight==='high'&&(x.tier==='public'||away||clip))||(x.weight==='low'&&away&&x.real!=='no'))?'yes':'no';
    // Simulated checker output for the legacy paths that always checked a
    // video source and refused an age finding, even after a profile change.
    x.veto = clip && x.weight==='high' && ['before','after'].includes(x.stage) &&
      (x.checker==='none'||x.sexual==='unseen'||x.sexual==='yes'&&x.young!=='no')?'yes':'no';
    yield [group, x]; }
  }
}
export const factsOf = (D, T, x) => Object.fromEntries(Object.entries(D.facts).map(([k, f]) => {
  for (const c in f.unless) if (x[c] in f.unless[c]) return [k, f.unless[c][x[c]]];
  const v = f.always ?? (f.tool ? x[f.tool] : x[f.column]); return [k, f.as?.[v] ?? v];
}));
export const fits = (when, x) => when.some(w => Object.entries(w).every(([c, vs]) => vs.includes(x[c])));
