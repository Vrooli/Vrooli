/**
 * Host-owned storage for viewer view options.
 *
 * The viewer ships sane defaults, but an option a person changes (folder sort,
 * hidden files, HTML viewport, PDF zoom, …) should survive the next open. The
 * package cannot assume a storage engine: Web Console persists to localStorage,
 * another host may persist to its own settings service, and a host with no
 * storage at all gets a per-page in-memory fallback.
 *
 * Values are strings so a host never has to understand the viewer's types; the
 * viewer serializes with JSON and validates what it reads back.
 */
export interface FileViewerViewPreferences {
  read(key: string): string | null;
  write(key: string, value: string): void;
}

// A host with no persistence still gets a useful fallback: options hold for
// this page. Each provider creates its own store, so two independent viewers
// (or two tests) cannot leak a choice into one another.
export function createMemoryViewPreferences(): FileViewerViewPreferences {
  const values = new Map<string, string>();
  return {
    read: (key) => values.get(key) ?? null,
    write: (key, value) => {
      values.set(key, value);
    },
  };
}

export const memoryViewPreferences: FileViewerViewPreferences = createMemoryViewPreferences();

export const VIEW_PREFERENCE_KEYS = {
  directorySort: "directory.sort",
  directoryShowHidden: "directory.showHidden",
  archiveSort: "archive.sort",
  archiveShowHidden: "archive.showHidden",
  codeWrap: "code.wrap",
  codeFontSize: "code.fontSize",
  csvView: "csv.view",
  htmlViewport: "html.viewport",
  htmlZoom: "html.zoom",
  diffLayout: "diff.layout",
  diffWrap: "diff.wrap",
  structuredSource: "structured.source",
  pdfZoom: "pdf.zoom",
  spreadsheetHeader: "spreadsheet.header",
  spreadsheetView: "spreadsheet.view",
  fontMode: "font.mode",
  fontSampleSize: "font.size",
  fontSpacing: "font.spacing",
  fontLineHeight: "font.lineHeight",
  imageBackground: "image.background",
  modelView: "model.view",
} as const;

/** Read a persisted value and discard anything a newer build cannot use. */
export function readViewPreference<T>(
  preferences: FileViewerViewPreferences | undefined,
  key: string,
  fallback: T,
  isValid?: (value: unknown) => value is T,
): T {
  if (!preferences) return fallback;
  let raw: string | null;
  try {
    raw = preferences.read(key);
  } catch {
    return fallback;
  }
  if (raw === null) return fallback;
  try {
    const parsed: unknown = JSON.parse(raw);
    return !isValid || isValid(parsed) ? (parsed as T) : fallback;
  } catch {
    // A hand-edited or older value must not break the viewer.
    return fallback;
  }
}

/** Persist one value; a storage failure (quota, private mode) is non-fatal. */
export function writeViewPreference(
  preferences: FileViewerViewPreferences | undefined,
  key: string,
  value: unknown,
): void {
  if (!preferences) return;
  try {
    preferences.write(key, JSON.stringify(value));
  } catch {
    /* the option still applies for this session */
  }
}
