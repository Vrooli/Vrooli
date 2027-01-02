import { parseUnifiedPatch, type UnifiedPatch } from "@vrooli/react-component-library/DiffViewer/1";
import type { ChangeType, DiffResult } from "./api";

export interface HunkSelection {
  fileId: string;
  filePath: string;
  startLine: number;
  endLine: number;
  hunkIndex: number;
}

export function sandboxPatch(diff?: DiffResult) {
  try {
    const changes = new Map(diff?.files?.map(change => [change.filePath, change]));
    const files = parseUnifiedPatch(diff?.unifiedDiff ?? "").files.map(file => {
      const oldPath = file.oldPath?.replace(/^a\//, "") ?? null;
      const newPath = file.newPath?.replace(/^b\//, "") ?? null;
      const path = newPath ?? oldPath ?? "";
      const change = changes.get(path);
      const changeType: ChangeType = change?.changeType ?? (!newPath ? "deleted" : !oldPath ? "added" : "modified");
      const patch: UnifiedPatch = { state: "changes", files: [{ ...file, oldPath, newPath }] };
      const ranges = change ? file.hunks.map(({ newStart, newCount }, hunkIndex) => ({
        fileId: change.id, filePath: path, hunkIndex, startLine: newStart,
        // Approval matches the hunk start inclusively, even for a deletion with no new rows.
        endLine: newStart + Math.max(1, newCount) - 1,
      })) : [];
      return { path, change, changeType, patch, ranges };
    });
    return { files };
  } catch (error) {
    return { files: [], error: error instanceof Error ? error : new Error("Cannot read patch") };
  }
}

export type SandboxFile = ReturnType<typeof sandboxPatch>["files"][number];
