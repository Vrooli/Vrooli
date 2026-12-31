// Posts stay in one ledger so receipts, spacing and results remain enforceable
// across campaigns. Channels, preferences and the pause switch are shared.
export function campaignView(all) {
  const posts = all.posts.filter((p) => !p.campaign || p.campaign === all.name);
  const ids = new Set(posts.map((p) => p.id));
  return {
    ...all,
    posts,
    msgs: all.msgs.filter((m) => ids.has(m.from)),
    checks: all.checks.filter((c) => ids.has(c.id)),
  };
}
export function mergeCampaign(all, fields) {
  const next = { ...all, ...fields };
  const foreign = all.posts.filter(
    (p) => p.campaign && p.campaign !== all.name,
  );
  const ids = new Set(foreign.map((p) => p.id));
  if (fields.posts)
    next.posts = [
      ...foreign,
      ...fields.posts.map((p) => ({ ...p, campaign: all.name })),
    ];
  if (fields.msgs)
    next.msgs = [...all.msgs.filter((m) => ids.has(m.from)), ...fields.msgs];
  if (fields.checks)
    next.checks = [
      ...all.checks.filter((c) => ids.has(c.id)),
      ...fields.checks,
    ];
  return next;
}
export function switchCampaign(all, target) {
  const { name, url, goal, broken = false } = all;
  const campaigns = [
    ...(all.campaigns || []).filter((c) => c.name !== target.name),
    { name, url, goal, broken },
  ];
  return {
    ...all,
    name: target.name,
    goal: target.goal,
    url: target.url,
    broken: !!target.broken,
    campaigns,
    posts: all.posts.map((p) => (p.campaign ? p : { ...p, campaign: name })),
  };
}
