import assert from "node:assert/strict";
import { createElement } from "react";
import { fireEvent, screen } from "@testing-library/react";
import { test, vi } from "vitest";
import type { RunDiff } from "../../types.js";
import { renderWithProviders } from "../../test-utils/index.js";
import { RunDiffFiles } from "./RunDiffFiles.js";

const diff = {
  files: [
    { path: "src/example.ts", changeType: "modified", additions: 2, deletions: 1, patch: "@@ -7,2 +9,3 @@ fn()\n context\n-removed\n+added one\n+added two" },
    { path: "assets/image.png", changeType: "added", additions: 0, deletions: 0, isBinary: true, patch: "Binary files differ" },
    { path: "empty.txt", changeType: "deleted", additions: 0, deletions: 2, patch: "" },
  ],
} as RunDiff;

test("RunDiffFiles keeps per-file totals, binary and no-change states, and collapse controls", () => {
  renderWithProviders(createElement(RunDiffFiles, { diff }));

  assert.ok(screen.getByText("3 files"));
  assert.ok(screen.getByText("+2", { selector: "header span" }));
  assert.ok(screen.getByText("-3", { selector: "header span" }));
  assert.ok(screen.getByText("Binary file"));
  assert.equal(screen.getAllByText("No changes").length, 1);
  fireEvent.click(screen.getByRole("button", { name: "Collapse" }));
  assert.equal(screen.queryByText("Binary file"), null);
  fireEvent.click(screen.getByRole("button", { name: "Expand" }));
  assert.ok(screen.getByText("Binary file"));
});

test("RunDiffFiles delegates original patch rows and line origins to released DiffViewer", () => {
  renderWithProviders(createElement(RunDiffFiles, { diff }));

  assert.ok(screen.getByText("@@ -7,2 +9,3 @@ fn()"));
  const fileRow = screen.getAllByText("src/example.ts").find((element) => element.closest('[data-rcl-diff-row="file"]'));
  assert.ok(fileRow, "released DiffViewer receives the scenario file path");
  const context = screen.getByText("context").closest("[data-rcl-diff-row]");
  const removed = screen.getByText("removed").closest("[data-rcl-diff-row]");
  const added = screen.getByText("added one").closest("[data-rcl-diff-row]");
  assert.equal(context?.getAttribute("data-old-line"), "7");
  assert.equal(context?.getAttribute("data-new-line"), "9");
  assert.equal(removed?.getAttribute("data-old-line"), "8");
  assert.equal(removed?.getAttribute("data-new-line"), null);
  assert.equal(added?.getAttribute("data-old-line"), null);
  assert.equal(added?.getAttribute("data-new-line"), "10");
});

test("RunDiffFiles keeps per-file selection callbacks at the scenario boundary", () => {
  const onFileSelectionChange = vi.fn();
  renderWithProviders(createElement(RunDiffFiles, { diff, selectable: true, onFileSelectionChange }));

  fireEvent.click(screen.getByRole("checkbox", { name: "Select src/example.ts" }));
  assert.deepEqual(onFileSelectionChange.mock.calls, [["src/example.ts", true]]);
});
