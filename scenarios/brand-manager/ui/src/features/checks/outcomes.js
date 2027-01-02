"use strict";
/* ---------- five questions about every app ---------- */
const byApp = (s) =>
    B.find((b) => b.apps.includes(s)) || (APP[s] ? discovered(APP[s]) : null),
  real = (s) => cap(s.replaceAll("-", " ")),
  QS = ["icon", "tab", "name", "link", "ver"];
const Q = {
  icon: {
    h: "Does it have its own icon?",
    s: "Own icon",
    d: "So people can tell it from every other app.",
  },
  tab: {
    h: "Can you find it in a row of tabs?",
    s: "Seen in tabs",
    d: "Visibility on light and dark browsers.",
  },
  name: {
    h: "Does the phone show its real name?",
    s: "Real name",
    d: "The word under the icon, not the code name.",
  },
  link: {
    h: "Does a shared link look right?",
    s: "Shared link",
    d: "The picture and words people see in a chat.",
  },
  ver: {
    h: "Is it the approved version?",
    s: "Up to date",
    d: "Compares the files in the app with the brand.",
  },
};
const MUTE = {};
let checking = false;
function ans(a, q) {
  const result = a.answers?.[q];
  if (!result || !["", "b", "w", "q"].includes(result.k) || !result.t)
    return { k: "q", t: a.unavailable || "Not checked." };
  // A local policy change only takes effect when the catalog confirms it.
  return result.k === "q" && MUTE[a.s + "|" + q]
    ? { ...result, mute: true }
    : result;
}
const isBad = (r) => r.k == "b" || r.k == "w",
  issues = (a) => QS.filter((q) => isBad(ans(a, q)));
const badPlaces = (b) =>
  b.apps.reduce((n, s) => n + (!APP[s] ? 0 : issues(APP[s]).length), 0);
// Apps without a web page can still have broken pinned files or legacy
// target assets. Keep their findings visible without offering web delivery.
const checkedApps = () =>
  D.apps.filter(
    (a) => !a.unavailable && (a.k !== "na" || a.brand || issues(a).length),
  );
const checkedOutside = (a) => a.external ?? OUT.has(a.s);
const allBad = (q) => checkedApps().filter((a) => isBad(ans(a, q)));
const repairableApps = (q) => allBad(q).filter((a) => a.k !== "na");

function checkSummary(answers) {
  const problems = answers.filter(isBad).length;
  const skipped = answers.filter((answer) => answer.k === "q").length;
  const parts = [];
  if (problems) parts.push(pl(problems, "issue") + " to fix");
  if (skipped) parts.push(skipped + " skipped");
  return parts.join(" · ") || "All five passed";
}

// A release decision and a complete set of observations answer different
// questions. Keep warnings, missing evidence and blocked apps independent.
function releaseSummary(apps, unavailable) {
  let blocked = 0,
    skipped = 0,
    warnings = 0;
  for (const app of apps) {
    const answers = QS.map((question) => ans(app, question));
    if (answers.some((a) => a.k === "b")) blocked++;
    skipped += answers.filter((a) => a.k === "q").length;
    warnings += answers.filter((a) => a.k === "w").length;
  }
  const incomplete =
    unavailable > 0 || D.catalogError || checking || skipped > 0;
  const headline = blocked
    ? pl(blocked, "app") + " would stop a release."
    : incomplete
      ? "Release checks incomplete."
      : "No release blockers found in checked apps.";
  const detail = [
    warnings && pl(warnings, "warning"),
    skipped && skipped + " skipped",
  ]
    .filter(Boolean)
    .join(" · ");
  return {
    tone: blocked ? "b" : incomplete || warnings ? "w" : "o",
    headline,
    detail,
  };
}
