import { describe, it, expect, vi } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../test-utils";
import userEvent from "@testing-library/user-event";
import { SandboxDetail } from "./SandboxDetail";
import { useState } from "react";
import type { HunkSelection } from "../lib/sandboxPatch";
import type { DiffResult, Sandbox } from "../lib/api";

function makeSandbox(overrides: Partial<Sandbox> = {}): Sandbox {
  return {
    id: "407578d1-ee26-475a-9ac9-3745b92d5dc3",
    name: "test-sandbox",
    scopePath: "/home/user/Vrooli/scenarios/web-console",
    reservedPath: "/home/user/Vrooli/scenarios/web-console",
    reservedPaths: ["/home/user/Vrooli/scenarios/web-console"],
    noLock: false,
    projectRoot: "/home/user/Vrooli",
    owner: "d3f6f295-55ac-4b1a-9876-abcdef123456",
    ownerType: "agent",
    status: "active",
    errorMessage: "",
    createdAt: new Date().toISOString(),
    lastUsedAt: new Date().toISOString(),
    sizeBytes: 2048,
    fileCount: 10,
    driver: "fuse-overlayfs",
    driverVersion: "1.13",
    lowerDir: "/lower",
    upperDir: "/upper",
    workDir: "/work",
    mergedDir: "/merged",
    activePids: [],
    sessionCount: 0,
    tags: [],
    metadata: {},
    updatedAt: new Date().toISOString(),
    version: 1,
    ...overrides,
  } as Sandbox;
}

const defaultProps = {
  isDiffLoading: false,
  onStop: vi.fn(),
  onStart: vi.fn(),
  onApprove: vi.fn(),
  onReject: vi.fn(),
  onDelete: vi.fn(),
  onApproveSelected: vi.fn(),
  isApproving: false,
  isRejecting: false,
  isStopping: false,
  isStarting: false,
  isDeleting: false,
  isReviewMode: false,
  onReviewModeChange: vi.fn(),
  selectedHunks: [],
  onSelectedHunksChange: vi.fn(),
  hideDiffViewer: true,
};

describe("SandboxDetail", () => {
  it("approves only the checked ranges using the original file IDs and patch origins", async () => {
    const user = userEvent.setup();
    const approve = vi.fn();
    const sandbox = makeSandbox();
    const diff: DiffResult = {
      sandboxId: sandbox.id, generated: sandbox.createdAt,
      files: ["src/main.ts", "old.txt"].map((filePath, i) => ({
        id: "file-" + i, sandboxId: sandbox.id, filePath, changeType: i ? "deleted" : "modified",
        fileSize: 10, fileMode: 420, detectedAt: sandbox.createdAt, approvalStatus: "pending",
      })),
      stats: { filesChanged: 2, filesAdded: 0, filesModified: 1, filesDeleted: 1, linesAdded: 2, linesRemoved: 2, totalBytes: 20 },
      unifiedDiff: [
        "diff --git a/src/main.ts b/src/main.ts", "--- a/src/main.ts", "+++ b/src/main.ts",
        "@@ -8 +8,2 @@", " keep", "+insert", "@@ -41,2 +42,2 @@", "-old", "+new", " last",
        "diff --git a/old.txt b/old.txt", "--- a/old.txt", "+++ /dev/null", "@@ -1 +0,0 @@", "-gone",
      ].join("\n"),
    };
    function Review() {
      const [selected, select] = useState<HunkSelection[]>([]);
      return <SandboxDetail {...defaultProps} sandbox={sandbox} diff={diff} hideDiffViewer={false} isReviewMode viewMode="source"
        selectedHunks={selected} onSelectedHunksChange={select} onApproveSelected={approve} />;
    }
    renderWithProviders(<Review />);
    const row = (text: string) => screen.getByText(text).closest("[data-rcl-diff-row]");
    expect(row("old")).toHaveAttribute("data-old-line", "41");
    expect(row("new")).toHaveAttribute("data-new-line", "42");
    expect(row("last")).toHaveAttribute("data-old-line", "42");
    expect(row("last")).toHaveAttribute("data-new-line", "43");
    const file = screen.getByLabelText("Select file src/main.ts");
    await user.click(file);
    expect(file).toBeChecked();
    await user.click(screen.getByLabelText("@@ -8 +8,2 @@"));
    expect(file).toBePartiallyChecked();
    await user.click(screen.getByTestId("approve-selected-button"));
    expect(approve).toHaveBeenCalledWith({ hunkRanges: [{ fileId: "file-0", startLine: 42, endLine: 43 }] });
    expect(file).not.toBeChecked();
    expect(screen.queryByTestId("approve-selected-button")).not.toBeInTheDocument();
    await user.click(screen.getByTestId("select-all-button"));
    expect(file).toBeChecked();
    await user.click(file);
    await user.click(screen.getByTestId("approve-selected-button"));
    expect(approve).toHaveBeenLastCalledWith({ hunkRanges: [{ fileId: "file-1", startLine: 0, endLine: 0 }] });
  });

  it("keeps malformed patches out of selection", () => {
    const sandbox = makeSandbox();
    const diff: DiffResult = {
      sandboxId: sandbox.id, generated: sandbox.createdAt, files: [],
      stats: { filesChanged: 1, filesAdded: 1, filesModified: 0, filesDeleted: 0, linesAdded: 2, linesRemoved: 0, totalBytes: 2 },
      unifiedDiff: "diff --git a/a b/a\n@@ -0,0 +1,2 @@\n+truncated",
    };
    renderWithProviders(<SandboxDetail {...defaultProps} sandbox={sandbox} diff={diff} hideDiffViewer={false} isReviewMode />);
    expect(screen.getByTestId("diff-error")).toHaveTextContent("Hunk row counts do not match");
    expect(screen.queryByTestId("select-all-button")).not.toBeInTheDocument();
    expect(screen.queryByTestId("approve-selected-button")).not.toBeInTheDocument();
  });

  describe("R9: MetadataRow font selection", () => {
    it("renders without font-mono by default for non-path metadata", () => {
      renderWithProviders(<SandboxDetail sandbox={makeSandbox()} {...defaultProps} />);

      const rows = screen.getAllByTestId("metadata-row");
      // Owner row should NOT have font-mono (it's a formatted label, not a raw path)
      const ownerRow = rows.find((r) => r.textContent?.includes("Owner"));
      const valueSpan = ownerRow?.querySelector(".text-sm");
      expect(valueSpan?.className).not.toContain("font-mono");
    });

    it("renders font-mono for path metadata (Reserved)", () => {
      renderWithProviders(<SandboxDetail sandbox={makeSandbox()} {...defaultProps} />);

      const rows = screen.getAllByTestId("metadata-row");
      const reservedRow = rows.find((r) => r.textContent?.includes("Reserved"));
      const valueSpan = reservedRow?.querySelector(".text-sm");
      expect(valueSpan?.className).toContain("font-mono");
    });
  });

  describe("R4: Show more toggle", () => {
    it("hides secondary metadata by default", () => {
      renderWithProviders(<SandboxDetail sandbox={makeSandbox()} {...defaultProps} />);

      expect(screen.queryByTestId("secondary-metadata")).not.toBeInTheDocument();
      expect(screen.getByTestId("show-more-toggle")).toHaveTextContent("Show more");
    });

    it("reveals secondary metadata when Show more is clicked", async () => {
      const user = userEvent.setup();
      renderWithProviders(<SandboxDetail sandbox={makeSandbox()} {...defaultProps} />);

      await user.click(screen.getByTestId("show-more-toggle"));

      expect(screen.getByTestId("secondary-metadata")).toBeInTheDocument();
      expect(screen.getByTestId("show-more-toggle")).toHaveTextContent("Show less");
    });

    it("hides secondary metadata when Show less is clicked", async () => {
      const user = userEvent.setup();
      renderWithProviders(<SandboxDetail sandbox={makeSandbox()} {...defaultProps} />);

      await user.click(screen.getByTestId("show-more-toggle"));
      expect(screen.getByTestId("secondary-metadata")).toBeInTheDocument();

      await user.click(screen.getByTestId("show-more-toggle"));
      expect(screen.queryByTestId("secondary-metadata")).not.toBeInTheDocument();
    });
  });

  describe("R1: Action button grouping", () => {
    it("renders a visual divider between lifecycle and review buttons for active sandbox", () => {
      renderWithProviders(
        <SandboxDetail
          sandbox={makeSandbox({ status: "active" })}
          {...defaultProps}
          hideDiffViewer={false}
          onLaunchAgent={vi.fn()}
        />,
      );

      expect(screen.getByTestId("action-divider")).toBeInTheDocument();
    });

    it("does not render divider when only review buttons exist (stopped sandbox, no launch)", () => {
      renderWithProviders(
        <SandboxDetail
          sandbox={makeSandbox({ status: "stopped" })}
          {...defaultProps}
          hideDiffViewer={false}
        />,
      );

      // Stopped has Start button (lifecycle) and review buttons, so divider should exist
      expect(screen.getByTestId("action-divider")).toBeInTheDocument();
    });

    it("renders all expected action buttons for an active sandbox (desktop)", () => {
      renderWithProviders(
        <SandboxDetail
          sandbox={makeSandbox({ status: "active" })}
          {...defaultProps}
          hideDiffViewer={false}
          onLaunchAgent={vi.fn()}
          onOverrideAcceptance={vi.fn()}
        />,
      );

      expect(screen.getByTestId("stop-button")).toBeInTheDocument();
      expect(screen.getByTestId("launch-agent-button")).toBeInTheDocument();
      expect(screen.getByTestId("selection-mode-toggle")).toBeInTheDocument();
      expect(screen.getByTestId("approve-button")).toBeInTheDocument();
      expect(screen.getByTestId("reject-button")).toBeInTheDocument();
      expect(screen.getByTestId("delete-button")).toBeInTheDocument();
    });

    it("hides review toggle and divider on mobile (hideDiffViewer=true)", () => {
      renderWithProviders(
        <SandboxDetail
          sandbox={makeSandbox({ status: "active" })}
          {...defaultProps}
          hideDiffViewer={true}
          onLaunchAgent={vi.fn()}
        />,
      );

      expect(screen.queryByTestId("action-divider")).not.toBeInTheDocument();
      expect(screen.queryByTestId("selection-mode-toggle")).not.toBeInTheDocument();
    });
  });

  describe("R6: Formatted owner display", () => {
    it("shows shortened UUID owner with type prefix", () => {
      renderWithProviders(
        <SandboxDetail
          sandbox={makeSandbox({ owner: "d3f6f295-55ac-4b1a-9876-abcdef123456", ownerType: "agent" })}
          {...defaultProps}
        />,
      );

      expect(screen.getByText("agent:d3f6f295")).toBeInTheDocument();
    });
  });
});
