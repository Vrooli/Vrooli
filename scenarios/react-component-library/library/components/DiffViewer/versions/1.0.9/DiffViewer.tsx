/**
 * @libraryId react-component-library:DiffViewer
 * @displayName DiffViewer
 * @description A line diff with split and unified views, change navigation, comments, and bounded large-file rendering.
 * @version 1.0.9
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

/** @vrooliComponentSource react-component-library:DiffViewer
 * @vrooliComponentSourceSlot data-display.diff-viewer */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { useMemo, useRef, useState, type CSSProperties } from "react";

export type DiffMode = "split" | "unified";
export type DiffComment = {
  id: string;
  side: "before" | "after";
  line: number;
  body: string;
};

export type UnifiedPatchLine =
  | { kind: "context"; text: string; oldLine: number; newLine: number }
  | { kind: "removed"; text: string; oldLine: number }
  | { kind: "added"; text: string; newLine: number };
export type UnifiedPatchHunk = {
  header: string;
  oldStart: number;
  oldCount: number;
  newStart: number;
  newCount: number;
  lines: UnifiedPatchLine[];
  metadata: string[];
};
export type UnifiedPatchFile = {
  oldPath: string | null;
  newPath: string | null;
  headers: string[];
  status: "changed" | "binary";
  hunks: UnifiedPatchHunk[];
};
export type UnifiedPatch = { state: "changes" | "no-change"; files: UnifiedPatchFile[] };
type Change = "context" | "removed" | "added";
type DiffRow = {
  change: Change;
  text: string;
  oldLine?: number;
  newLine?: number;
  hunk?: number;
  header?: "file" | "hunk" | "binary";
};

const MAX_EDIT_DISTANCE = 400;
const ROW_HEIGHT = 24;
const VIEWPORT_HEIGHT = ROW_HEIGHT * 22;
const OVERSCAN = 6;
const styles = `
[data-rcl-diff-viewer] { display: grid; gap: var(--space-2xs); min-inline-size: min(18rem, 100%); color: var(--color-foreground); }
[data-rcl-diff-viewer] figcaption { display: flex; align-items: center; justify-content: space-between; gap: var(--space-sm); color: var(--color-muted-foreground); font: var(--text-overline); letter-spacing: .06em; }
[data-rcl-diff-toolbar] { display: flex; align-items: center; gap: var(--space-2xs); font: var(--text-caption); letter-spacing: normal; }
[data-rcl-diff-toolbar] button, [data-rcl-diff-comment] { border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-control); background: var(--color-surface-raised); color: inherit; font: inherit; }
[data-rcl-diff-toolbar] button { padding: var(--space-3xs) var(--space-xs); }
[data-rcl-diff-toolbar] button:disabled { opacity: .5; }
[data-rcl-diff-scroll] { max-block-size: ${VIEWPORT_HEIGHT}px; overflow: auto; border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-control); background: var(--color-surface-muted); }
[data-rcl-diff-row] { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); block-size: ${ROW_HEIGHT}px; font: var(--text-code); white-space: pre; }
[data-rcl-diff-row="removed"] { background: color-mix(in srgb, var(--color-danger) 8%, var(--color-surface-raised)); }
[data-rcl-diff-row="added"] { background: color-mix(in srgb, var(--color-success) 8%, var(--color-surface-raised)); }
[data-rcl-diff-cell] { display: flex; min-inline-size: 0; gap: var(--space-xs); align-items: center; overflow: visible; padding-inline: var(--space-xs); }
[data-rcl-diff-number] { flex: 0 0 3.5em; color: var(--color-muted-foreground); text-align: end; user-select: none; }
[data-rcl-diff-text] { flex: none; }
[data-rcl-diff-unified] { grid-column: 1 / -1; }
[data-rcl-diff-sign] { flex: 0 0 1ch; color: var(--color-muted-foreground); }
[data-rcl-diff-comment] { flex: none; max-inline-size: 12rem; overflow: hidden; padding: 0 var(--space-3xs); text-overflow: ellipsis; white-space: nowrap; }
@media (max-width: 38rem) { [data-rcl-diff-viewer] { min-inline-size: 0; } [data-rcl-diff-row] { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } }
`;

const HUNK_HEADER = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(.*)$/;

/** Parse unified diff text once at the boundary; rendered rows retain source origins. */
export function parseUnifiedPatch(source: string): UnifiedPatch {
  const files: UnifiedPatchFile[] = [];
  let file: UnifiedPatchFile | undefined;
  let hunk: UnifiedPatchHunk | undefined;
  let oldLine = 0;
  let newLine = 0;
  let oldRead = 0;
  let newRead = 0;
  const ensureFile = () =>
    (file ??= { oldPath: null, newPath: null, headers: [], status: "changed", hunks: [] });
  const lines = source.replace(/\r\n?/g, "\n").split("\n");
  for (const line of lines) {
    if (line.startsWith("diff --git ")) {
      const paths = /^diff --git (a\/.+) (b\/.+)$/.exec(line);
      file = {
        oldPath: paths?.[1] ?? null,
        newPath: paths?.[2] ?? null,
        headers: [line],
        status: "changed",
        hunks: [],
      };
      files.push(file);
      hunk = undefined;
      continue;
    }
    if (line.startsWith("--- ")) {
      const target = ensureFile();
      target.oldPath = line.slice(4) === "/dev/null" ? null : line.slice(4).replace(/\t.*$/, "");
      target.headers.push(line);
      hunk = undefined;
      continue;
    }
    if (line.startsWith("+++ ")) {
      const target = ensureFile();
      target.newPath = line.slice(4) === "/dev/null" ? null : line.slice(4).replace(/\t.*$/, "");
      target.headers.push(line);
      hunk = undefined;
      continue;
    }
    const header = HUNK_HEADER.exec(line);
    if (header) {
      const target = ensureFile();
      hunk = {
        header: line,
        oldStart: Number(header[1]),
        oldCount: Number(header[2] ?? 1),
        newStart: Number(header[3]),
        newCount: Number(header[4] ?? 1),
        lines: [],
        metadata: [],
      };
      target.hunks.push(hunk);
      oldLine = hunk.oldStart;
      newLine = hunk.newStart;
      oldRead = 0;
      newRead = 0;
      continue;
    }
    if (line === "\\ No newline at end of file") {
      if (hunk) hunk.metadata.push(line);
      else ensureFile().headers.push(line);
      continue;
    }
    if (/^(?:Binary files .* differ|GIT binary patch)/.test(line)) {
      const target = ensureFile();
      target.status = "binary";
      target.headers.push(line);
      hunk = undefined;
      continue;
    }
    if (hunk && line.length) {
      const marker = line[0];
      const text = line.slice(1);
      if (marker === " ") {
        hunk.lines.push({ kind: "context", text, oldLine: oldLine++, newLine: newLine++ });
        oldRead++;
        newRead++;
      } else if (marker === "-") {
        hunk.lines.push({ kind: "removed", text, oldLine: oldLine++ });
        oldRead++;
      } else if (marker === "+") {
        hunk.lines.push({ kind: "added", text, newLine: newLine++ });
        newRead++;
      } else {
        throw new Error(`Unsupported unified diff row: ${line}`);
      }
      if (oldRead > hunk.oldCount || newRead > hunk.newCount)
        throw new Error(`Hunk exceeds declared range: ${hunk.header}`);
      continue;
    }
    if (line) ensureFile().headers.push(line);
  }
  for (const item of files)
    for (const block of item.hunks) {
      if (
        block.lines.filter((row) => row.kind !== "added").length !== block.oldCount ||
        block.lines.filter((row) => row.kind !== "removed").length !== block.newCount
      ) {
        throw new Error(`Hunk row counts do not match: ${block.header}`);
      }
    }
  return { state: files.length ? "changes" : "no-change", files };
}

function patchRows(patch: UnifiedPatch): { rows: DiffRow[]; starts: number[] } {
  const rows: DiffRow[] = [];
  const starts: number[] = [];
  let hunkIndex = 0;
  for (const file of patch.files) {
    const path = file.newPath ?? file.oldPath ?? "(unknown file)";
    rows.push({
      change: "context",
      text: `${path}${file.oldPath && file.newPath && file.oldPath !== file.newPath ? ` ← ${file.oldPath}` : ""}`,
      header: "file",
    });
    if (file.status === "binary")
      rows.push({ change: "context", text: "Binary file", header: "binary" });
    for (const block of file.hunks) {
      const id = hunkIndex++;
      rows.push({ change: "context", text: block.header, hunk: id, header: "hunk" });
      const firstChanged = block.lines.findIndex((row) => row.kind !== "context");
      if (firstChanged >= 0) starts.push(rows.length + firstChanged);
      rows.push(
        ...block.lines.map((row) => ({
          change: row.kind,
          text: row.text,
          oldLine: "oldLine" in row ? row.oldLine : undefined,
          newLine: "newLine" in row ? row.newLine : undefined,
          hunk: id,
        })),
      );
    }
  }
  return { rows, starts };
}

function splitLines(text: string): string[] {
  return text === "" ? [] : text.replace(/\r\n?/g, "\n").split("\n");
}

function lineDiff(before: string, after: string): DiffRow[] {
  const oldLines = splitLines(before);
  const newLines = splitLines(after);
  const rows: DiffRow[] = [];
  let oldStart = 0;
  let newStart = 0;
  while (
    oldStart < oldLines.length &&
    oldStart < newLines.length &&
    oldLines[oldStart] === newLines[newStart]
  ) {
    rows.push({
      change: "context",
      text: oldLines[oldStart]!,
      oldLine: oldStart + 1,
      newLine: newStart + 1,
    });
    oldStart++;
    newStart++;
  }
  let oldEnd = oldLines.length;
  let newEnd = newLines.length;
  while (oldEnd > oldStart && newEnd > newStart && oldLines[oldEnd - 1] === newLines[newEnd - 1]) {
    oldEnd--;
    newEnd--;
  }

  const oldMiddle = oldLines.slice(oldStart, oldEnd);
  const newMiddle = newLines.slice(newStart, newEnd);
  const edits = myers(oldMiddle, newMiddle);
  if (edits) {
    let oldLine = oldStart;
    let newLine = newStart;
    for (const edit of edits) {
      if (edit === "=") {
        rows.push({
          change: "context",
          text: oldMiddle[oldLine - oldStart]!,
          oldLine: oldLine + 1,
          newLine: newLine + 1,
        });
        oldLine++;
        newLine++;
      } else if (edit === "-") {
        rows.push({
          change: "removed",
          text: oldMiddle[oldLine - oldStart]!,
          oldLine: oldLine + 1,
        });
        oldLine++;
      } else {
        rows.push({ change: "added", text: newMiddle[newLine - newStart]!, newLine: newLine + 1 });
        newLine++;
      }
    }
  } else {
    oldMiddle.forEach((text, index) =>
      rows.push({ change: "removed", text, oldLine: oldStart + index + 1 }),
    );
    newMiddle.forEach((text, index) =>
      rows.push({ change: "added", text, newLine: newStart + index + 1 }),
    );
  }

  for (let index = oldEnd; index < oldLines.length; index++) {
    rows.push({
      change: "context",
      text: oldLines[index]!,
      oldLine: index + 1,
      newLine: newEnd + index - oldEnd + 1,
    });
  }
  return rows;
}

// Myers keeps sparse edits linear in file size; unusually large edit-distance
// inputs fall back to one honest replacement block instead of quadratic work.
function myers(oldLines: string[], newLines: string[]): Array<"=" | "+" | "-"> | undefined {
  const n = oldLines.length;
  const m = newLines.length;
  if (!n || !m) {
    const edits: Array<"=" | "+" | "-"> = [];
    for (let index = 0; index < n; index++) edits.push("-");
    for (let index = 0; index < m; index++) edits.push("+");
    return edits;
  }
  const frontier = new Map<number, number>([[1, 0]]);
  const trace: Map<number, number>[] = [];
  for (let distance = 0; distance <= Math.min(n + m, MAX_EDIT_DISTANCE); distance++) {
    trace.push(new Map(frontier));
    for (let diagonal = -distance; diagonal <= distance; diagonal += 2) {
      const down =
        diagonal === -distance ||
        (diagonal !== distance &&
          (frontier.get(diagonal - 1) ?? -1) < (frontier.get(diagonal + 1) ?? -1));
      let x = down ? (frontier.get(diagonal + 1) ?? 0) : (frontier.get(diagonal - 1) ?? 0) + 1;
      let y = x - diagonal;
      while (x < n && y < m && oldLines[x] === newLines[y]) {
        x++;
        y++;
      }
      frontier.set(diagonal, x);
      if (x >= n && y >= m) return backtrack(trace, oldLines, newLines, distance);
    }
  }
  return undefined;
}

function backtrack(
  trace: Map<number, number>[],
  oldLines: string[],
  newLines: string[],
  distance: number,
): Array<"=" | "+" | "-"> {
  let x = oldLines.length;
  let y = newLines.length;
  const edits: Array<"=" | "+" | "-"> = [];
  for (let d = distance; d >= 0; d--) {
    const frontier = trace[d]!;
    const diagonal = x - y;
    const previousDiagonal =
      diagonal === -d ||
      (diagonal !== d && (frontier.get(diagonal - 1) ?? -1) < (frontier.get(diagonal + 1) ?? -1))
        ? diagonal + 1
        : diagonal - 1;
    const previousX = frontier.get(previousDiagonal) ?? 0;
    const previousY = previousX - previousDiagonal;
    while (x > previousX && y > previousY) {
      edits.push("=");
      x--;
      y--;
    }
    if (d > 0) {
      if (x === previousX) {
        edits.push("+");
        y--;
      } else {
        edits.push("-");
        x--;
      }
    }
  }
  return edits.reverse();
}

function assignHunks(rows: DiffRow[]): { rows: DiffRow[]; starts: number[] } {
  const changed = rows
    .map((row, index) => (row.change === "context" ? -1 : index))
    .filter((index) => index >= 0);
  const starts: number[] = [];
  let hunk = -1;
  let lastChanged = -Infinity;
  for (const index of changed) {
    if (index - lastChanged > 7) {
      starts.push(index);
      hunk++;
    }
    rows[index]!.hunk = hunk;
    lastChanged = index;
  }
  return { rows, starts };
}

export const DiffViewer = withClassName(function DiffViewer({
  before = "",
  after = "",
  patch,
  mode = "split",
  comments = [],
  onCommentSelect,
  className,
  style,
}: {
  before?: string;
  after?: string;
  patch?: UnifiedPatch;
  mode?: DiffMode;
  comments?: readonly DiffComment[];
  onCommentSelect?: (comment: DiffComment) => void;
  className?: string;
  style?: CSSProperties;
}) {
  const strings = useStrings();
  const scrollRef = useRef<HTMLDivElement>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [navigation, setNavigation] = useState<{
    before: string;
    after: string;
    patch?: UnifiedPatch;
    hunk: number;
  }>({ before: "", after: "", hunk: 0 });
  const { rows, starts } = useMemo(
    () => (patch ? patchRows(patch) : assignHunks(lineDiff(before, after))),
    [patch, before, after],
  );
  const sameSource = patch
    ? navigation.patch === patch
    : navigation.before === before && navigation.after === after;
  const activeHunk = sameSource ? Math.min(navigation.hunk, Math.max(starts.length - 1, 0)) : 0;
  const windowSize = Math.ceil(VIEWPORT_HEIGHT / ROW_HEIGHT) + OVERSCAN * 2;
  const first = Math.min(
    Math.max(0, rows.length - windowSize),
    Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN),
  );
  const last = Math.min(rows.length, first + windowSize);
  const visibleRows = rows.slice(first, last);
  const moveHunk = (direction: -1 | 1) => {
    const next = Math.max(0, Math.min(starts.length - 1, activeHunk + direction));
    setNavigation({ before, after, patch, hunk: next });
    const top = starts[next]! * ROW_HEIGHT;
    if (scrollRef.current) scrollRef.current.scrollTop = top;
    setScrollTop(top);
  };
  const sideComments = (side: DiffComment["side"], line?: number) =>
    comments.filter((comment) => comment.side === side && comment.line === line);
  const renderComment = (comment: DiffComment) => (
    <button
      key={comment.id}
      type="button"
      data-rcl-diff-comment
      aria-label={
        strings("data-display.diff-viewer.open-comment", "Open comment") + `: ${comment.body}`
      }
      onClick={() => onCommentSelect?.(comment)}
    >
      {comment.body}
    </button>
  );
  const renderCell = (
    side: DiffComment["side"],
    line: number | undefined,
    text: string,
    sign: string,
  ) => (
    <span data-rcl-diff-cell>
      <span data-rcl-diff-number>{line ?? ""}</span>
      <span data-rcl-diff-sign aria-hidden="true">
        {sign}
      </span>
      <span data-rcl-diff-text>{text || " "}</span>
      {sideComments(side, line).map(renderComment)}
    </span>
  );

  return (
    <figure
      data-testid="data-display.diff-viewer"
      data-rcl-diff-viewer
      data-mode={mode}
      data-state={patch?.state ?? (starts.length ? "changes" : "no-change")}
      aria-label={strings("data-display.diff-viewer.diff", "Diff")}
      className={className}
      style={style}
    >
      <StyleSheet libraryId="react-component-library:DiffViewer" version="1.0.9" css={styles} />
      <figcaption>
        {strings("data-display.diff-viewer.version-comparison", "Version comparison")}
        <span data-rcl-diff-toolbar>
          <button
            type="button"
            aria-label={strings("data-display.diff-viewer.previous-change", "Previous change")}
            disabled={!starts.length || activeHunk === 0}
            onClick={() => moveHunk(-1)}
          >
            ↑
          </button>
          <span aria-live="polite">
            {starts.length
              ? `${activeHunk + 1} / ${starts.length}`
              : strings("data-display.diff-viewer.no-changes", "No changes")}
          </span>
          <button
            type="button"
            aria-label={strings("data-display.diff-viewer.next-change", "Next change")}
            disabled={!starts.length || activeHunk >= starts.length - 1}
            onClick={() => moveHunk(1)}
          >
            ↓
          </button>
        </span>
      </figcaption>
      <div
        ref={scrollRef}
        data-rcl-diff-scroll
        data-large={rows.length > 200 ? "true" : undefined}
        onScroll={(event) => setScrollTop(event.currentTarget.scrollTop)}
        role="region"
        aria-label={strings("data-display.diff-viewer.changes", "Changes")}
      >
        <div style={{ blockSize: rows.length * ROW_HEIGHT, position: "relative" }}>
          {visibleRows.map((row, offset) => {
            const index = first + offset;
            const rowType = row.header ?? (row.change === "context" ? "context" : row.change);
            const sign = row.change === "added" ? "+" : row.change === "removed" ? "−" : " ";
            return (
              <div
                key={`${row.oldLine ?? ""}:${row.newLine ?? ""}:${index}`}
                data-rcl-diff-row={rowType}
                data-hunk={row.hunk}
                data-old-line={row.oldLine}
                data-new-line={row.newLine}
                style={{
                  position: "absolute",
                  insetBlockStart: index * ROW_HEIGHT,
                  insetInline: 0,
                }}
              >
                {row.header ? (
                  <span data-rcl-diff-cell data-rcl-diff-unified>
                    {row.text}
                  </span>
                ) : mode === "unified" ? (
                  <span data-rcl-diff-cell data-rcl-diff-unified>
                    <span data-rcl-diff-number>{row.newLine ?? row.oldLine ?? ""}</span>
                    <span data-rcl-diff-sign aria-hidden="true">
                      {sign}
                    </span>
                    <span data-rcl-diff-text>{row.text || " "}</span>
                    {(row.change === "removed"
                      ? sideComments("before", row.oldLine)
                      : row.change === "added"
                        ? sideComments("after", row.newLine)
                        : [
                            ...sideComments("before", row.oldLine),
                            ...sideComments("after", row.newLine),
                          ]
                    ).map(renderComment)}
                  </span>
                ) : (
                  <>
                    {renderCell(
                      "before",
                      row.oldLine,
                      row.change === "added" ? "" : row.text,
                      row.change === "added" ? "" : sign,
                    )}
                    {renderCell(
                      "after",
                      row.newLine,
                      row.change === "removed" ? "" : row.text,
                      row.change === "removed" ? "" : sign,
                    )}
                  </>
                )}
              </div>
            );
          })}
        </div>
      </div>
    </figure>
  );
});
