// Build both axes from identical buckets. UTC days include the partial day
// that the server read. Date strings remain sortable across month boundaries.
export function resultReport(report, posts, length, goal) {
  const kinds = [
    "views",
    "visit",
    goal === "Grow a waitlist" ? "signup" : "activation",
    "order",
  ];
  const names = [
    "Views",
    "Visits",
    kinds[2] === "signup" ? "Sign-ups" : "First uses",
    "Orders",
  ];
  const date = report.through.slice(0, 10);
  const dates = Array.from({ length }, (_, i) =>
    new Date(Date.parse(date) - (length - i - 1) * 86400000)
      .toISOString()
      .slice(0, 10),
  );
  const byId = new Map(
    posts.filter((p) => p.st === "Published").map((p) => [p.id, p]),
  );
  const daily = kinds.map(() => dates.map(() => 0));
  const rows = new Map();
  const receipts = [];
  for (const bucket of report.days) {
    const day = dates.indexOf(bucket.day),
      metric = kinds.indexOf(bucket.kind);
    const p = byId.get(bucket.postId);
    if (!p || day < 0 || metric < 0) continue;
    if (!rows.has(p.id)) rows.set(p.id, { p, n: kinds.map(() => 0) });
    rows.get(p.id).n[metric] += bucket.count;
    daily[metric][day] += bucket.count;
    receipts.push({ ...bucket, p, metric });
  }
  const totals = daily.map((values) => values.reduce((a, b) => a + b, 0));
  const data = Array.from(rows.values());
  const leadMetric = [3, 2, 1, 0].find((i) => totals[i] > 0);
  const lead = data
    .slice()
    .sort((a, b) => b.n[leadMetric] - a.n[leadMetric])[0];
  return {
    dates,
    names,
    kinds,
    daily,
    totals,
    data,
    lead,
    leadMetric,
    receipts: receipts.sort((a, b) => b.at - a.at),
  };
}

export function resultValue(values, i, rates) {
  if (!rates || i === 0) return values[i];
  const divisor = values[i === 1 ? 0 : 1];
  return divisor ? (100 * values[i]) / divisor : null;
}
