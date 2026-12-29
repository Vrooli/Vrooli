import { describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import type { Piece } from "../desk";
import { preview, unique, type Comparison } from "./data";
import { sentences } from "./reading";
import { chapter, launchEditor } from "./editorFixture";

const piece: Piece = { ...chapter, generation: 3 };
const launch = launchEditor(renderWithProviders);
function open(
  save: (body: unknown, tag: string | null) => Promise<Response>,
  read: () => Piece = () => piece,
) {
  return launch(
    "write",
    ({ path, body, tag }) => {
      if (path.endsWith("/working")) return save(body, tag);
      if (path === "/pieces/port") return read();
    },
    piece,
  ).router;
}
describe("writing desk", () => {
  it("keeps newer keystrokes while a previous save resolves, then flushes before navigating", async () => {
    let answer: (value: Response) => void = () => undefined;
    const waiting = new Promise<Response>((resolve) => {
      answer = resolve;
    });
    const save = vi.fn((_body: unknown, tag: string | null) =>
      tag === '"3"'
        ? waiting
        : Promise.resolve(
            Response.json({ ...piece, text: "Newest draft", generation: 5 }),
          ),
    );
    const router = open(save);
    const field = await screen.findByRole("textbox", {
      name: strings.studioEditor.manuscript,
    });
    fireEvent.change(field, { target: { value: "Earlier draft" } });
    await waitFor(() =>
      expect(save).toHaveBeenCalledWith(
        expect.objectContaining({ text: "Earlier draft" }),
        '"3"',
      ),
    );
    fireEvent.change(field, { target: { value: "Newest draft" } });
    fireEvent.click(
      screen.getByRole("link", { name: strings.studioEditor.reader2 }),
    );
    expect(router.state.location.pathname).toBe("/pieces/port/write");
    answer(Response.json({ ...piece, text: "Earlier draft", generation: 4 }));
    await waitFor(() =>
      expect(router.state.location.pathname).toBe("/pieces/port/reader"),
    );
    expect(save).toHaveBeenLastCalledWith(
      expect.objectContaining({ text: "Newest draft" }),
      '"4"',
    );
    await waitFor(() =>
      expect(document.querySelector(".edReader .prose")?.textContent).toBe(
        "Newest draft",
      ),
    );
  });
  it("retains a stale buffer and waits for an explicit conflict decision", async () => {
    let current = piece;
    const save = vi.fn(() =>
      Promise.resolve(
        Response.json(
          { code: "conflict", message: "Changed elsewhere" },
          { status: 412 },
        ),
      ),
    );
    open(save, () => current);
    const field = await screen.findByRole("textbox", {
      name: strings.studioEditor.manuscript,
    });
    current = { ...piece, text: "Peer draft", generation: 4 };
    fireEvent.change(field, { target: { value: "Local edits" } });
    const load = await screen.findByRole("button", {
      name: strings.studioEditor.loadLatest,
    });
    expect(field).toHaveValue("Local edits");
    expect(screen.getByRole("alert")).toHaveTextContent("Peer draft");
    fireEvent.click(load);
    expect(field).toHaveValue("Peer draft");
    expect(save).toHaveBeenCalledTimes(1);
  });
  it("keeps whitespace, graphemes and omitted changes intact in the acceptance preview", () => {
    const diff: Comparison = {
      currentText: "🌊 a\r\nb",
      baseText: "",
      candidate: "🌊 x\r\ny",
      stale: false,
      preview: "",
      token: "",
      hunks: [
        { id: "a", start: 3, end: 4, before: "a", after: "x" },
        { id: "b", start: 6, end: 7, before: "b", after: "y" },
      ],
    };
    expect(preview(diff, new Set(["b"]))).toBe("🌊 a\r\ny");
    expect(preview(diff, new Set())).toBe(diff.currentText);
    expect(preview(diff, new Set(["a", "b"]))).toBe(diff.candidate);
  });
  it("keeps Japanese and Arabic sentence boundaries at the correct manuscript positions", () => {
    const text = "日の出。もう朝？ متى نغادر؟ الآن!";
    const lines = sentences(text);
    expect(lines.map((line) => line.text)).toEqual([
      "日の出。",
      "もう朝？",
      "متى نغادر؟",
      "الآن!",
    ]);
    for (const line of lines)
      expect(text.slice(line.start, line.start + line.text.length)).toBe(
        line.text,
      );
  });
  it("rejects ambiguous and overlapping spans and preserves offsets in the reading map", () => {
    expect(unique("one one", "one")).toBe(false);
    expect(unique("aaa", "aa")).toBe(false);
    expect(unique("no match", "")).toBe(false);
    const text = "A wave.\n\n  🌊 Another wave!\nA wave.";
    const lines = sentences(text);
    expect(lines).toHaveLength(3);
    for (const line of lines)
      expect(text.slice(line.start, line.start + line.text.length)).toBe(
        line.text,
      );
  });
});
