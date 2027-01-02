import { screen, fireEvent, waitFor } from "@testing-library/react";
import { expect, it } from "vitest";
import { renderWithProviders } from "../../test-utils";
import {
  chapter,
  nextChapter,
  copy as c,
  launchEditor,
  button,
  press,
  enter,
} from "./editorFixture";

const open = launchEditor(renderWithProviders);
const local = {
  ...chapter,
  text: "I was nine. Three people waited until 07:15.",
  source: "I was 9. 3 people waited until 7:15.",
};
const otherCount = "Four people";
const peer = {
  ...nextChapter,
  text: "I was eleven. " + otherCount + " waited until 07:45.",
};
const mode = "proof?mode=Continuity";
const notes = "/pieces/port/notes";

it("opens a paired finding at the corresponding passage in either chapter, without exposing the prose in the link", async () => {
  const { calls, requests, router } = open(
    mode,
    ({ path, method }) => {
      if (path === "/pieces/hill") return peer;
      if (path === "/pieces/hill/requests" && method === "POST")
        return { id: "updated" };
    },
    local,
  );
  await screen.findByRole("heading", { name: c.differentAges });
  await press(c.nextFinding);
  await screen.findByRole("heading", { name: c.differentTimes });
  const link = screen.getByRole("link", { name: c.readEditRelatedPiece });
  expect(link).toHaveAttribute(
    "href",
    expect.stringContaining("/pieces/hill/proof?mode=Continuity&finding="),
  );
  expect(link.getAttribute("href")).not.toContain("waited");
  fireEvent.click(link);
  await screen.findByRole("heading", { name: peer.title });
  await press(c.revise);
  expect(screen.getByLabelText(c.revision)).toHaveValue("07:45");
  enter(c.revision, "07:15");
  await press(c.reviewChanges);
  await waitFor(() =>
    expect(router.state.location.search).toBe("?request=updated"),
  );
  await waitFor(() =>
    expect(requests("/pieces/hill/requests")[0]?.body.candidate).toEqual(
      peer.text.replace("07:45", "07:15"),
    ),
  );
  expect(calls.some((call) => call.path === "/pieces/deleted")).toBe(false);
});

it("never silently redirects an outdated pair to the first match", async () => {
  open(
    mode + "&finding=old",
    ({ path }) => (path === "/pieces/hill" ? peer : undefined),
    local,
  );
  await screen.findByText(c.continuityStale);
  expect(screen.queryByRole("button", { name: c.revise })).toBeNull();
  await press(c.runLocalChecks);
  await screen.findByRole("heading", { name: c.differentAges });
});

it("blocks a shared decision when the peer has changed since the comparison", async () => {
  let current = peer;
  const { requests } = open(
    mode,
    ({ path }) => (path === "/pieces/hill" ? current : undefined),
    local,
  );
  await press(c.keepWithReason);
  expect(button(c.saveDecision)).toBeDisabled();
  enter(c.reason, "Two separate winters.");
  current = { ...peer, text: "I was nine." };
  await press(c.saveDecision);
  await screen.findByText(c.continuityStale);
  expect(requests(notes)).toHaveLength(0);
});

it("compares time and written counts to the attached source with exact excerpts", async () => {
  open("proof?mode=Evidence", undefined, { ...local, source: peer.text });
  await screen.findByRole("heading", { name: c.differentAges });
  await press(c.nextFinding);
  expect(screen.getByText("07:45")).toBeVisible();
  await press(c.nextFinding);
  expect(screen.getByText(otherCount)).toBeVisible();
  await press(c.revise);
  expect(screen.getByLabelText(c.revision)).toHaveValue("Three people");
});

it("normalizes equivalent hours, ages and counts and ignores unrelated nouns", async () => {
  open(
    mode,
    ({ path }) =>
      path === "/pieces/hill"
        ? { ...peer, text: local.source + " Four tickets." }
        : undefined,
    local,
  );
  await screen.findByText(c.noMatchingPassages);
});

it("keeps a decision with unchanged excerpts when surrounding paragraphs move", async () => {
  const reason = "Before and after the trip.";
  const summary = "I was 〈eleven〉.\n↔\nI was 〈nine〉.";
  const existing = {
    pieceId: peer.id,
    peerId: local.id,
    id: "prior",
    quote: "eleven",
    text: summary,
    reason,
    resolved: true,
    anchored: false,
    createdAt: chapter.updatedAt,
    revisionId: "v4",
  };
  open(mode, ({ path }) => (path === "/pieces/hill" ? peer : undefined), {
    ...local,
    text: "The ship took a week. " + local.text,
    notes: [existing],
  });
  await screen.findByText(reason);
  await press(c.revise);
  expect(screen.getByLabelText(c.reason)).toHaveValue("");
});

it("compares a time in the afternoon with the same time in 24-hour notation", async () => {
  open(
    mode,
    ({ path }) =>
      path === "/pieces/hill"
        ? { ...peer, text: "Departure at 19:08." }
        : undefined,
    { ...local, text: "Departure at 7:08 pm." },
  );
  await screen.findByText(c.noMatchingPassages);
});
