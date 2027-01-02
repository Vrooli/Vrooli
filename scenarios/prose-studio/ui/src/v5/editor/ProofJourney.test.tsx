import { it, expect, vi } from "vitest";
import { screen, fireEvent, waitFor, within } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import {
  button,
  enter,
  press,
  launchEditor,
  chapter,
  change,
  copy as c,
  unavailable,
} from "./editorFixture";

const open = launchEditor(renderWithProviders);
const inspection = "/inspection/analyze";
const analysis = {
  readerText: chapter.text,
  findings: [
    { id: "limits", severity: "info", detail: "English only" },
    {
      id: "a",
      label: "Unclear noun",
      line: 1,
      evidence: "ferry",
      detail: "Name the ferry",
      severity: "warning",
    },
    { id: "b", label: "Ambiguous", evidence: "Take", severity: "warning" },
    {
      id: "c",
      label: "Stale",
      line: 12,
      evidence: "harbour",
      severity: "warning",
    },
    { id: "d", label: "Not anchored", severity: "warning" },
  ],
  detectors: [
    { name: "Local repetition", status: "ready", summary: "Three starts" },
  ],
  limitations: ["Timetable not verified"],
} as const;
it("explores repeated starts, sentence lengths, and the limits of the local inspection", async () => {
  const { router } = open("proof", ({ path }) =>
    path === inspection ? analysis : undefined,
  );
  const heading = await screen.findByRole(
    "heading",
    {
      name: c.repeatedOpening,
    },
    { timeout: 3500 },
  );
  await screen.findByText(analysis.detectors[0].summary);
  await press(c.largerType);
  expect(button(c.largerType)).toHaveAttribute("aria-pressed", "true");
  await press(c.readPassage);
  await press(c.nextPassage);
  expect(router.state.location.search).toContain("finding=14");
  await press(c.previousPassage);
  await press(c.backToChecks);
  change(
    screen.getByRole("spinbutton", { name: c.repeatedOpeningThreshold }),
    "4",
  );
  expect(heading).not.toBeInTheDocument();
  const slider = screen.getByRole("slider", { name: c.exploreSentenceLengths });
  change(slider, "2");
  expect(
    within(screen.getByRole("article")).getByText(
      chapter.text.slice(chapter.text.indexOf("Take exit")),
    ),
  ).toBeVisible();
  fireEvent.click(screen.getByRole("link", { name: c.explore }));
  change(
    await screen.findByRole("spinbutton", { name: c.longSentenceThreshold }),
    "2",
  );
  expect(screen.getByRole("heading", { name: c.longSentence })).toBeVisible();
  fireEvent.click(screen.getByText(c.scopeLimitations));
  expect(screen.getByText(analysis.limitations[0])).toBeVisible();
}, 10000);
it("retries an unavailable analysis and disables editing an ambiguous or missing anchor", async () => {
  let ready = false;
  const { requests } = open("inspect?mode=Language", ({ path }) =>
    path === inspection ? (ready ? analysis : unavailable()) : undefined,
  );
  await screen.findByText(c.inspectionUnavailable);
  ready = true;
  await press(c.runLocalChecks);
  await screen.findByText(analysis.findings[1].label);
  expect(button(c.revise)).toBeEnabled();
  for (const name of ["Ambiguous", "Stale", "Not anchored"]) {
    await press(c.nextFinding);
    await screen.findByRole("heading", { name });
    expect(button(c.revise)).toBeDisabled();
  }
  expect(requests(inspection)).toHaveLength(2);
});
it("distinguishes a source match from an unsupported figure and proposes a targeted change", async () => {
  const { requests, router } = open("proof?mode=Evidence", ({ path, method }) => {
    if (path.endsWith("/requests") && method === "POST")
      return { id: "correction" };
  });
  await screen.findByText(c.alsoAppearsInYourSourceCheckWhatItRefer);
  await press(c.previousFinding);
  await screen.findByText(c.exactFigureNotFoundInTheAttachedMateria);
  await press(c.revise);
  expect(button(c.reviewChanges)).toBeDisabled();
  await press(c.cancel);
  await press(c.revise);
  enter(c.revision, "4");
  enter(c.reason, "New exit sign");
  await press(c.reviewChanges);
  await waitFor(() =>
    expect(router.state.location.search).toBe("?request=correction"),
  );
  await waitFor(() =>
    expect(requests("/pieces/port/requests")[0]?.body).toEqual({
      candidate: "Take route 7. Take the ferry. Take exit 4.",
      message: "New exit sign",
      count: 1,
    }),
  );
});
it("saves a reason on the newly created note, signs off while retaining other questions and downloads a separate record", async () => {
  const note = {
    id: "earlier",
    text: "Check the sailing time",
    quote: "",
    resolved: false,
    createdAt: chapter.updatedAt,
    revisionId: "v4",
    anchored: false,
  };
  const initial = { ...chapter, notes: [note], source: "review:guide@2026" };
  const kept = { ...note, id: "new", text: "Figure checked", quote: "7" };
  const reason = "Verified against the harbour notice";
  const notes = "/pieces/port/notes";
  const done = {
    ...initial,
    notes: [note, { ...kept, resolved: true, reason }],
    generation: 6,
  };
  const click = vi
    .spyOn(HTMLAnchorElement.prototype, "click")
    .mockImplementation(() => {});
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL = () => "blob:notes";
      static revokeObjectURL = vi.fn();
    },
  );
  const { requests } = open(
    "proof?mode=Evidence",
    ({ path, body }) => {
      if (path === notes)
        return { ...initial, notes: [note, kept], generation: 5 };
      if (path === notes + "/new") return done;
      if (path.endsWith("/versions"))
        return {
          versions: [
            {
              id: "v4",
              label: "Accepted changes",
              createdAt: chapter.updatedAt,
            },
          ],
        };
      if (path.endsWith("/working")) return { ...done, ...body, generation: 7 };
    },
    initial,
  );
  await press(c.keepWithReason);
  expect(button(c.saveDecision)).toBeDisabled();
  enter(c.reason, reason);
  await press(c.saveDecision);
  await screen.findByText(note.text);
  expect(requests(notes + "/new")[0]).toMatchObject({
    tag: '"5"',
    method: "PATCH",
    body: { resolved: true, reason },
  });
  expect(
    screen.getByRole("link", { name: c.reviewOriginalDeliverable }),
  ).toHaveAttribute("href", expect.stringContaining("guide"));
  fireEvent.click(screen.getByText(c.finalRead2));
  enter(c.lastThoughts, "Check departure on publication day");
  await press(c.markReviewed);
  await screen.findByText(c.finalReadSaved);
  expect(requests("/pieces/port/working")[0]).toMatchObject({
    tag: '"6"',
    body: { reviewed: true, reviewNote: "Check departure on publication day" },
  });
  await press(c.downloadPrivateNotes);
  expect(click).toHaveBeenCalledOnce();
  expect(
    screen.getByRole("link", { name: c.openManuscriptNotes }),
  ).toHaveAttribute("href", "/pieces/port/write?tab=Notes");
});
it("leaves clean reading accessible while the private history cannot be loaded", async () => {
  open("proof", ({ path }) =>
    path.endsWith("/versions") ? unavailable() : undefined,
  );
  fireEvent.click(await screen.findByRole("link", { name: c.handback }));
  await screen.findByRole("alert");
  expect(button(c.downloadPrivateNotes)).toBeDisabled();
  expect(screen.getByRole("link", { name: c.readCleanCopy })).toHaveAttribute(
    "href",
    "/pieces/port/reader",
  );
});
