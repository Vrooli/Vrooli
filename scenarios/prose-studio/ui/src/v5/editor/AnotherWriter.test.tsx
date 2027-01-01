import { beforeEach, expect, it, vi } from "vitest";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import enJson from "../../i18n/locales/en.json";
import jaJson from "../../i18n/locales/ja.json";
import arJson from "../../i18n/locales/ar.json";
import {
  chapter,
  change,
  launchEditor,
  unavailable,
} from "./editorFixture";

const open = launchEditor(renderWithProviders);
const en = enJson.studioEditor;
const ja = jaJson.studioEditor;
const ar = arJson.studioEditor;

const piece = {
  ...chapter,
  brief: "Help walkers make the last ferry.",
  source: "Timetable: route 7 leaves at 06:10.",
  notes: [
    {
      id: "secret",
      pieceId: "port",
      text: "Private note about a colleague",
      quote: "ferry",
      resolved: false,
      createdAt: chapter.updatedAt,
      revisionId: "v4",
      anchored: true,
    },
  ],
  reviewNote: "Private review note",
};

beforeEach(async () => {
  await setLocale("en");
});

it("builds a local assignment with source and draft off by default and copies the exact preview", async () => {
  const { calls } = open("brief", undefined, piece);
  const summary = await screen.findByText(en.workWithAnotherWriter);
  const details = summary.closest("details");
  expect(details).not.toHaveAttribute("open");
  fireEvent.click(summary);
  expect(details).toHaveAttribute("open");
  const preview = screen.getByRole<HTMLTextAreaElement>("textbox", {
    name: en.writingAssignmentPreview,
  });
  expect(preview).toHaveAttribute("readonly");
  expect(preview.value).toContain(en.anotherWriterAssignmentIntro);
  expect(preview.value).toContain("Format: Chapter");
  expect(preview.value).toContain(
    "Intended reader and effect: Help walkers make the last ferry.",
  );
  expect(preview.value).toContain(en.anotherWriterInstructions);
  expect(preview.value).toContain(en.anotherWriterReturn);
  expect(preview.value).not.toContain(piece.source);
  expect(preview.value).not.toContain(piece.text);
  expect(preview.value).not.toContain("Private note about a colleague");
  expect(preview.value).not.toContain("Private review note");
  const source = screen.getByRole("checkbox", {
    name: en.includeSourceText,
  });
  const draft = screen.getByRole("checkbox", {
    name: en.includeCurrentDraft,
  });
  expect(source).not.toBeChecked();
  expect(draft).not.toBeChecked();
  fireEvent.click(source);
  expect(preview.value).toContain(piece.source);
  expect(preview.value).not.toContain(piece.text);
  fireEvent.click(draft);
  expect(preview.value).toContain(piece.text);
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  fireEvent.click(screen.getByRole("button", { name: en.copyAssignment }));
  await screen.findByText(en.assignmentCopied);
  expect(writeText).toHaveBeenCalledWith(preview.value);
  expect(calls.filter((call) => call.method !== "GET")).toEqual([]);
});

it("falls back to a selected preview when clipboard copy fails", async () => {
  open("brief", undefined, piece);
  const preview = await screen.findByRole<HTMLTextAreaElement>("textbox", {
    name: en.writingAssignmentPreview,
  });
  const writeText = vi.fn().mockRejectedValue(new Error("denied"));
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  fireEvent.click(screen.getByRole("button", { name: en.copyAssignment }));
  await screen.findByText(en.assignmentCopyFallback);
  expect(writeText).toHaveBeenCalledWith(preview.value);
  expect(preview).toHaveFocus();
  expect(preview.selectionStart).toBe(0);
  expect(preview.selectionEnd).toBe(preview.value.length);
});

it("rejects identical text and sends a changed returned version for manual comparison", async () => {
  const feedback = {
    id: "returned",
    pieceId: "port",
    generation: 4,
    baseId: "v4",
    createdAt: chapter.updatedAt,
    message: en.anotherWriterManualMessage,
    count: 1,
    status: "saved",
  };
  const { requests, router } = open(
    "brief",
    ({ path, method }) =>
      path === "/pieces/port/requests" && method === "POST"
        ? feedback
        : undefined,
    piece,
  );
  fireEvent.click(await screen.findByText(en.workWithAnotherWriter));
  const input = await screen.findByRole("textbox", {
    name: en.returnedVersion,
  });
  const compare = () =>
    screen.getByRole("button", { name: en.compareReturnedVersion });
  expect(compare()).toBeDisabled();
  change(input, "   ");
  expect(compare()).toBeDisabled();
  change(input, piece.text);
  fireEvent.click(compare());
  expect(await screen.findByText(en.anotherWriterIdentical)).toBeVisible();
  expect(requests("/pieces/port/requests")).toEqual([]);
  expect(input).toHaveValue(piece.text);
  change(input, "Take route 7 to the ferry.");
  fireEvent.click(compare());
  await waitFor(() =>
    expect(requests("/pieces/port/requests")).toHaveLength(1),
  );
  const sent = requests("/pieces/port/requests")[0];
  expect(sent).toMatchObject({
    tag: '"4"',
    body: {
      message: en.anotherWriterManualMessage,
      candidate: "Take route 7 to the ferry.",
      count: 1,
    },
  });
  expect(sent?.body).not.toHaveProperty("passage");
  await waitFor(() =>
    expect(router.state.location.pathname).toBe("/pieces/port/revise"),
  );
  expect(requests("/pieces/port/requests").length).toBeGreaterThan(0);
});

it("keeps the pasted version and restores the button after a comparison failure", async () => {
  const { requests } = open(
    "brief",
    ({ path, method }) =>
      path === "/pieces/port/requests" && method === "POST"
        ? unavailable()
        : undefined,
    piece,
  );
  fireEvent.click(await screen.findByText(en.workWithAnotherWriter));
  const input = await screen.findByRole("textbox", {
    name: en.returnedVersion,
  });
  change(input, "Take route 7, then the ferry.");
  fireEvent.click(
    screen.getByRole("button", { name: en.compareReturnedVersion }),
  );
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Connection lost",
  );
  expect(input).toHaveValue("Take route 7, then the ferry.");
  await waitFor(() =>
    expect(
      screen.getByRole("button", { name: en.compareReturnedVersion }),
    ).toBeEnabled(),
  );
  expect(requests("/pieces/port/requests")).toHaveLength(1);
});

it("keeps verification notes and capture metadata out of reader copy", async () => {
  open("brief", undefined, piece);
  const preview = await screen.findByRole<HTMLTextAreaElement>("textbox", {
    name: en.writingAssignmentPreview,
  });
  expect(preview.value).toContain(
    "Leave internal verification notes, editorial reminders, and capture metadata out of reader copy unless the brief asks for them.",
  );
  expect(preview.value).toContain("Retain citations when requested.");
  expect(en.anotherWriterInstructions).not.toMatch(/[:;]/);
  expect(ja.anotherWriterInstructions).not.toMatch(/[:;]/);
  expect(ar.anotherWriterInstructions).not.toMatch(/[:;]/);
  expect(en.anotherWriterInstructions).not.toContain("Return only");
  expect(en.anotherWriterReturn).toContain("Return only");
});

it("stays off the plan view", async () => {
  open("plan");
  await screen.findByRole("link", {
    name: new RegExp(en.compareTakes),
  });
  expect(screen.queryByText(en.workWithAnotherWriter)).toBeNull();
});

it("localizes the assignment and respects right-to-left direction", async () => {
  open("brief", undefined, piece);
  await screen.findByText(en.workWithAnotherWriter);
  await act(async () => {
    await setLocale("ja");
  });
  expect(await screen.findByText(ja.workWithAnotherWriter)).toBeVisible();
  const japanese = screen.getByRole<HTMLTextAreaElement>("textbox", {
    name: ja.writingAssignmentPreview,
  });
  expect(japanese.value).toContain(ja.anotherWriterInstructions);
  expect(japanese.value).toContain(piece.brief);
  await act(async () => {
    await setLocale("ar");
  });
  expect(await screen.findByText(ar.workWithAnotherWriter)).toBeVisible();
  const arabic = screen.getByRole<HTMLTextAreaElement>("textbox", {
    name: ar.writingAssignmentPreview,
  });
  expect(arabic.value).toContain(ar.anotherWriterInstructions);
  expect(document.documentElement.dir).toBe("rtl");
});
