import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { DiffViewer, parseUnifiedPatch, type DiffComment } from "../../../../components/DiffViewer/versions/1.0.9/DiffViewer";

const comments: DiffComment[] = [
  { id: "review-context", side: "before", line: 1, body: "Context comment" },
  { id: "review-1", side: "before", line: 2, body: "Old value needs review" },
  { id: "review-2", side: "after", line: 2, body: "New value is correct" },
];

describe("DiffViewer 1.0.9-draft.1 contract", () => {
  it("renders the same line change in split columns with stable line numbers", () => {
    renderWithProviders(<DiffViewer before={"keep\nold\ntail"} after={"keep\nnew\ntail"} />);

    const figure = screen.getByTestId("data-display.diff-viewer");
    expect(figure).toHaveAttribute("data-mode", "split");
    expect(within(figure).getByRole("region", { name: "Changes" })).toBeInTheDocument();
    expect(figure.querySelectorAll('[data-rcl-diff-row="removed"]')).toHaveLength(1);
    expect(figure.querySelectorAll('[data-rcl-diff-row="added"]')).toHaveLength(1);
    expect(figure).toHaveTextContent("old");
    expect(figure).toHaveTextContent("new");
    expect(figure).toHaveTextContent("2");
  });

  it("renders a unified ordered stream and navigates between separated hunks", () => {
    renderWithProviders(
      <DiffViewer
        before={"one\nold-a\nthree\nfour\nfive\nsix\nseven\neight\nnine\nold-b\nten"}
        after={"one\nnew-a\nthree\nfour\nfive\nsix\nseven\neight\nnine\nnew-b\nten"}
        mode="unified"
      />,
    );

    const figure = screen.getByTestId("data-display.diff-viewer");
    expect(figure).toHaveAttribute("data-mode", "unified");
    expect(figure.querySelectorAll("[data-rcl-diff-unified]")).toHaveLength(13);
    expect(screen.getByText("1 / 2")).toBeInTheDocument();
    const next = screen.getByRole("button", { name: "Next change" });
    fireEvent.click(next);
    expect(screen.getByText("2 / 2")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Next change" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Previous change" }));
    expect(screen.getByText("1 / 2")).toBeInTheDocument();
  });

  it("anchors comments to the selected side and reports activation", () => {
    const onCommentSelect = vi.fn();
    renderWithProviders(
      <DiffViewer before={"stay\nold"} after={"stay\nnew"} comments={comments} onCommentSelect={onCommentSelect} />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Open comment: New value is correct" }));
    expect(onCommentSelect).toHaveBeenCalledWith(comments[2]);
    expect(screen.getByRole("button", { name: "Open comment: Old value needs review" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open comment: Context comment" })).toBeInTheDocument();
  });

  it("parses file and hunk headers with original old/new line origins", () => {
    const patch = parseUnifiedPatch([
      "diff --git a/src/example.ts b/src/example.ts",
      "index 1234567..abcdef0 100644",
      "--- a/src/example.ts",
      "+++ b/src/example.ts",
      "@@ -7,3 +7,3 @@ function example",
      " context",
      "-old value",
      "+new value",
      " tail",
      "\\ No newline at end of file",
    ].join("\n"));
    const file = patch.files[0]!;
    const hunk = file.hunks[0]!;

    expect(patch.state).toBe("changes");
    expect(file.headers).toEqual([
      "diff --git a/src/example.ts b/src/example.ts",
      "index 1234567..abcdef0 100644",
      "--- a/src/example.ts",
      "+++ b/src/example.ts",
    ]);
    expect(file.oldPath).toBe("a/src/example.ts");
    expect(file.newPath).toBe("b/src/example.ts");
    expect(hunk.header).toBe("@@ -7,3 +7,3 @@ function example");
    expect(hunk.lines).toEqual([
      { kind: "context", text: "context", oldLine: 7, newLine: 7 },
      { kind: "removed", text: "old value", oldLine: 8 },
      { kind: "added", text: "new value", newLine: 8 },
      { kind: "context", text: "tail", oldLine: 9, newLine: 9 },
    ]);
    expect(hunk.metadata).toEqual(["\\ No newline at end of file"]);
  });

  it("renders structured patch origins in split and unified modes", () => {
    const patch = parseUnifiedPatch([
      "diff --git a/file.txt b/file.txt",
      "--- a/file.txt",
      "+++ b/file.txt",
      "@@ -4,3 +4,3 @@",
      " context",
      "-before",
      "+after",
      " tail",
      "@@ -10,3 +10,3 @@ second block",
      " context two",
      "-before two",
      "+after two",
      " tail two",
    ].join("\n"));

    for (const mode of ["split", "unified"] as const) {
      const { unmount } = renderWithProviders(<DiffViewer patch={patch} mode={mode} />);
      const figure = screen.getByTestId("data-display.diff-viewer");
      expect(figure).toHaveAttribute("data-mode", mode);
      expect(figure).toHaveTextContent("file.txt");
      expect(figure).toHaveTextContent("@@ -4,3 +4,3 @@");
      expect(figure.querySelector('[data-rcl-diff-row="removed"]')).toHaveAttribute("data-old-line", "5");
      expect(figure.querySelector('[data-rcl-diff-row="removed"]')).not.toHaveAttribute("data-new-line");
      expect(figure.querySelector('[data-rcl-diff-row="added"]')).toHaveAttribute("data-new-line", "5");
      expect(figure.querySelector('[data-rcl-diff-row="added"]')).not.toHaveAttribute("data-old-line");
      fireEvent.click(within(figure).getByRole("button", { name: "Next change" }));
      expect(within(figure).getByText("2 / 2")).toBeInTheDocument();
      unmount();
    }
  });

  it("makes empty and binary patch states explicit", () => {
    const empty = parseUnifiedPatch("");
    const binary = parseUnifiedPatch([
      "diff --git a/image.png b/image.png",
      "index 1234567..abcdef0 100644",
      "Binary files a/image.png and b/image.png differ",
    ].join("\n"));

    const { unmount } = renderWithProviders(<DiffViewer patch={empty} />);
    expect(screen.getByTestId("data-display.diff-viewer")).toHaveAttribute("data-state", "no-change");
    expect(screen.getByText("No changes")).toBeInTheDocument();
    unmount();

    renderWithProviders(<DiffViewer patch={binary} />);
    expect(binary.files[0]?.status).toBe("binary");
    expect(binary.files[0]?.oldPath).toBe("a/image.png");
    expect(binary.files[0]?.newPath).toBe("b/image.png");
    expect(screen.getByTestId("data-display.diff-viewer")).toHaveTextContent("Binary file");
  });

  it("bounds mounted rows for a large unified patch", () => {
    const context = Array.from({ length: 1200 }, (_, index) => ` line ${index + 1}`);
    const source = [
      "diff --git a/large.txt b/large.txt",
      "--- a/large.txt",
      "+++ b/large.txt",
      "@@ -1,1201 +1,1201 @@",
      ...context,
      "-old final",
      "+new final",
    ].join("\n");
    const patch = parseUnifiedPatch(source);
    renderWithProviders(<DiffViewer patch={patch} mode="unified" />);

    const region = screen.getByRole("region", { name: "Changes" });
    expect(region).toHaveAttribute("data-large", "true");
    expect(region.querySelectorAll("[data-rcl-diff-row]").length).toBeLessThanOrEqual(40);
    expect(region.firstElementChild).toHaveAttribute("style", expect.stringContaining(`${1204 * 24}px`));
  });

  it("bounds mounted rows for a large diff and navigates to an offscreen change", () => {
    const before = Array.from({ length: 1200 }, (_, index) => `line ${index + 1}`).join("\n");
    const after = before.replace("line 1\n", "changed first\n").replace("line 1200", "changed last");
    const { rerender } = renderWithProviders(<DiffViewer before={before} after={after} />);

    const region = screen.getByRole("region", { name: "Changes" });
    expect(region).toHaveAttribute("data-large", "true");
    expect(region.querySelectorAll("[data-rcl-diff-row]").length).toBeLessThanOrEqual(40);
    expect(region.firstElementChild).toHaveAttribute("style", expect.stringContaining(`${1202 * 24}px`));
    fireEvent.click(screen.getByRole("button", { name: "Next change" }));
    expect(screen.getByText("2 / 2")).toBeInTheDocument();
    expect(region.querySelectorAll("[data-rcl-diff-row]").length).toBeLessThanOrEqual(40);
    expect(region).toHaveTextContent("changed last");

    rerender(<DiffViewer before="old" after="new" />);
    expect(region.querySelectorAll("[data-rcl-diff-row]")).toHaveLength(2);
    expect(region).toHaveTextContent("new");
  });
});
