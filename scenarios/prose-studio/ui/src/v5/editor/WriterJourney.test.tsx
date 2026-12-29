import { it, expect, vi } from "vitest";
import { screen, fireEvent, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import {
  button,
  enter,
  press,
  launchEditor,
  chapter,
  nextChapter,
  guide,
  change,
  copy as c,
} from "./editorFixture";
const open = launchEditor(renderWithProviders);
const link = async (name: string) =>
  fireEvent.click(await screen.findByRole("link", { name }));
const note = {
  id: "query",
  pieceId: "port",
  text: "Same route?",
  resolved: false,
  quote: "ferry",
  anchored: true,
  createdAt: chapter.updatedAt,
  revisionId: "v4",
  peerId: "hill",
};

it("pins a unique selection, reads the related chapter and reopens an intentional exception", async () => {
  const { requests } = open("write?tab=Notes", ({ path, body }) => {
    if (path.endsWith("/notes"))
      return { ...chapter, notes: [note], generation: 5 };
    if (path.endsWith("/notes/query"))
      return {
        ...chapter,
        notes: [{ ...note, ...body }],
        generation: body.resolved ? 6 : 7,
      };
  });
  await press(c.addANote);
  await press(c.cancel);
  await press(c.addANote);
  enter(c.anchorPassage, "Take");
  enter(c.whatNeedsAttention, note.text);
  expect(button(c.pinToManuscript)).toBeDisabled();
  enter(c.anchorPassage, note.quote);
  change(screen.getByRole("combobox", { name: c.relatedPiece }), "hill");
  await press(c.pinToManuscript);
  await screen.findByText(nextChapter.text);
  expect(requests("/pieces/port/notes")[0]?.body).toEqual({
    quote: "ferry",
    text: note.text,
    peerId: "hill",
  });
  await press(c.intentional);
  expect(button(c.keepWithManuscript)).toBeDisabled();
  enter(c.whyKeepThesePassages, "Different island");
  await press(c.keepWithManuscript);
  await press(c.reopen);
  await screen.findByRole("button", { name: c.resolve });
  expect(requests("/pieces/port/notes/query")).toMatchObject([
    { tag: '"5"', body: { resolved: true, reason: "Different island" } },
    { tag: '"6"', body: { resolved: false } },
  ]);
});
it("warns about changed anchors and still allows navigation to private sources and voice", async () => {
  open("write?tab=Notes&note=query", undefined, {
    ...chapter,
    notes: [{ ...note, anchored: false, peerId: "" }],
  });
  await screen.findByText(c.originalPassageChangedCheckTheCurrentWording);
  await link(c.voice);
  await screen.findByText(c.noVoiceSelected);
  await link(c.sources);
  expect(
    await screen.findByRole("link", { name: c.checkFigures }),
  ).toHaveAttribute("href", "/pieces/port/proof?mode=Evidence");
});
it("carries a selection into line editing, refusing ambiguity and preserving literal replacement characters", async () => {
  const { requests } = open("write", ({ path, method }) =>
    path.endsWith("/requests") && method === "POST"
      ? { id: "alternate" }
      : undefined,
  );
  const text = await screen.findByRole<HTMLTextAreaElement>("textbox", {
    name: c.manuscript,
  });
  text.setSelectionRange(23, 28);
  fireEvent.select(text);
  await screen.findByRole("link", { name: c.giveFeedbackOnSelection });
  await link(c.edit);
  await screen.findByRole("textbox", { name: c.replacement });
  enter(c.selectAPassageOrPasteItHere, "Take");
  expect(button(c.tryAsANewTake)).toBeDisabled();
  enter(c.selectAPassageOrPasteItHere, "ferry");
  enter(c.replacement, "$& shuttle");
  await press(c.tryAsANewTake);
  await waitFor(() =>
    expect(requests("/pieces/port/requests")[0]?.body).toMatchObject({
      candidate: "Take route 7. Take the $& shuttle. Take exit 3.",
      passage: "ferry",
    }),
  );
});
it("traps keyboard focus in a compact drawer and returns focus on dismissal", async () => {
  vi.spyOn(HTMLElement.prototype, "getClientRects").mockReturnValue(
    Object.assign([new DOMRect(0, 0, 24, 24)], { item: () => null }),
  );
  open("write");
  await press(c.projectContents);
  const close = button(c.closeContents);
  expect(close).toHaveFocus();
  fireEvent.keyDown(document, { key: "Tab", shiftKey: true });
  expect(screen.getByRole("link", { name: c.bookmarkClose })).toHaveFocus();
  fireEvent.keyDown(document, { key: "Tab" });
  expect(close).toHaveFocus();
  fireEvent.click(close);
  expect(button(c.projectContents)).toHaveFocus();
  await press(c.checks);
  await press(c.closeMargin);
  expect(button(c.checks)).toHaveFocus();
  await press(c.toggleFocusMode);
  fireEvent.keyDown(window, { key: "Escape" });
  expect(button(c.checks)).toHaveAttribute("aria-expanded", "false");
});
it("adjusts reading preferences and follows the project scope into clean export", async () => {
  open("reader");
  const dialog = Object.getOwnPropertyDescriptor(
    HTMLDialogElement.prototype,
    "showModal",
  );
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  try {
    await press(c.readingPreferences);
    change(screen.getByRole("combobox", { name: c.textSize }), "26");
    await press(c.sansSerif);
    await press(c.widerPage);
    expect(button(c.widerPage)).toHaveAttribute("aria-pressed", "true");
    expect(button(c.sansSerif)).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(
      screen.getByRole("link", { name: new RegExp(c.readEntireProject) }),
    );
    await screen.findByText(nextChapter.text);
    expect(screen.getByRole("link", { name: c.export })).toHaveAttribute(
      "href",
      "/pieces/port/export?scope=project",
    );
  } finally {
    if (dialog)
      Object.defineProperty(HTMLDialogElement.prototype, "showModal", dialog);
    else Reflect.deleteProperty(HTMLDialogElement.prototype, "showModal");
  }
});
it("opens language checks from the editing margin", async () => {
  const { router } = open("write");
  fireEvent.click(
    await screen.findByRole("button", { name: new RegExp(c.spelling) }),
  );
  await waitFor(() =>
    expect(router.state.location.search).toBe("?mode=Language"),
  );
});
it("overwrites only after explicit approval using the newer generation", async () => {
  let attempts = 0;
  const { requests } = open("write", ({ method, path }) => {
    if (method === "PUT")
      return ++attempts === 1
        ? Response.json({ message: "Newer save" }, { status: 412 })
        : { ...chapter, generation: 6, text: "Keep this wording" };
    if (path === "/pieces/port" && attempts)
      return { ...chapter, generation: 5, text: "Other window" };
  });
  const field = await screen.findByRole("textbox", { name: c.manuscript });
  change(field, "Keep this wording");
  await link(c.reader2);
  await press(c.saveMyEditsOverLatest);
  await waitFor(() =>
    expect(requests("/pieces/port/working")[1]).toMatchObject({
      tag: '"5"',
      body: { text: "Keep this wording" },
    }),
  );
  expect(field).toHaveValue("Keep this wording");
});

it("bookmarks an extended chapter, restores its scroll position and follows the outline", async () => {
  const text =
    "Walk west to the pine trees and turn toward the harbour. ".repeat(25);
  localStorage.setItem("piece.position.port", "127");
  const { router } = open("write", undefined, {
    ...chapter,
    text,
    openNotes: 1,
  });
  const page = document.scrollingElement ?? document.documentElement;
  await waitFor(() => expect(page.scrollTop).toBe(127));
  page.scrollTop = 0;
  expect(localStorage.getItem("piece.position.port")).toBeNull();
  expect(screen.getByText(new RegExp(c.minutes))).toBeVisible();
  fireEvent.click(
    screen.getByRole("link", { name: new RegExp(nextChapter.title) }),
  );
  await waitFor(() =>
    expect(router.state.location.pathname).toBe("/pieces/hill/write"),
  );
  await link(c.bookmarkClose);
  await waitFor(() => expect(router.state.location.pathname).toBe("/"));
  expect(localStorage.getItem("piece.position.hill")).toBe(
    String(window.scrollY),
  );
  localStorage.removeItem("piece.position.hill");
});
it("shows a standalone piece’s own voice reference and avoids dangling chapter links", async () => {
  const example = "Start at the slipway.";
  open(
    "write?tab=Voice",
    ({ path }) => {
      if (path === "/voices")
        return { exemplars: [example], directives: ["Use active directions."] };
      if (path === "/projects/guide") return { ...guide, pieces: [chapter] };
    },
    { ...chapter, voice: "Field notes" },
  );
  await screen.findByText(example);
  expect(screen.getByRole("link", { name: c.projectSettings })).toHaveAttribute(
    "href",
    "/projects/guide",
  );
  expect(
    screen.queryByRole("link", { name: new RegExp(nextChapter.title) }),
  ).toBeNull();
});
it("distinguishes open notes and reviewed chapters in a book outline", async () => {
  open("write", ({ path }) =>
    path === "/projects/guide"
      ? {
          ...guide,
          format: "Book",
          pieces: [
            { ...chapter, status: "open", openNotes: 1 },
            { ...nextChapter, status: "reviewed" },
          ],
        }
      : undefined,
  );
  const current = await screen.findByRole("link", {
    name: new RegExp(chapter.title),
  });
  expect(current).toHaveTextContent("●");
  expect(
    screen.getByRole("link", { name: new RegExp(nextChapter.title) }),
  ).toHaveTextContent("✓");
});

it("numbers a novel outline once and retains titles whose numbers differ from the position", async () => {
  open("write", ({ path }) =>
    path === "/projects/guide"
      ? {
          ...guide,
          format: "novel",
          pieces: [
            { ...chapter, title: "1. First light" },
            { ...nextChapter, title: "1912. The crossing" },
          ],
        }
      : undefined,
  );
  const first = await screen.findByRole("link", { name: /01 First light/ });
  expect(first).toBeVisible();
  expect(screen.getByRole("link", { name: /02 1912. The crossing/ })).toBeVisible();
});
