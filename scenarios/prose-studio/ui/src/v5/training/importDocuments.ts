import { uploadFile } from "../../api/client";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { epubText } from "./epub";
import { importCopy, type ImportCopy } from "./importCopy";
import { read as readRows, type Row } from "./rows";

export const MAX_DOCUMENT_BYTES = 20 * 1024 * 1024;
export const MAX_SELECTION_BYTES = 64_000_000;

export type Rights = "own" | "permission" | "unknown";
export type RightsDeclaration = {
  rights: Rights | "";
  authorId: string;
  evidence: string;
};
export type RowSource = {
  file: string;
  kind: string;
  line?: number;
};

export type Extracted = {
  rows: Row[];
  sources: RowSource[];
};

function isDocument(file: File) {
  return /\.(pdf|docx?|epub)$/i.test(file.name);
}

function isText(file: File) {
  return /\.(txt|md|markdown)$/i.test(file.name);
}

async function plainText(file: File, copy: ImportCopy): Promise<string> {
  let text: string;
  try {
    text = new TextDecoder("utf-8", { fatal: true }).decode(
      await file.arrayBuffer(),
    );
  } catch {
    throw new Error(i18n.t(strings.studioTraining.binary));
  }
  if (text.includes("\0")) {
    throw new Error(i18n.t(strings.studioTraining.binary));
  }
  if (!text.trim()) throw new Error(copy.documentEmpty);
  return text;
}

function responseText(result: unknown, copy: ImportCopy): string {
  if (!result || typeof result !== "object" || !("text" in result)) {
    throw new Error(copy.documentFailed);
  }
  const value: unknown = result.text;
  if (typeof value !== "string") throw new Error(copy.documentFailed);
  if (!value.trim()) throw new Error(copy.documentEmpty);
  if (value.includes("\0")) throw new Error(copy.documentFailed);
  return value;
}

async function documentServiceText(
  file: File,
  copy: ImportCopy,
): Promise<string> {
  if (file.size > MAX_DOCUMENT_BYTES) throw new Error(copy.fileTooLarge);
  const form = new FormData();
  form.append("file", file);
  const response = await uploadFile("/formats/import", form);
  if (!response.ok) {
    const detail = (await response.text()).slice(0, 300);
    throw new Error(detail || copy.documentFailed);
  }
  return responseText(await response.json(), copy);
}

async function documentText(file: File, copy: ImportCopy): Promise<string> {
  if (/\.epub$/i.test(file.name)) {
    if (file.size > MAX_DOCUMENT_BYTES) throw new Error(copy.fileTooLarge);
    return epubText(await file.arrayBuffer(), copy);
  }
  if (isDocument(file)) return documentServiceText(file, copy);
  if (isText(file)) return plainText(file, copy);
  throw new Error(copy.unsupported);
}

async function rowsForFile(
  file: File,
  copy: ImportCopy,
): Promise<Extracted> {
  if (/\.jsonl$/i.test(file.name)) {
    const rows = await readRows(file);
    return {
      rows,
      sources: rows.map((_, index) => ({
        file: file.name,
        kind: "jsonl",
        line: index + 1,
      })),
    };
  }
  const text = await documentText(file, copy);
  return {
    rows: [
      {
        title: file.name,
        text,
        sourceKind: "file",
        sourceId: file.name,
        use: "exclude",
      },
    ],
    sources: [{ file: file.name, kind: "file" }],
  };
}

export type ExtractProgress = (info: {
  file: string;
  index: number;
  total: number;
}) => void;

/** Bounded, local extraction. The server still previews and stores every row. */
export async function extractSelection(
  files: File[],
  progress?: ExtractProgress,
  copy: ImportCopy = importCopy(),
): Promise<Extracted> {
  const totalBytes = files.reduce((sum, file) => sum + file.size, 0);
  if (totalBytes > MAX_SELECTION_BYTES) {
    throw new Error(i18n.t(strings.studioTraining.splitImport));
  }
  const rows: Row[] = [];
  const sources: RowSource[] = [];
  for (const [index, file] of files.entries()) {
    progress?.({ file: file.name, index, total: files.length });
    const extracted = await rowsForFile(file, copy);
    rows.push(...extracted.rows);
    sources.push(...extracted.sources);
  }
  return { rows, sources };
}

export function rightsError(
  declaration: RightsDeclaration,
  copy: ImportCopy = importCopy(),
): string | undefined {
  if (!declaration.rights) return copy.chooseRightsError;
  if (
    declaration.rights !== "unknown" &&
    !declaration.authorId.trim()
  ) {
    return copy.authorError;
  }
  if (
    declaration.rights === "permission" &&
    !declaration.evidence.trim()
  ) {
    return copy.evidenceError;
  }
  return undefined;
}

/** Apply the reviewed declaration; imported rows never enter train or holdout. */
export function applyRights(
  rows: Row[],
  declaration: RightsDeclaration,
): Row[] {
  const author = declaration.authorId.trim();
  return rows.map((row) => {
    const next: Row = {
      ...row,
      rights: declaration.rights,
      evidence:
        declaration.rights === "permission"
          ? declaration.evidence.trim()
          : "",
      use: "exclude",
      localInference: false,
    };
    if (author) next.authorId = author;
    return next;
  });
}
