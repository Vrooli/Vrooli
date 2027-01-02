import { fireEvent, screen, within } from "@testing-library/react";
import { expect, it } from "vitest";
import en from "../../i18n/locales/en.json";
import { open } from "../../test-utils/training";

const copy = en.studioTraining.comparisonChecks;
const reading = {
  id: "case-0001",
  original: "Keep the date.",
  goal: "Keep the date.",
  a: "In April.",
  b: "In May.",
};
const rejectedPilotDiagnostics = {
  evaluated: 14,
  bothPassed: 0,
  neitherPassed: 14,
  split: 0,
  issues: [
    { code: "format", count: 1 },
    { code: "facts", count: 7 },
    { code: "vocabulary", count: 3 },
    { code: "consent", count: 4 },
  ],
};
const fill = (template: string, values: Record<string, string | number>) =>
  Object.entries(values).reduce(
    (text, [key, value]) =>
      text.split("{{" + key + "}}").join(String(value)),
    template,
  );

it("shows a compact summary, top flag and counts before the disclosure", async () => {
  open("/private-id/compare", {
    "jobs/alpha/comparison": {
      cases: [{ ...reading, vote: "reject" }],
      eligible: false,
      diagnostics: rejectedPilotDiagnostics,
    },
  });
  const section = await screen.findByRole("region", { name: copy.heading });
  expect(within(section).getByText(copy.heading)).toBeVisible();
  expect(
    within(section).getByText(
      fill(copy.summary, {
        evaluated: 14,
        bothPassed: 0,
        neitherPassed: 14,
        split: 0,
      }),
    ),
  ).toBeVisible();
  expect(within(section).queryByText(copy.allFailed)).toBeNull();
  expect(within(section).getByText(copy.blindNote)).toBeVisible();
  const topFlag = section.querySelector(".tr-topflag");
  expect(topFlag).toBeVisible();
  expect(topFlag).toHaveTextContent(copy.topFlag);
  expect(topFlag).toHaveTextContent(copy.factsLabel);
  expect(topFlag).toHaveTextContent(
    fill(copy.issueCount, { count: 7, evaluated: 14 }),
  );
  expect(within(section).getByText(copy.flagsNote)).toBeVisible();

  const details = section.querySelector("details");
  expect(details).not.toBeNull();
  expect(details).not.toHaveAttribute("open");
  const summary = within(details as HTMLElement).getByText(
    fill(copy.allFlags, { count: 4 }),
  );
  expect(summary).toBeVisible();
  fireEvent.click(summary);
  expect(details).toHaveAttribute("open");

  const items = within(details as HTMLElement).getAllByRole("listitem");
  expect(items).toHaveLength(4);
  expect(items[0]).toHaveTextContent(copy.factsLabel);
  expect(items[0]).toHaveTextContent(fill(copy.issueCount, { count: 7, evaluated: 14 }));
  expect(items[0]).toHaveTextContent(copy.factsDetail);
  expect(items[0]).toHaveTextContent(copy.factsStep);
  expect(items[1]).toHaveTextContent(copy.consentLabel);
  expect(items[1]).toHaveTextContent(fill(copy.issueCount, { count: 4, evaluated: 14 }));
  expect(items[2]).toHaveTextContent(copy.vocabularyLabel);
  expect(items[2]).toHaveTextContent(fill(copy.issueCount, { count: 3, evaluated: 14 }));
  expect(items[3]).toHaveTextContent(copy.formatLabel);
  expect(items[3]).toHaveTextContent(fill(copy.issueCount, { count: 1, evaluated: 14 }));
  expect(within(details as HTMLElement).getAllByText(copy.nextStep)).toHaveLength(4);
});

it("treats missing diagnostics as unavailable instead of zeroes", async () => {
  open("/private-id/compare", {
    "jobs/alpha/comparison": { cases: [reading] },
  });
  const section = await screen.findByRole("region", { name: copy.heading });
  expect(within(section).getByText(copy.unavailable)).toBeVisible();
  expect(within(section).queryByText(copy.allFlags.replace("{{count}}", "4"))).toBeNull();
  expect(section.querySelector("details")).toBeNull();
  expect(section.textContent).not.toMatch(/\b0\b/);
  expect(section.textContent).not.toContain("checked cases");
});

it("treats malformed or unrun diagnostics as unavailable instead of zeroes", async () => {
  open("/private-id/compare", {
    "jobs/alpha/comparison": {
      cases: [reading],
      diagnostics: { evaluated: 0, bothPassed: 0, neitherPassed: 0, split: 0, issues: [] },
    },
  });
  const section = await screen.findByRole("region", { name: copy.heading });
  expect(within(section).getByText(copy.unavailable)).toBeVisible();
  expect(section.textContent).not.toMatch(/\b0\b/);
});

it("never reveals model identities, arm-specific counts, raw notes or promotion changes", async () => {
  const secrets = {
    baseModel: "SECRET-BASE-MODEL",
    candidateModel: "SECRET-CANDIDATE-MODEL",
    graderNote: "RAW-GRADER-NOTE",
    diagnosticNote: "RAW-DIAGNOSTIC-NOTE",
    responseNote: "RAW-RESPONSE-NOTE",
    decision: "PROMOTE-SECRET",
  };
  open("/private-id/compare", {
    "jobs/alpha/comparison": {
      cases: [
        {
          ...reading,
          notes: secrets.graderNote,
          metrics: { base_passed: 11, candidate_passed: 12 },
        },
      ],
      diagnostics: {
        ...rejectedPilotDiagnostics,
        model: secrets.baseModel,
        arms: [{ model: secrets.candidateModel, passed: 11 }],
        notes: secrets.diagnosticNote,
      },
      base_model: secrets.baseModel,
      candidate_model: secrets.candidateModel,
      base_metrics: { passed: 11 },
      candidate_metrics: { passed: 12 },
      preferred: "candidate",
      decision: secrets.decision,
      notes: secrets.responseNote,
    },
  });
  const section = await screen.findByRole("region", { name: copy.heading });
  expect(section).toBeVisible();
  const page = document.body.textContent || "";
  for (const secret of Object.values(secrets)) {
    expect(page).not.toContain(secret);
  }
  expect(page).not.toContain("base_passed");
  expect(page).not.toContain("candidate_passed");
  expect(section.textContent).not.toMatch(/\b11\b|\b12\b/);
  expect(section.textContent).not.toMatch(/\bbase\b|\bcandidate\b/i);
});
