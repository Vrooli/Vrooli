import { expect, it } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import type { Feedback } from "./data";
import { AuthorChecks } from "./AuthorChecks";
import { launchEditor, chapter, copy as c } from "./editorFixture";

const entry = (text: string, message: string) => ({
  text,
  checks: [
    {
      kind: "script-timing",
      message,
      advice: "Shorten the spoken lines in the flagged beat.",
    },
  ],
});

it("shows actionable checks only for the exact inspected text and hides stale checks after edits", () => {
  const first = "First candidate text";
  const second = "Second candidate text";
  const firstIssue = "too long: first";
  const secondIssue = "too long: second";
  const advice = "Shorten the spoken lines in the flagged beat.";
  const checks = [entry(first, firstIssue), entry(second, secondIssue)];
  const { rerender } = renderWithProviders(
    <AuthorChecks text={first} checks={checks} />,
  );
  expect(screen.getByText(firstIssue)).toBeVisible();
  expect(screen.queryByText(secondIssue)).not.toBeInTheDocument();
  expect(screen.getByText(advice)).toBeVisible();

  rerender(<AuthorChecks text={first + " edited"} checks={checks} />);
  expect(screen.queryByText(firstIssue)).not.toBeInTheDocument();
  expect(screen.getByText(strings.studioEditor.authorChecksStale)).toBeVisible();
});

it("does not claim all-clear when a checked candidate has no warnings", () => {
  const clean = "A clean exact candidate";
  renderWithProviders(
    <AuthorChecks text={clean} checks={[{ text: clean, checks: [] }]} />,
  );
  expect(screen.queryByText(strings.studioEditor.authorChecks)).not.toBeInTheDocument();
  expect(screen.queryByText(/all clear|approved/i)).not.toBeInTheDocument();
});

it("shows saved current checks alongside generated run checks for a run-backed piece without duplicates", async () => {
  const warning = "too long: timed beat 15-20s has 15 spoken words, maximum 14";
  const advice = "Shorten the spoken lines in the flagged beat.";
  const other = "The draft is shorter than the requested target.";
  const otherAdvice = "Add a concrete step.";
  const imported = {
    ...chapter,
    runId: "backing-run",
    brief: "Say the three stops within fifteen seconds",
    source: "Timetable, route 7",
    currentChecks: [{ kind: "script-timing", message: warning, advice }],
  };
  const edited = "Take route 7. Take the ferry.";
  const saved = {
    ...imported,
    text: edited,
    generation: imported.generation + 1,
    currentChecks: undefined,
  };
  const { requests } = launchEditor(renderWithProviders)(
    "write?tab=Checks",
    ({ path, method }) => {
      if (method === "GET" && path === "/runs/backing-run")
        return {
          id: "backing-run",
          status: "done",
          createdAt: imported.updatedAt,
          request: { message: imported.brief },
          authorChecks: [
            {
              text: imported.text,
              checks: [
                { kind: "script-timing", message: warning, advice },
                { kind: "length", message: other, advice: otherAdvice },
              ],
            },
          ],
        };
      if (method === "PUT" && path === "/pieces/port/working") return saved;
    },
    imported,
  );
  expect(await screen.findByText(warning)).toBeVisible();
  expect(screen.getAllByText(warning)).toHaveLength(1);
  expect(screen.getByText(advice)).toBeVisible();
  expect(screen.getByText(other)).toBeVisible();
  expect(screen.getByText(otherAdvice)).toBeVisible();
  expect(
    screen.queryByText(strings.studioEditor.authorChecksStale),
  ).not.toBeInTheDocument();
  const field = screen.getByRole("textbox", { name: c.manuscript });
  fireEvent.change(field, { target: { value: edited } });
  expect(screen.queryByText(warning)).not.toBeInTheDocument();
  expect(screen.queryByText(other)).not.toBeInTheDocument();
  expect(screen.getByText(strings.studioEditor.authorChecksStale)).toBeVisible();
  await waitFor(() =>
    expect(requests("/pieces/port/working")).toHaveLength(1),
  );
  await waitFor(() =>
    expect(
      screen.queryByText(strings.studioEditor.authorChecksStale),
    ).not.toBeInTheDocument(),
  );
  expect(screen.queryByText(warning)).not.toBeInTheDocument();
  expect(
    screen.queryByText(strings.studioEditor.authorChecks),
  ).not.toBeInTheDocument();
});

it("uses current checks returned by the save for newly saved exact text", async () => {
  const oldWarning = "too long: timed beat 15-20s has 15 spoken words, maximum 14";
  const newWarning = "The draft is shorter than the requested target.";
  const imported = {
    ...chapter,
    runId: "backing-run",
    brief: "Say the three stops within fifteen seconds",
    currentChecks: [{ kind: "script-timing", message: oldWarning }],
  };
  const edited = "Take route 7. Take the ferry.";
  const saved = {
    ...imported,
    text: edited,
    generation: imported.generation + 1,
    currentChecks: [{ kind: "length", message: newWarning }],
  };
  const run = {
    id: "backing-run",
    status: "done",
    createdAt: imported.updatedAt,
    request: { message: imported.brief },
    authorChecks: [
      {
        text: imported.text,
        checks: [
          { kind: "script-timing", message: oldWarning },
          { kind: "length", message: newWarning },
        ],
      },
    ],
  };
  const { requests } = launchEditor(renderWithProviders)(
    "write?tab=Checks",
    ({ path, method }) => {
      if (method === "GET" && path === "/runs/backing-run") return run;
      if (method === "PUT" && path === "/pieces/port/working") return saved;
    },
    imported,
  );
  expect(await screen.findByText(oldWarning)).toBeVisible();
  fireEvent.change(screen.getByRole("textbox", { name: c.manuscript }), {
    target: { value: edited },
  });
  await waitFor(() =>
    expect(requests("/pieces/port/working")).toHaveLength(1),
  );
  expect(await screen.findByText(newWarning)).toBeVisible();
  expect(screen.getAllByText(newWarning)).toHaveLength(1);
  expect(screen.queryByText(oldWarning)).not.toBeInTheDocument();
  expect(
    screen.queryByText(strings.studioEditor.authorChecksStale),
  ).not.toBeInTheDocument();
  expect(requests("/pieces/port")).toHaveLength(0);
});

it("shows saved current checks on the proof page for a run-backed piece", async () => {
  const warning = "too long: timed beat 15-20s has 15 spoken words, maximum 14";
  const imported = {
    ...chapter,
    runId: "backing-run",
    brief: "Say the three stops within fifteen seconds",
    currentChecks: [{ kind: "script-timing", message: warning }],
  };
  launchEditor(renderWithProviders)(
    "proof",
    ({ path, method }) =>
      method === "GET" && path === "/runs/backing-run"
        ? {
            id: "backing-run",
            status: "done",
            createdAt: imported.updatedAt,
            request: { message: imported.brief },
            authorChecks: [],
          }
        : undefined,
    imported,
  );
  expect(await screen.findByText(warning)).toBeVisible();
});

it("shows take-specific checks in the revision flow and keeps them off edited text", async () => {
  const first = "North pier. Gate two.";
  const second = "South pier. Gate six.";
  const firstIssue = "first take too long";
  const secondIssue = "second take too long";
  const feedback: Feedback = {
    id: "r",
    pieceId: chapter.id,
    generation: chapter.generation,
    baseId: chapter.headId,
    createdAt: chapter.updatedAt,
    message: "Rewrite the video",
    count: 2,
    status: "available",
    candidates: [first, second],
    authorChecks: [entry(first, firstIssue), entry(second, secondIssue)],
  };
  const diff = (candidate: string) => ({
    currentText: chapter.text,
    baseText: chapter.text,
    candidate,
    preview: candidate,
    stale: false,
    token: `t-${candidate.length}`,
    hunks: [
      { id: "all", start: 0, end: chapter.text.length, before: chapter.text, after: candidate },
    ],
  });
  const launch = launchEditor(renderWithProviders)(
    "revise?request=r",
    ({ path, body }) => {
      if (path === "/requests/r") return feedback;
      if (path.endsWith("/compare")) return diff(String(body.version) === "1" ? first : second);
    },
    { ...chapter, text: "North pier. Gate two." },
  );
  expect(await screen.findByText(firstIssue)).toBeVisible();
  expect(screen.queryByText(secondIssue)).not.toBeInTheDocument();
  fireEvent.click(await screen.findByRole("button", { name: c.take + " 2" }));
  expect(await screen.findByText(secondIssue)).toBeVisible();
  expect(screen.queryByText(firstIssue)).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: c.editProposal }));
  expect(screen.queryByText(secondIssue)).not.toBeInTheDocument();
  expect(launch.router.state.location.pathname).toBe("/pieces/port/revise");
});
