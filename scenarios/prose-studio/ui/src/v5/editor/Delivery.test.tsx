import { expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import {
  launchEditor,
  chapter,
  enter,
  press,
  button,
  copy as c,
  change,
  unavailable,
} from "./editorFixture";

const open = launchEditor(renderWithProviders);
const receipt = { ...chapter, pieceId: chapter.id };

it("flushes revised audience, source, voice and title before naming a brief checkpoint", async () => {
  const { calls, router } = open("brief", ({ method, body }) =>
    method !== "GET" ? { ...chapter, ...body, generation: 5 } : undefined,
  );
  await screen.findByRole("option", { name: "Walking guide" });
  enter(c.title, "Arriving by boat");
  enter(c.readerAndIntendedEffect, "Help walkers make the last ferry");
  enter(c.privateFactsExcerptsAndSources, "Harbour notice");
  change(screen.getByRole("combobox", { name: c.voice }), "Field notes");
  change(screen.getByRole("combobox", { name: c.situation }), "Walking guide");
  expect(
    window.dispatchEvent(new Event("beforeunload", { cancelable: true })),
  ).toBe(false);
  await press(c.saveBrief);
  await waitFor(() => expect(router.state.location.pathname).toMatch(/write$/));
  expect(calls.filter((call) => call.method !== "GET")).toMatchObject([
    {
      method: "PUT",
      tag: '"4"',
      body: {
        title: "Arriving by boat",
        brief: "Help walkers make the last ferry",
        source: "Harbour notice",
        voice: "Field notes",
        situation: "Walking guide",
      },
    },
    { method: "POST", tag: '"5"', body: { label: "Brief" } },
  ]);
});
it("keeps planning available if voice lookup fails", async () => {
  open("plan", ({ path }) => (path === "/voices" ? unavailable() : undefined));
  await screen.findByRole("alert");
  expect(
    screen.getByRole("link", { name: new RegExp(c.compareTakes) }),
  ).toHaveAttribute("href", "/pieces/port/takes");
});
it.each(["/pieces/port", "/projects/guide"])(
  "lets the writer retry %s without leaving the manuscript",
  async (endpoint) => {
    let missing = true;
    const { calls } = open("write", ({ path }) =>
      missing && path === endpoint
        ? Response.json(
            { code: "missing", message: "No such item" },
            { status: 404 },
          )
        : undefined,
    );
    await screen.findByRole("alert");
    expect(calls.filter((call) => call.path === endpoint)).toHaveLength(1);
    missing = false;
    await press(c.retry);
    expect(
      await screen.findByRole("textbox", { name: c.manuscript }),
    ).toHaveValue(chapter.text);
  },
);
it("copies the current piece only after a matching receipt and refuses a stale second copy", async () => {
  const writeText = vi.fn();
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  let current = receipt;
  open("export", ({ path }) =>
    path.endsWith("/handback") ? current : undefined,
  );
  await press(c.copy);
  await screen.findByText(c.copied);
  expect(writeText).toHaveBeenCalledWith(chapter.text);
  current = { ...receipt, text: "A newer draft" };
  await press(c.copy);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    c.theCopyChangedRefreshThePreview,
  );
  expect(writeText).toHaveBeenCalledTimes(1);
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL = () => "blob:local-copy";
      static revokeObjectURL = vi.fn();
    },
  );
  const click = vi
    .spyOn(HTMLAnchorElement.prototype, "click")
    .mockImplementation(() => {});
  await press(c.downloadDraft);
  expect(click.mock.instances[0]).toHaveProperty(
    "download",
    chapter.title + ".txt",
  );
  await press(c.dismiss);
  expect(screen.queryByRole("alert")).toBeNull();
});
it("orders uncut chapters and strips private facts from an EPUB with an explicit language", async () => {
  const click = vi
    .spyOn(HTMLAnchorElement.prototype, "click")
    .mockImplementation(() => {});
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL = () => "blob:guide";
      static revokeObjectURL = vi.fn();
    },
  );
  const { requests } = open("export", ({ path }) => {
    if (path.endsWith("/handback"))
      return {
        title: "Island walks",
        pieces: [
          receipt,
          {
            title: "The climb",
            text: "Follow the switchbacks.",
            pieceId: "hill",
          },
        ],
      };
    if (path === "/formats/export")
      return new Response("epub", {
        headers: { "Content-Type": "application/epub+zip" },
      });
  });
  change(await screen.findByRole("combobox", { name: c.scope }), "project");
  change(screen.getByRole("combobox", { name: c.fileFormat }), "epub");
  change(
    screen.getByRole("textbox", { name: new RegExp(c.bookLanguage) }),
    " en-GB ",
  );
  const download = button(c.getFile + " EPUB");
  await waitFor(() => expect(download).toBeEnabled());
  fireEvent.click(download);
  await screen.findByText(c.downloadStarted);
  expect(click).toHaveBeenCalledOnce();
  expect(requests("/projects/guide/handback")[0]?.body).toEqual({
    pieces: [
      { id: "port", generation: 4 },
      { id: "hill", generation: 4 },
    ],
  });
  expect(requests("/formats/export")[0]?.body).toEqual({
    format: "epub",
    language: "en-GB",
    title: "Island walks",
    chapters: [
      { title: "Arrival", text: chapter.text },
      { title: "The climb", text: "Follow the switchbacks." },
    ],
  });
});
it("reports failed PDF rendering without announcing a download", async () => {
  open("export", ({ path }) =>
    path.endsWith("/handback")
      ? receipt
      : path === "/formats/export"
        ? unavailable()
        : undefined,
  );
  change(await screen.findByRole("combobox", { name: c.fileFormat }), "pdf");
  await press(c.getFile + " PDF");
  expect(await screen.findByRole("alert")).toHaveTextContent(c.exportFailed);
  expect(screen.queryByText(c.downloadStarted)).toBeNull();
});

it("keeps original evidence visible while looking up and attaching a new source only once", async () => {
  const citation = {
    title: "Route change",
    url: "https://harbour.example.org/timetable",
    retrievedAt: "2026-06-03",
    excerpt: "Gate three is closed.",
  };
  const second = {
    title: "Harbour access",
    url: "https://harbour.example.org/access",
    truncated: true,
    excerpt: "Open from noon.",
  };
  const { requests } = open(
    "brief",
    ({ path }) => {
      if (path === "/runs/arrival")
        return {
          request: { context: "Harbour circular" },
          evidence: { citations: [citation], gaps: ["Check current hours"] },
        };
      if (path === "/sources")
        return { citations: [second], gaps: ["Check tides"] };
      if (path.endsWith("/working")) return chapter;
    },
    { ...chapter, runId: "arrival" },
  );
  fireEvent.click(await screen.findByText(c.originalEvidence));
  expect(screen.getByText(citation.excerpt)).toBeVisible();
  fireEvent.click(screen.getByText(c.findPublicSources));
  enter(c.publicInput, second.url);
  await press(c.lookup);
  await press(c.attachExcerpt);
  expect(requests("/sources")[0]?.body).toEqual({ urls: [second.url] });
  expect(button(c.attached)).toBeDisabled();
  const draft = screen.getByRole<HTMLTextAreaElement>("textbox", {
    name: c.privateFactsExcerptsAndSources,
  });
  expect(draft.value).toContain(second.excerpt);
  expect(draft.value).toContain(chapter.source);
  expect(draft.value).toContain(c.partialExcerpt);
});
