import { useEffect, useId, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent } from "react";
import { AlertTriangle, Check, Loader2, PencilLine, WrapText } from "lucide-react";

import { useFileViewerText } from "../i18n/context.js";
import { strings } from "../i18n/strings.js";
import { cn } from "../lib/classnames.js";
import { VIEW_PREFERENCE_KEYS } from "../lib/viewPreferences.js";
import type { PreviewModel } from "../source/types.js";
import { PreviewToolbar } from "../preview/renderers/ArtifactChrome.js";
import { ViewerButton, ViewerIconButton } from "../preview/renderers/ViewerControls.js";
import { useViewPreference } from "../preview/useViewPreference.js";
import type { PreviewEditState } from "./state.js";

export interface FileEditorProps {
  model: PreviewModel;
  edit: PreviewEditState;
  onContentChange: (content: string) => void;
  onSave: () => void;
  onCancel: () => void;
  onReload: () => void;
}

const FONT_SIZES = [11, 12, 13, 14, 15, 16, 18];

function lineCountOf(value: string): number {
  let count = 1;
  for (let index = 0; index < value.length; index++) {
    if (value.charCodeAt(index) === 10) count++;
  }
  return count;
}

function lineNumbersOf(count: number): string {
  const lines: string[] = [];
  for (let line = 1; line <= count; line++) lines.push(String(line));
  return lines.join("\n");
}

function cursorAt(value: string, position: number): { line: number; column: number } {
  const safe = Math.max(0, Math.min(position, value.length));
  let line = 1;
  let lastBreak = -1;
  for (let index = 0; index < safe; index++) {
    if (value.charCodeAt(index) === 10) {
      line++;
      lastBreak = index;
    }
  }
  return { line, column: safe - lastBreak };
}

function lineStartAt(value: string, position: number): number {
  const index = value.lastIndexOf("\n", Math.max(0, position - 1));
  return index < 0 ? 0 : index + 1;
}

function indentUnitFor(value: string): string {
  const match = value.match(/^(?:\t| {2,4})\S/m);
  if (match?.[0].startsWith("\t")) return "\t";
  const spaces = match?.[0].match(/^ +/)?.[0].length ?? 0;
  return spaces >= 4 ? "    " : "  ";
}

function offsetAtLineStart(value: string, line: number): number {
  if (line <= 1) return 0;
  let current = 1;
  for (let index = 0; index < value.length; index++) {
    if (value.charCodeAt(index) !== 10) continue;
    current++;
    if (current === line) return index + 1;
  }
  return value.length;
}

/**
 * In-place text editor for an editable file target. It reuses the viewer's
 * source preferences (wrap, size) and keeps the repository's one-row chrome
 * contract: status and actions live in a single tool row, with line/column
 * feedback in the status bar and actionable errors above the text.
 */
export function FileEditor({ model, edit, onContentChange, onSave, onCancel, onReload }: FileEditorProps) {
  const { t } = useFileViewerText();
  const copy = strings.editor;
  const errorId = useId();
  const plainText = model.kind === "text";
  const [wrap, setWrap] = useViewPreference(VIEW_PREFERENCE_KEYS.codeWrap, plainText, (value): value is boolean => typeof value === "boolean");
  const [fontSize] = useViewPreference(VIEW_PREFERENCE_KEYS.codeFontSize, plainText ? 14 : 13, (value): value is number => typeof value === "number" && FONT_SIZES.includes(value));
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const gutterRef = useRef<HTMLDivElement>(null);
  const pendingSelectionRef = useRef<{ start: number; end: number } | null>(null);
  const [cursor, setCursor] = useState(() => cursorAt(edit.content, 0));
  const dirty = edit.content !== edit.baseline;
  const lineCount = useMemo(() => lineCountOf(edit.content), [edit.content]);
  const lineNumbers = useMemo(() => lineNumbersOf(lineCount), [lineCount]);
  const digits = String(lineCount).length;

  const setSelection = (start: number, end: number, value = edit.content) => {
    pendingSelectionRef.current = { start, end };
    setCursor(cursorAt(value, start));
  };

  useEffect(() => {
    const textarea = textareaRef.current;
    if (!textarea) return;
    const start = model.line ? offsetAtLineStart(edit.content, model.line) : 0;
    textarea.focus({ preventScroll: true });
    textarea.setSelectionRange(start, start);
    setCursor(cursorAt(edit.content, start));
    // Only the initial mount positions the caret; later saves keep the user's place.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    const selection = pendingSelectionRef.current;
    const textarea = textareaRef.current;
    if (!selection || !textarea) return;
    pendingSelectionRef.current = null;
    textarea.setSelectionRange(selection.start, selection.end);
  }, [edit.content]);

  const syncCursor = (element: HTMLTextAreaElement) => {
    setCursor(cursorAt(element.value, element.selectionStart));
  };

  const replaceRange = (start: number, end: number, insert: string) => {
    const next = edit.content.slice(0, start) + insert + edit.content.slice(end);
    onContentChange(next);
    setSelection(start + insert.length, start + insert.length, next);
  };

  const handleTab = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    event.preventDefault();
    const textarea = event.currentTarget;
    const value = edit.content;
    const start = textarea.selectionStart;
    const end = textarea.selectionEnd;
    const unit = indentUnitFor(value);

    if (start === end) {
      if (event.shiftKey) {
        const lineStart = lineStartAt(value, start);
        const prefix = value.slice(lineStart, start);
        const removable = prefix.startsWith("\t") ? 1 : Math.min(prefix.match(/^ +/)?.[0].length ?? 0, unit.length);
        if (removable > 0) {
          const next = value.slice(0, lineStart) + value.slice(lineStart + removable);
          onContentChange(next);
          setSelection(start - removable, end - removable, next);
        }
        return;
      }
      replaceRange(start, end, unit);
      return;
    }

    const lineStart = lineStartAt(value, start);
    const lastLineEnd = value.indexOf("\n", end);
    const blockEnd = lastLineEnd === -1 ? value.length : lastLineEnd;
    const lines = value.slice(lineStart, blockEnd).split("\n");
    let deltaStart = 0;
    let deltaEnd = 0;
    const nextLines = lines.map((line, index) => {
      if (event.shiftKey) {
        const removable = line.startsWith("\t") ? 1 : Math.min(line.match(/^ +/)?.[0].length ?? 0, unit.length);
        if (index === 0) deltaStart -= removable;
        if (index === lines.length - 1) deltaEnd -= removable;
        return line.slice(removable);
      }
      if (index === 0) deltaStart += unit.length;
      if (index === lines.length - 1) deltaEnd += unit.length;
      return unit + line;
    });
    const next = value.slice(0, lineStart) + nextLines.join("\n") + value.slice(blockEnd);
    onContentChange(next);
    setSelection(Math.max(lineStart, start + deltaStart), Math.max(lineStart, end + deltaEnd), next);
  };

  const handleEnter = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.nativeEvent.isComposing) return;
    event.preventDefault();
    const textarea = event.currentTarget;
    const value = edit.content;
    const start = textarea.selectionStart;
    const end = textarea.selectionEnd;
    const lineStart = lineStartAt(value, start);
    const indent = value.slice(lineStart, start).match(/^[ \t]*/)?.[0] ?? "";
    replaceRange(start, end, `\n${indent}`);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === "Tab") {
      handleTab(event);
    } else if (event.key === "Enter") {
      handleEnter(event);
    } else if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "s") {
      event.preventDefault();
      if (dirty && !edit.saving && edit.errorCode !== "conflict") onSave();
    }
  };

  const status = edit.saving ? t(copy.saving) : dirty ? t(copy.unsaved) : edit.savedAt ? t(copy.saved) : t(copy.noChanges);
  const statusTone = edit.saving ? "text-fv-text-secondary" : dirty ? "text-fv-text-primary" : edit.savedAt ? "text-fv-success" : "text-fv-text-muted";

  return (
    <div role="region" aria-label={t(copy.editingLabel, { name: model.basename })} data-testid="file-preview-editor" className="fv-artifact-preview flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-fv-surface-base text-fv-text-primary">
      <PreviewToolbar label={t(copy.toolbar)}>
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <span aria-hidden="true" className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-fv-accent/15 bg-fv-accent/10 text-fv-accent">
            <PencilLine className="h-3.5 w-3.5" />
          </span>
          <span role="status" aria-live="polite" className={cn("min-w-0 truncate text-xs font-medium", statusTone)} data-testid="file-editor-status">
            {edit.saving ? <Loader2 className="me-1 inline h-3.5 w-3.5 motion-safe:animate-spin" aria-hidden="true" /> : null}
            {dirty && !edit.saving ? <span aria-hidden="true" className="me-1 inline-block h-2 w-2 rounded-full bg-fv-accent align-middle" /> : null}
            {!edit.saving && !dirty && edit.savedAt ? <Check className="me-1 inline h-3.5 w-3.5" aria-hidden="true" /> : null}
            {status}
          </span>
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <ViewerIconButton
            type="button"
            data-testid="file-editor-wrap"
            aria-label={t(wrap ? strings.viewer.disableWordWrap : strings.viewer.enableWordWrap)}
            title={t(wrap ? strings.viewer.disableWordWrap : strings.viewer.enableWordWrap)}
            aria-pressed={wrap}
            onClick={() => { setWrap(!wrap); }}
          >
            <WrapText />
          </ViewerIconButton>
          <ViewerButton type="button" variant="secondary" data-testid="file-editor-cancel" onClick={onCancel} disabled={edit.saving}>
            {t(copy.cancel)}
          </ViewerButton>
          <ViewerButton
            type="button"
            variant="primary"
            data-testid="file-editor-save"
            title={t(copy.saveAction)}
            aria-keyshortcuts="Control+S Meta+S"
            aria-busy={edit.saving || undefined}
            onClick={onSave}
            disabled={!dirty || edit.saving || edit.errorCode === "conflict"}
          >
            {edit.saving ? <Loader2 className="h-3.5 w-3.5 motion-safe:animate-spin" aria-hidden="true" /> : null}
            {t(edit.saving ? copy.saving : copy.save)}
          </ViewerButton>
        </div>
      </PreviewToolbar>

      {edit.error && (
        <div role="alert" id={errorId} data-testid="file-editor-error" className="flex shrink-0 flex-wrap items-start gap-2 border-b border-fv-error-detail/30 bg-fv-error-detail/10 px-3 py-2 text-xs text-fv-error-text">
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" />
          <div className="min-w-0 flex-1 space-y-1">
            {edit.errorCode === "conflict" && <p className="m-0 font-semibold">{t(copy.conflictTitle)}</p>}
            <p className="m-0 break-words leading-relaxed">{edit.error}</p>
          </div>
          {edit.errorCode === "conflict" && (
            <ViewerButton type="button" variant="secondary" data-testid="file-editor-reload" onClick={onReload} disabled={edit.saving}>
              {t(copy.reload)}
            </ViewerButton>
          )}
        </div>
      )}

      <div dir="ltr" className="relative flex min-h-0 flex-1 overflow-hidden focus-within:ring-2 focus-within:ring-inset focus-within:ring-fv-accent/60" style={{ "--fv-editor-font-size": `${fontSize}px` } as CSSProperties}>
        {!wrap && (
          <div ref={gutterRef} aria-hidden="true" data-testid="file-editor-gutter" className="shrink-0 overflow-hidden border-e border-fv-default bg-fv-surface-raised/40" style={{ width: `calc(${String(digits)}ch + 1.5rem)` }}>
            <pre className="fv-editor-gutter m-0 whitespace-pre px-3 py-3 text-end font-mono text-fv-text-faint select-none">{lineNumbers}</pre>
          </div>
        )}
        <div className="relative min-h-0 min-w-0 flex-1">
          <textarea
            ref={textareaRef}
            data-testid="file-editor-input"
            aria-label={t(copy.areaLabel, { name: model.basename })}
            aria-invalid={edit.error ? true : undefined}
            aria-describedby={edit.error ? errorId : undefined}
            spellCheck={false}
            autoCapitalize="off"
            autoCorrect="off"
            wrap={wrap ? "soft" : "off"}
            value={edit.content}
            onChange={(event) => { onContentChange(event.target.value); syncCursor(event.target); }}
            onSelect={(event) => { syncCursor(event.currentTarget); }}
            onClick={(event) => { syncCursor(event.currentTarget); }}
            onKeyUp={(event) => { syncCursor(event.currentTarget); }}
            onKeyDown={handleKeyDown}
            onScroll={(event) => { if (gutterRef.current) gutterRef.current.scrollTop = event.currentTarget.scrollTop; }}
            className="fv-editor-input block h-full w-full resize-none border-0 bg-transparent px-3 py-3 font-mono text-fv-text-primary caret-fv-accent outline-none selection:bg-fv-accent/30 [overflow-wrap:anywhere] focus-visible:outline-none"
          />
        </div>
      </div>

      <div className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-0.5 border-t border-fv-default bg-fv-surface-raised px-3 py-1 text-[11px] text-fv-text-muted">
        <span className="tabular-nums" data-testid="file-editor-cursor">{t(copy.lineColumn, { line: cursor.line, column: cursor.column })}</span>
        <span className="tabular-nums">{t(copy.lineCount, { count: lineCount })}</span>
        <span className="ms-auto tabular-nums">{t(copy.characterCount, { count: edit.content.length })}</span>
      </div>
    </div>
  );
}
