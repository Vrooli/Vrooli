import { strings } from "../../consts/strings";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { renderWithProviders } from "../../test-utils";
import { ReviewWorkspace } from "./ReviewWorkspace";

afterEach(() => vi.unstubAllGlobals());

it("shows PDF-only preflight findings by page beside human notes", async () => {
  const edition = "f".repeat(64);
  const route = `/editions/${edition}`;
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = new URL(url, window.location.origin).pathname.replace(/^\/api/, "");
    if (path === "/editions") return Response.json([{
      edition_id: edition, title: "A Place Out of the Rain", kind: "fixed-layout",
      selected: false, epub_available: false,
    }]);
    if (path.endsWith("/revision-renderer")) return Response.json({ available: false });
    if (path === `${route}/anchors`) return Response.json([{ page: 1, pdf_pages: [1], blocks: [] }]);
    if (path === `${route}/notes`) return Response.json([
      { id: "human", page: 1, block_id: null, text: "Human page review" },
      { id: "bleed", page: 1, block_id: null, kind: "machine", text: "No bleed: BleedBox matches TrimBox." },
      { id: "art", page: 1, block_id: null, kind: "machine", text: "Art area share: 25.4% raster placement area." },
    ]);
    throw new Error(`Unexpected request: ${path}`);
  }));

  renderWithProviders(<ReviewWorkspace />);
  const human = await screen.findByText("Human page review");
  const bleed = screen.getByText("No bleed: BleedBox matches TrimBox.");
  const art = screen.getByText("Art area share: 25.4% raster placement area.");
  expect(human.closest("li")).toBeInTheDocument();
  expect(bleed.closest("li")).toHaveTextContent(strings.pages.review.automatedNote);
  expect(art.closest("li")).toHaveTextContent(strings.pages.review.automatedNote);
  expect(screen.queryByRole("link", { name: "pages.review.epub" })).not.toBeInTheDocument();
});

it("describes print-only replacement text for notes on paragraphs with separate EPUB wording", async () => {
  const edition = "a".repeat(64);
  const route = `/editions/${edition}`;
  const responses = new Map<string, unknown>([
    ["/editions", [{ edition_id: edition, title: "Journal", kind: "editable", selected: true, reader_sample: true }]],
    ["/revision-renderer", { available: true }],
    [`${route}/anchors`, [{
      page: 9, pdf_pages: [12], blocks: [
        { id: "chapter-9/section-1", label: "Shared paragraph" },
        { id: "chapter-9/section-2", label: "Return instructions", separate_epub_text: true },
        { id: "chapter-9/section-3", label: "Worked table", replacement_supported: false },
      ],
    }]],
    [`${route}/notes`, [
      { id: "preflight", page: 9, block_id: null, text: "No bleed: BleedBox matches TrimBox.", kind: "machine" },
      { id: "shared", page: 9, block_id: "chapter-9/section-1", text: "Clarify the shared paragraph" },
      { id: "print", page: 9, block_id: "chapter-9/section-2", text: "Clarify the return instructions" },
      { id: "table", page: 9, block_id: "chapter-9/section-3", text: "Review the worked example" },
    ]],
  ]);
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = new URL(url, window.location.origin).pathname.replace(/^\/api/, "");
    if (!responses.has(path)) throw new Error(`Unexpected request: ${path}`);
    return Response.json(responses.get(path));
  }));

  const user = userEvent.setup();
  renderWithProviders(<ReviewWorkspace />);
  const sample = await screen.findByRole<HTMLAnchorElement>("link", { name: "pages.review.readerSample" });
  expect(new URL(sample.href).pathname).toBe(`/api${route}/proof/reader-sample`);
  const printNote = (await screen.findByText("Clarify the return instructions")).closest("li")!;
  expect(within(screen.getByText("No bleed: BleedBox matches TrimBox.").closest("li")!).getByText(strings.pages.review.automatedNote)).toBeInTheDocument();
  const sharedNote = screen.getByText("Clarify the shared paragraph").closest("li")!;
  for (const note of [printNote, sharedNote]) {
    await user.click(within(note).getByText("pages.review.draftFromNote"));
  }
  expect(within(printNote).getByRole("textbox", { name: "pages.review.replacementText" })).toHaveAccessibleDescription(
    "pages.review.separateEpubText",
  );
  expect(within(sharedNote).getByRole("textbox", { name: "pages.review.replacementText" })).not.toHaveAccessibleDescription();
  const tableNote = screen.getByText("Review the worked example").closest("li")!;
  expect(within(tableNote).queryByText("pages.review.draftFromNote")).not.toBeInTheDocument();
});

it("opens a linked print page and restricts the selector to pages mapped to the chapter", async () => {
  const edition = "b".repeat(64);
  const priorURL = window.location.href;
  window.history.replaceState(null, "", `/?edition=${edition}&page=3&print_page=4`);
  const chapter = { page: 3, pdf_pages: [3, 4], blocks: [] };
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = new URL(url, window.location.origin).pathname;
    if (path.endsWith("/editions")) {
      return Response.json([{ edition_id: edition, title: "Workbook", kind: "editable" }]);
    }
    if (path.endsWith("/anchors")) return Response.json([{ page: 1, pdf_pages: [1], blocks: [] }, chapter]);
    if (path.endsWith("/notes")) return Response.json([]);
    if (path.endsWith("/revision-renderer")) return Response.json({ available: true });
    throw new Error(`Unexpected request: ${path}`);
  }));

  try {
    const user = userEvent.setup();
    renderWithProviders(<ReviewWorkspace />);
    const printPage = await screen.findByRole("combobox", { name: "pages.review.printPage" });
    const openProof = screen.getByRole("link", { name: "pages.review.open" });
    expect(printPage).toHaveValue("4");
    expect(openProof.getAttribute("href")).toMatch(/#page=4$/);
    expect(within(printPage).getAllByRole("option")).toHaveLength(2);
    await user.selectOptions(printPage, "3");
    expect(openProof.getAttribute("href")).toMatch(/#page=3$/);
    const logicalPage = screen.getByRole("combobox", { name: "pages.review.page" });
    await user.selectOptions(logicalPage, "1");
    expect(screen.queryByRole("combobox", { name: "pages.review.printPage" })).not.toBeInTheDocument();
    expect(openProof.getAttribute("href")).toMatch(/#page=1$/);
  } finally {
    window.history.replaceState(null, "", priorURL);
  }
});

it("keeps the submitted note stable while its save is pending", async () => {
  const edition = "c".repeat(64);
  let finishSave!: (response: Response) => void;
  const saving = new Promise<Response>(resolve => { finishSave = resolve; });
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const path = new URL(url, window.location.origin).pathname;
    if (path.endsWith("/editions")) {
      return Response.json([{ edition_id: edition, title: "Comic", kind: "fixed-layout" }]);
    }
    if (path.endsWith("/anchors")) return Response.json([{ page: 1, pdf_pages: [1], blocks: [] }]);
    if (path.endsWith("/revision-renderer")) return Response.json({ available: true });
    if (path.endsWith("/notes")) return init?.method === "POST" ? saving : Response.json([]);
    throw new Error(`Unexpected request: ${path}`);
  }));

  const user = userEvent.setup();
  renderWithProviders(<ReviewWorkspace />);
  const note = await screen.findByRole("textbox", { name: "pages.review.note" });
  await user.type(note, "Check the lettering");
  await user.click(screen.getByRole("button", { name: "pages.review.save" }));
  await user.type(note, " and the cover");
  expect(note).toHaveValue("Check the lettering");
  finishSave(Response.json({ id: "lettering", page: 1, text: "Check the lettering" }));
  expect(await screen.findByText("Check the lettering")).toBeInTheDocument();
  expect(note).not.toHaveAttribute("readonly");
  expect(note).toHaveValue("");
});

it("requires an explicit edition choice when a shared proof link is unavailable", async () => {
  const existing = "d".repeat(64);
  const missing = "e".repeat(64);
  const priorURL = window.location.href;
  window.history.replaceState(null, "", `/?edition=${missing}&page=3`);
  const fetchProof = vi.fn(async (url: string) => {
    const path = new URL(url, window.location.origin).pathname;
    if (path.endsWith("/editions")) {
      return Response.json([{ edition_id: existing, title: "Another book", kind: "editable", selected: true }]);
    }
    if (path.endsWith("/revision-renderer")) return Response.json({ available: true });
    if (path.endsWith(`/${existing}/anchors`)) return Response.json([{ page: 1, pdf_pages: [1], blocks: [] }]);
    if (path.endsWith(`/${existing}/notes`)) return Response.json([]);
    throw new Error(`Unexpected request: ${path}`);
  });
  vi.stubGlobal("fetch", fetchProof);

  try {
    const user = userEvent.setup();
    renderWithProviders(<ReviewWorkspace />);
    expect(await screen.findByRole("alert")).toHaveTextContent("pages.review.editionUnavailable");
    expect(fetchProof.mock.calls.some(([url]) => url.includes(existing))).toBe(false);
    await user.selectOptions(screen.getByRole("combobox", { name: "pages.review.edition" }), existing);
    const proof = await screen.findByRole("link", { name: "pages.review.open" });
    expect(proof.getAttribute("href")).toContain(`/${existing}/proof/pdf`);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  } finally {
    window.history.replaceState(null, "", priorURL);
  }
});
