import { expect, it } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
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
