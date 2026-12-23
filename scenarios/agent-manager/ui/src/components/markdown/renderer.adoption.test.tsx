import { Blob as NodeBlob } from "node:buffer";
import assert from "node:assert/strict";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { createElement } from "react";
import { onTestFinished, test, vi } from "vitest";
import { MarkdownRenderer } from "@vrooli/react-component-library/markdown-renderer/0";
import { openExternalMarkdownLink } from "../../utils/markdownLinks.js";
import { renderWithProviders } from "../../test-utils/index.js";

test("released markdown renderer covers operational reports and preserves external link behavior", async () => {
  // Shiki loads its WASM through Blob.stream(), which jsdom lacks.
  vi.stubGlobal("Blob", NodeBlob);
  onTestFinished(() => { vi.unstubAllGlobals(); });
  const writeText = vi.fn().mockResolvedValue(undefined);
  const open = vi.spyOn(window, "open").mockImplementation(() => null);
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
  const longText = "run output ".repeat(300);
  const content = [
    "# Finding", "", "**Important** and *useful* with ~~stale~~ `run-123`.", "",
    "> Inspect the report before retrying.", "", "- first", "- second", "", "1. ordered", "2. evidence", "",
    "[Open report](https://example.test/report)", "", "```json", '{"run_id":"abc"}', "```", "",
    "| Key | Value |", "| --- | --- |", "| status | failed |", "", longText,
  ].join("\n");
  const { container } = renderWithProviders(createElement(MarkdownRenderer, {
    content,
    className: "report-markdown",
    onLinkClick: openExternalMarkdownLink,
  }));

  assert.equal(container.querySelector("h1")?.textContent, "Finding");
  assert.equal(container.querySelectorAll("li").length, 4);
  assert.equal(container.querySelectorAll("th").length, 2);
  assert.ok(screen.getByRole("link", { name: "Open report" }));
  const codeBlock = screen.getByTestId("data-display.code-block");
  assert.ok(codeBlock);
  await waitFor(() => assert.equal(codeBlock.getAttribute("data-highlighted"), "true"), { timeout: 3000 });
  assert.ok(screen.getByRole("button", { name: "Copy" }));
  assert.ok(container.textContent?.replace(/\s+/g, " ").includes(longText.trim()));
  fireEvent.click(screen.getByTestId("primitives.code"));
  await waitFor(() => assert.deepEqual(writeText.mock.calls, [["run-123"]]));
  fireEvent.click(screen.getByRole("link", { name: "Open report" }));
  assert.deepEqual(open.mock.calls[0], ["https://example.test/report", "_blank", "noopener,noreferrer"]);
  open.mockRestore();
});
