import { afterEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import * as highlighter from "../lib/highlighter";
import { SandboxChanges } from "./SandboxChanges";

afterEach(() => vi.restoreAllMocks());

it("positions the visible source rows and preserves syntax colors after scrolling", async () => {
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(100);
  const lines = Array.from({ length: 100 }, (_, i) => `line ${i + 1}`);
  vi.spyOn(highlighter, "highlightCode").mockResolvedValue(lines.map((content, i) => ({
    lineNumber: i + 1, tokens: [{ content, color: "#123456" }],
  })));
  render(<SandboxChanges viewMode="source" isLoading={false} diff={{
    sandboxId: "sandbox", generated: "", files: [],
    stats: { filesChanged: 1, filesAdded: 0, filesModified: 1, filesDeleted: 0, linesAdded: 1, linesRemoved: 1, totalBytes: 100 },
    unifiedDiff: "diff --git a/a.ts b/a.ts\n@@ -1 +1 @@\n-old\n+line 1",
    fileContents: { "a.ts": { fullContent: lines.join("\n") } },
  }} />);
  const viewport = screen.getByTestId("source-content");
  expect(viewport.firstElementChild).toHaveStyle({ height: "2000px" });
  expect(screen.queryByText("line 51")).toBeNull();
  fireEvent.scroll(viewport, { target: { scrollTop: 1000 } });
  const token = await screen.findByText("line 51", { selector: "span" });
  expect(token).toHaveStyle({ color: "rgb(18, 52, 86)" });
  expect(token.closest("[data-testid='diff-line']")?.parentElement).toHaveStyle({ transform: "translateY(1000px)" });
  expect(screen.queryByText("line 1")).toBeNull();
});
