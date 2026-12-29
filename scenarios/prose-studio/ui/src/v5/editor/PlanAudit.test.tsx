import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { copy as c, launchEditor, unavailable } from "./editorFixture";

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
  expect(String(body?.manuscript)).toContain("## Arrival");
  expect(String(body?.manuscript)).toContain("## The climb");
  expect(body?.manuscript).toBe(
    "## Arrival\n\nTake route 7. Take the ferry. Take exit 3.\n\n## The climb\n\nFollow the switchbacks.",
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
