import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import enJson from "../../i18n/locales/en.json";
import {
  chapter,
  copy as c,
  guide,
  launchEditor,
  nextChapter,
  unavailable,
} from "./editorFixture";

const open = launchEditor(renderWithProviders);
const plan = JSON.stringify({
  title: "Island plan",
  continuity: "Mara arrives at dawn. The ferry leaves at noon.",
  chapters: [
    { title: "Arrival", brief: "Mara lands.", carry: "She carries a red bag." },
    { title: "The climb", brief: "Mara climbs.", carry: "She has one map." },
  ],
});
const response = (findings: unknown[]) => ({
  workflow: "manuscript-continuity-audit",
  status: "complete",
  notice: "Advisory local-only comparison.",
  planTitle: "Island plan",
  role: "write.default",
  localOnly: true,
  cpuOnly: false,
  uploaded: false,
  stored: false,
  automaticApproval: false,
  humanReview: "required",
  decision: "none",
  guarantee: "none",
  summary: {
    chaptersRequested: 1,
    chaptersAudited: 1,
    assertions: findings.length,
    skipped: 0,
  },
  chapters: [
    {
      chapter: 1,
      title: "Arrival",
      headingLine: 1,
      status: "complete",
      findings,
    },
  ],
});

const finding = {
  kind: "setting",
  severity: "major",
  summary: "The bag changes colour.",
  explanation: "The plan says the bag is red.",
  actualQuote: "Take route 7.",
  planQuote: "She carries a red bag.",
  chapter: 1,
  chapterTitle: "Arrival",
  line: 4,
  endLine: 4,
  chapterLine: 3,
  planField: "chapters[1].carry",
  planLine: 6,
};

async function choosePlan(text = plan, name = "plan.json") {
  const file = new File([text], name, { type: "application/json" });
  Object.defineProperty(file, "text", { value: () => Promise.resolve(text) });
  fireEvent.change(screen.getByLabelText(c.planAuditFile, { exact: false }), {
    target: { files: [file] },
  });
  await waitFor(() =>
    expect(screen.getByRole("button", { name: c.planAuditAction })).toBeEnabled(),
  );
}

it("checks the matching current chapter against a local plan after explicit action", async () => {
  const { calls } = open(
    "proof?mode=Continuity",
    ({ path, method }) =>
      path === "/manuscript/audit" && method === "POST"
        ? response([finding])
        : undefined,
  );
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  expect(calls.some((call) => call.path === "/manuscript/audit")).toBe(false);
  await choosePlan();
  fireEvent.click(screen.getByRole("button", { name: c.planAuditAction }));
  await screen.findByRole("heading", {
    name: new RegExp(c.planAuditFindings),
  });
  expect(screen.getByText(finding.actualQuote)).toBeVisible();
  expect(screen.getByText(finding.planQuote)).toBeVisible();
  expect(screen.getByText(finding.summary)).toBeVisible();
  const rendered = document.body.textContent;
  expect(rendered).toContain(c.planAuditLocation);
  expect(rendered).toContain(c.planAuditPlanLocation);
  expect(screen.getAllByText(c.planAuditLimitations).length).toBeGreaterThan(0);
  const body = calls.find((call) => call.path === "/manuscript/audit")?.body;
  expect(body?.chapter).toBe(1);
  expect(body?.manuscript).toBe(
    "## Arrival\n\nTake route 7. Take the ferry. Take exit 3.",
  );
});

it("reports no findings without treating them as approval", async () => {
  open("proof?mode=Continuity", ({ path, method }) =>
    path === "/manuscript/audit" && method === "POST"
      ? response([])
      : undefined,
  );
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await choosePlan();
  fireEvent.click(screen.getByRole("button", { name: c.planAuditAction }));
  await screen.findByRole("heading", { name: c.planAuditNoFindings });
  expect(screen.getAllByText(c.planAuditLimitations).length).toBeGreaterThan(0);
});

it("invalidates an earlier result when the plan changes", async () => {
  open("proof?mode=Continuity", ({ path, method }) =>
    path === "/manuscript/audit" && method === "POST"
      ? response([finding])
      : undefined,
  );
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await choosePlan();
  fireEvent.click(screen.getByRole("button", { name: c.planAuditAction }));
  await screen.findByText(finding.summary);
  const changed = plan.replace("red bag", "blue bag");
  await choosePlan(changed, "plan-v2.json");
  await screen.findByText(c.planAuditStale);
  expect(screen.queryByText(finding.summary)).toBeNull();
});

it("shows an unavailable failure and allows retry", async () => {
  let attempts = 0;
  const { calls } = open("proof?mode=Continuity", ({ path, method }) => {
    if (path === "/manuscript/audit" && method === "POST") {
      attempts += 1;
      return attempts === 1 ? unavailable() : response([]);
    }
  });
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await choosePlan();
  fireEvent.click(screen.getByRole("button", { name: c.planAuditAction }));
  await screen.findByRole("alert");
  fireEvent.click(screen.getByRole("button", { name: c.planAuditRetry }));
  await screen.findByRole("heading", { name: c.planAuditNoFindings });
  expect(calls.filter((call) => call.path === "/manuscript/audit")).toHaveLength(2);
});


async function loadPlan(text: string, name = "plan.json") {
  const file = new File([text], name, { type: "application/json" });
  Object.defineProperty(file, "text", { value: () => Promise.resolve(text) });
  fireEvent.change(screen.getByLabelText(c.planAuditFile, { exact: false }), {
    target: { files: [file] },
  });
  await waitFor(() => expect(screen.getByText(name)).toBeVisible());
}

it("shows an immediate local comparison with real excerpts before any model call", async () => {
  const localPlan = JSON.stringify({
    title: "Island plan",
    continuity: "Mara arrives at dawn.",
    chapters: [
      {
        title: "Arrival",
        brief: "Mara lands.",
        carry: "She carries a red bag.",
        minWords: 100,
        anchors: ["red bag"],
      },
      {
        title: "The climb",
        brief: "Mara climbs.",
        carry: "She has one map.",
        minWords: 100,
      },
    ],
  });
  const { calls } = open(
    "proof?mode=Continuity",
    ({ path, method }) =>
      path === "/manuscript/audit" && method === "POST"
        ? response([])
        : undefined,
  );
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await loadPlan(localPlan);
  await screen.findByText(c.planLocalTitle);
  await waitFor(() =>
    expect(screen.getAllByText(c.planLocalKindWordCount).length).toBeGreaterThan(0),
  );
  expect(calls.some((call) => call.path === "/manuscript/audit")).toBe(false);
  expect(screen.getByText(c.planLocalKindMissingAnchor)).toBeVisible();
  const anchorSummary = screen
    .getByText(c.planLocalKindMissingAnchor)
    .closest("summary");
  if (!anchorSummary) throw Error("missing summary");
  expect(anchorSummary.textContent).toContain(c.planLocalAnchorMissing);
  expect(screen.getByText(c.planLocalHelp)).toBeVisible();
  const help = screen.getByText(c.planLocalHelp).closest("details");
  expect(help?.hasAttribute("open")).toBe(false);
  fireEvent.click(anchorSummary);
  expect(anchorSummary.parentElement?.hasAttribute("open")).toBe(true);
  expect(screen.getByText(c.planLocalAnchorNote)).toBeVisible();
  expect(screen.getAllByText(/Take route 7\./).length).toBeGreaterThan(0);
  expect(screen.getByText(c.planAuditSemanticTitle)).toBeVisible();
});

it("matches a chapter-number prefix only for the planned chapter number and sends the original text", async () => {
  const numbered = { ...chapter, title: "1. Arrival" };
  const { calls } = open(
    "proof?mode=Continuity",
    ({ path, method }) =>
      path === "/manuscript/audit" && method === "POST"
        ? response([])
        : undefined,
    numbered,
  );
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await choosePlan();
  expect(screen.queryByText(c.planLocalKindMissing)).toBeNull();
  expect(screen.queryByText(c.planLocalKindExtra)).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: c.planAuditAction }));
  await screen.findByRole("heading", { name: c.planAuditNoFindings });
  const body = calls.find((call) => call.path === "/manuscript/audit")?.body;
  expect(body?.chapter).toBe(1);
  expect(body?.plan).toBe(plan);
  expect(body?.manuscript).toBe(
    "## 1. Arrival\n\nTake route 7. Take the ferry. Take exit 3.",
  );
});

it("sends only a non-first numbered chapter even when siblings have private text", async () => {
  const current = {
    ...chapter,
    title: "2. The climb",
    text: "Mara climbs the north ridge alone.",
  };
  const firstSibling = {
    ...nextChapter,
    id: "hill",
    title: "Arrival",
    text: "SIBLING_ONE_PRIVATE_TEXT about a red bag.",
  };
  const secondSibling = {
    ...nextChapter,
    id: "ridge",
    title: "Epilogue",
    text: "SIBLING_TWO_PRIVATE_TEXT on the far shore.",
  };
  const projectWithSiblings = {
    ...guide,
    pieces: [
      current,
      firstSibling,
      secondSibling,
      { ...chapter, id: "deleted", cut: true },
    ],
  };
  const { calls } = open(
    "proof?mode=Continuity",
    ({ path, method }) => {
      if (path === "/manuscript/audit" && method === "POST") return response([]);
      if (method !== "GET") return undefined;
      if (path === "/pieces/hill") return firstSibling;
      if (path === "/pieces/ridge") return secondSibling;
      if (path === "/projects/guide") return projectWithSiblings;
    },
    current,
  );
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await choosePlan();
  await screen.findByText(c.planLocalKindExtra);
  expect(calls.some((call) => call.path === "/pieces/hill")).toBe(true);
  expect(calls.some((call) => call.path === "/pieces/ridge")).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: c.planAuditAction }));
  await screen.findByRole("heading", { name: c.planAuditNoFindings });
  const body = calls.find((call) => call.path === "/manuscript/audit")?.body;
  expect(body?.chapter).toBe(2);
  expect(body?.plan).toBe(plan);
  expect(body?.manuscript).toBe(
    "## 2. The climb\n\nMara climbs the north ridge alone.",
  );
  expect(String(body?.manuscript)).not.toContain("SIBLING_ONE_PRIVATE_TEXT");
  expect(String(body?.manuscript)).not.toContain("SIBLING_TWO_PRIVATE_TEXT");
});

it("rejects wrong chapter numbering and ambiguous matches", async () => {
  const wrong = open(
    "proof?mode=Continuity",
    undefined,
    { ...chapter, title: "2. Arrival" },
  );
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await loadPlan(plan);
  await screen.findByText(c.planAuditNoChapter);
  expect(screen.getByRole("button", { name: c.planAuditAction })).toBeDisabled();
  expect(wrong.calls.some((call) => call.path === "/manuscript/audit")).toBe(false);
});

it("blocks an ambiguous plan match", async () => {
  const ambiguousPlan = JSON.stringify({
    title: "Island plan",
    continuity: "Mara arrives at dawn.",
    chapters: [
      { title: "1. Arrival", brief: "Mara lands.", carry: "Red bag." },
      { title: "Arrival", brief: "Mara climbs.", carry: "One map." },
    ],
  });
  open("proof?mode=Continuity");
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await loadPlan(ambiguousPlan);
  await screen.findByText(c.planAuditAmbiguousChapter);
  expect(screen.getByRole("button", { name: c.planAuditAction })).toBeDisabled();
});

it("never shows an all-clear when the active manuscript fetch fails or mismatches", async () => {
  open("proof?mode=Continuity", ({ path, method }) =>
    path === "/pieces/hill" && method === "GET" ? unavailable() : undefined,
  );
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await loadPlan(plan);
  await waitFor(() =>
    expect(document.body.textContent).toContain(c.planLocalLoadFailed),
  );
  expect(screen.queryByText(c.planLocalNoIssues)).toBeNull();
  expect(screen.getAllByRole("alert").length).toBeGreaterThan(0);
});

it("refreshes the local comparison after the active manuscript changes", async () => {
  let hillText = "Follow the switchbacks.";
  const localPlan = JSON.stringify({
    title: "Island plan",
    continuity: "Mara arrives at dawn.",
    chapters: [
      { title: "Arrival", brief: "Mara lands.", carry: "Red bag." },
      { title: "The climb", brief: "Mara climbs.", carry: "One map.", minWords: 5 },
    ],
  });
  open("proof?mode=Continuity", ({ path }) =>
    path === "/pieces/hill" ? { ...nextChapter, text: hillText } : undefined,
  );
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await loadPlan(localPlan);
  await screen.findByText(c.planLocalKindWordCount);
  hillText = "Follow the long switchbacks up the ridge.";
  fireEvent.click(screen.getByRole("button", { name: c.planLocalRefresh }));
  await screen.findByText(c.planLocalNoIssues);
  expect(screen.queryByText(c.planLocalKindWordCount)).toBeNull();
});

const skippedEvidence = {
  actualQuote: "Take route 7.",
  planQuote: "She carries a red bag.",
  line: 4,
  planField: "chapters[1].carry",
  planLine: 6,
};

const withSkips = (skipped: unknown[]) => ({
  ...response([]),
  summary: { ...response([]).summary, skipped: skipped.length },
  chapters: [
    {
      chapter: 1,
      title: "Arrival",
      headingLine: 1,
      status: "complete",
      findings: [],
      skipped,
    },
  ],
});

it("shows omitted uncertain passages collapsed and separate from findings", async () => {
  open("proof?mode=Continuity", ({ path, method }) =>
    path === "/manuscript/audit" && method === "POST"
      ? withSkips([
          {
            reason: "independent countercheck abstained because compatibility is possible",
            evidence: skippedEvidence,
          },
        ])
      : undefined,
  );
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await choosePlan();
  fireEvent.click(screen.getByRole("button", { name: c.planAuditAction }));
  await screen.findByRole("heading", { name: c.planAuditNoFindings });
  expect(screen.getByText(c.planAuditNoFindingsWithSkips)).toBeVisible();
  expect(document.body.textContent).not.toContain(c.planAuditSkipped);
  expect(screen.queryByText(/independent countercheck abstained/)).toBeNull();

  const summary = screen.getByText(c.planAuditUncertain);
  const details = summary.closest("details");
  if (!details) throw Error("missing uncertain details");
  expect(details.className).toContain("pfPlanUncertain");
  expect(details.hasAttribute("open")).toBe(false);
  expect(details.closest(".pfPlanResults > .pfPlanUncertain")).toBe(details);

  fireEvent.click(summary);
  expect(details.hasAttribute("open")).toBe(true);
  expect(screen.getByText(c.planAuditUncertainIntro)).toBeVisible();
  expect(screen.getByText(skippedEvidence.actualQuote)).toBeVisible();
  expect(screen.getByText(skippedEvidence.planQuote)).toBeVisible();
  expect(document.body.textContent).toContain(c.planAuditLocation);
  expect(document.body.textContent).toContain(c.planAuditPlanLocation);
  expect(screen.getByText(c.planAuditActual)).toBeVisible();
  expect(screen.getByText(c.planAuditPlan)).toBeVisible();
  expect(document.querySelector(".pfPlanUncertain mark")).toBeNull();
});

it("clarifies omitted skips without evidence do not create uncertain passages", async () => {
  open("proof?mode=Continuity", ({ path, method }) =>
    path === "/manuscript/audit" && method === "POST"
      ? withSkips([{ reason: "finding limit reached" }])
      : undefined,
  );
  fireEvent.click(await screen.findByRole("button", { name: c.planAuditOpen }));
  await choosePlan();
  fireEvent.click(screen.getByRole("button", { name: c.planAuditAction }));
  await screen.findByRole("heading", { name: c.planAuditNoFindings });
  expect(screen.getByText(c.planAuditNoFindingsWithSkips)).toBeVisible();
  expect(document.body.textContent).toContain(c.planAuditSkipped);
  expect(screen.queryByText(/finding limit reached/)).toBeNull();
  expect(document.querySelector(".pfPlanUncertain")).toBeNull();
});

it("counts only skips without evidence in the omitted comparison count", async () => {
  await setLocale("en");
  open("proof?mode=Continuity", ({ path, method }) =>
    path === "/manuscript/audit" && method === "POST"
      ? withSkips([
          { reason: "finding limit reached" },
          { reason: "independent countercheck abstained", evidence: skippedEvidence },
        ])
      : undefined,
  );
  fireEvent.click(await screen.findByRole("button", { name: "Check against a plan" }));
  const file = new File([plan], "plan.json", { type: "application/json" });
  Object.defineProperty(file, "text", { value: () => Promise.resolve(plan) });
  const en = enJson.studioEditor;
  fireEvent.change(screen.getByLabelText(en.planAuditFile, { exact: false }), {
    target: { files: [file] },
  });
  const check = screen.getByRole("button", { name: "Check plan" });
  await waitFor(() => expect(check).toBeEnabled());
  fireEvent.click(check);
  await screen.findByRole("heading", { name: "No contradictions found." });
  expect(screen.getByText(en.planAuditSkipped.replace("{{count}}", "1"))).toBeVisible();
  expect(screen.getByText(en.planAuditUncertain.replace("{{count}}", "1"))).toBeVisible();
  expect(document.querySelectorAll(".pfPlanUncertainItem")).toHaveLength(1);
});

it("labels finding and skipped lines within the current chapter", async () => {
  await setLocale("en");
  const en = enJson.studioEditor;
  const wholeBookFinding = {
    ...finding,
    chapter: 2,
    chapterTitle: "The climb",
    line: 42,
    chapterLine: 3,
  };
  const bookResponse = {
    ...response([wholeBookFinding]),
    chapters: [
      {
        chapter: 2,
        title: "The climb",
        headingLine: 40,
        status: "complete",
        findings: [wholeBookFinding],
        skipped: [
          {
            reason: "independent countercheck abstained",
            evidence: {
              actualQuote: "Take route 7.",
              planQuote: "She carries a red bag.",
              line: 47,
              planField: "chapters[1].carry",
              planLine: 6,
            },
          },
        ],
      },
    ],
  };
  open(
    "proof?mode=Continuity",
    ({ path, method }) =>
      path === "/manuscript/audit" && method === "POST"
        ? bookResponse
        : undefined,
    { ...chapter, title: "2. The climb" },
  );
  fireEvent.click(
    await screen.findByRole("button", { name: en.planAuditOpen }),
  );
  const file = new File([plan], "plan.json", { type: "application/json" });
  Object.defineProperty(file, "text", { value: () => Promise.resolve(plan) });
  fireEvent.change(screen.getByLabelText(en.planAuditFile, { exact: false }), {
    target: { files: [file] },
  });
  await waitFor(() =>
    expect(screen.getByRole("button", { name: en.planAuditAction })).toBeEnabled(),
  );
  fireEvent.click(screen.getByRole("button", { name: en.planAuditAction }));
  await screen.findByRole("heading", {
    name: en.planAuditFindings.replace("{{count}}", "1"),
  });
  expect(
    screen.getByText(
      en.planAuditLocation
        .replace("{{title}}", "The climb")
        .replace("{{line}}", "3"),
    ),
  ).toBeVisible();
  expect(document.body.textContent).not.toContain("line 42");
  const summary = screen.getByText(en.planAuditUncertain.replace("{{count}}", "1"));
  fireEvent.click(summary);
  expect(
    screen.getByText(
      en.planAuditLocation
        .replace("{{title}}", "The climb")
        .replace("{{line}}", "8"),
    ),
  ).toBeVisible();
  expect(document.body.textContent).not.toContain("line 47");
});
