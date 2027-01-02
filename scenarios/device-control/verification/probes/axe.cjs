// Used by the managed driver and the isolated verification worker. Evaluate
// only after injecting the matching asset into a fresh, isolated CDP world.
"use strict";
const axeVersion = "4.11.4";
const axeSHA256 = "fb83a4378d978ecb7d2dae48a3a3778a84c971ac692f3afd45d714fba89c0f0d";
const axeExpression = `(async () => {
    if (axe.version !== ${JSON.stringify(axeVersion)}) throw Error("Unexpected axe version");
    const result = await axe.run(document, {
      runOnly:{type:"tag", values:["wcag2a","wcag2aa","wcag21a","wcag21aa","wcag22aa"]},
      iframes:false, resultTypes:["violations"]
    });
    return {version:axe.version, passes:result.passes.length,
      incomplete:result.incomplete.map(v => v.id),
      violations:result.violations.map(v => ({id:v.id, count:v.nodes.length}))};
  })()`;

function count(value, unit) {
  return value + " " + unit + (value === 1 ? "" : "s");
}

function accessibilityDetail({version, passes, violations, incomplete}) {
  // Only axe's own rule IDs and counts may leave the browser. Never copy
  // selectors, HTML, snippets or page-authored diagnostics into a report.
  const details = ["axe " + version, count(passes, "rule") + " passed"];
  if (violations.length) {
    const issues = violations.slice(0, 12).map(v => v.id + " (" + count(v.count, "element") + ")");
    if (violations.length > issues.length) issues.push("+" + (violations.length - issues.length) + " more");
    details.push(count(violations.length, "failed rule"), issues.join(", "));
  }
  const review = incomplete.slice(0, 6);
  if (incomplete.length > review.length) review.push("+" + (incomplete.length - review.length) + " more");
  details.push(count(incomplete.length, "incomplete rule") + (review.length ? " (" + review.join(", ") + ")" : ""));
  return details.join(" · ");
}

module.exports = { axeVersion, axeSHA256, axeExpression, accessibilityDetail, count };
