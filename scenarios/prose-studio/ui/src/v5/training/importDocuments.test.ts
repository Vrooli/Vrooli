import { setLocale } from "../../i18n";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { makeEpub } from "./epubTest";
import {
  applyRights,
  extractSelection,
  MAX_DOCUMENT_BYTES,
  rightsError,
  type RightsDeclaration,
} from "./importDocuments";
import { importCopy } from "./importCopy";

const copy = importCopy("en");

beforeEach(async () => {
  await setLocale("en");
});
const encoder = new TextEncoder();

function file(name: string, data: string | ArrayBuffer) {
  const bytes = typeof data === "string" ? encoder.encode(data) : data;
  const blob = new File([bytes], name);
  return Object.assign(blob, {
    arrayBuffer: () => Promise.resolve(bytes instanceof Uint8Array ? bytes.slice().buffer : bytes),
  });
}

const emptyDeclaration: RightsDeclaration = {
  rights: "",
  authorId: "",
  evidence: "",
};

afterEach(() => {
  vi.unstubAllGlobals();
});

it("reads DOCX and PDF through formats/import and keeps paragraph boundaries", async () => {
  const fetchMock = vi
    .fn()
    .mockResolvedValueOnce(Response.json({ text: "Docx one.\n\nDocx two." }))
    .mockResolvedValueOnce(Response.json({ text: "PDF one.\n\nPDF two." }));
  vi.stubGlobal("fetch", fetchMock);
  const docx = file("letter.docx", "synthetic-docx");
  const pdf = file("scan.pdf", "synthetic-pdf");
  const extracted = await extractSelection([docx, pdf], undefined, copy);
  expect(extracted.rows).toMatchObject([
    {
      sourceKind: "file",
      sourceId: "letter.docx",
      title: "letter.docx",
      text: "Docx one.\n\nDocx two.",
      use: "exclude",
    },
    {
      sourceKind: "file",
      sourceId: "scan.pdf",
      title: "scan.pdf",
      text: "PDF one.\n\nPDF two.",
      use: "exclude",
    },
  ]);
  expect(fetchMock).toHaveBeenCalledTimes(2);
  for (const call of fetchMock.mock.calls) {
    expect(String(call[0])).toContain("/formats/import");
    const init = call[1] as RequestInit;
    expect(init.method).toBe("POST");
    const form = init.body as FormData;
    expect(form.get("file")).toBeInstanceOf(File);
  }
  expect((fetchMock.mock.calls[0]?.[1] as RequestInit).body).toBeInstanceOf(
    FormData,
  );
});

it("reads Markdown locally with paragraphs intact", async () => {
  const fetchMock = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
  const markdown = "Opening paragraph.\n\nSecond paragraph.\n";
  const extracted = await extractSelection(
    [file("essay.md", markdown)],
    undefined,
    copy,
  );
  expect(fetchMock).not.toHaveBeenCalled();
  expect(extracted.rows[0]).toMatchObject({
    sourceId: "essay.md",
    text: markdown,
  });
});

it("reads EPUB locally in spine order", async () => {
  const fetchMock = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
  const epub = file(
    "book.epub",
    await makeEpub(["Book one.", "Book two."], { deflate: true }),
  );
  const extracted = await extractSelection([epub], undefined, copy);
  expect(fetchMock).not.toHaveBeenCalled();
  expect(extracted.rows[0]?.text).toBe("Book one.\n\nBook two.");
});

it("clears imported grants and requires an explicit truthful declaration", () => {
  expect(rightsError(emptyDeclaration, copy)).toBe(copy.chooseRightsError);
  expect(
    rightsError({ rights: "own", authorId: "", evidence: "" }, copy),
  ).toBe(copy.authorError);
  expect(
    rightsError(
      { rights: "permission", authorId: "Writer", evidence: "" },
      copy,
    ),
  ).toBe(copy.evidenceError);
  expect(
    rightsError({ rights: "unknown", authorId: "", evidence: "" }, copy),
  ).toBeUndefined();
  const rows = [
    {
      sourceKind: "file",
      sourceId: "a.md",
      text: "Text",
      rights: "own",
      use: "train",
      localInference: true,
      evidence: "old",
      authorId: "old",
    },
  ];
  expect(
    applyRights(rows, { rights: "unknown", authorId: "", evidence: "" }),
  ).toEqual([
    {
      sourceKind: "file",
      sourceId: "a.md",
      text: "Text",
      rights: "unknown",
      use: "exclude",
      localInference: false,
      evidence: "",
      authorId: "old",
    },
  ]);
  expect(
    applyRights(rows, {
      rights: "permission",
      authorId: "Writer",
      evidence: "Signed release",
    })[0],
  ).toMatchObject({
    rights: "permission",
    authorId: "Writer",
    evidence: "Signed release",
    use: "exclude",
    localInference: false,
  });
});

it("rejects unsupported types, bad sources and oversized files without faking success", async () => {
  await expect(
    extractSelection([file("notes.rtf", "{\\rtf1}")], undefined, copy),
  ).rejects.toThrow(copy.unsupported);
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue(new Response("unsupported", { status: 422 })),
  );
  await expect(
    extractSelection([file("bad.pdf", "x")], undefined, copy),
  ).rejects.toThrow("unsupported");
  const big = file("big.docx", "x");
  Object.defineProperty(big, "size", { value: MAX_DOCUMENT_BYTES + 1 });
  await expect(extractSelection([big], undefined, copy)).rejects.toThrow(
    copy.fileTooLarge,
  );
  const hugeSelection = file("huge.md", "x");
  Object.defineProperty(hugeSelection, "size", { value: 64_000_001 });
  await expect(extractSelection([hugeSelection], undefined, copy)).rejects.toThrow(
    /64 MB/,
  );
});
