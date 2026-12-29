import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { base, open, press, run, t } from "../../test-utils/training";
import { makeEpub } from "./epubTest";
import { importCopy } from "./importCopy";

const imports = base + "/imports";
const batch = imports + "/part";
const copy = importCopy("en");
const encoder = new TextEncoder();

function file(name: string, data: string | ArrayBuffer) {
  const bytes = typeof data === "string" ? encoder.encode(data) : data;
  return Object.assign(new File([bytes], name), {
    arrayBuffer: () => Promise.resolve(bytes),
  });
}

function urlOf(input: unknown): string {
  if (typeof input === "string") return input;
  if (input instanceof URL) return input.href;
  if (input instanceof Request) return input.url;
  return "";
}

function fetchCalls(): string[] {
  return vi.mocked(fetch).mock.calls.map(([input]) => urlOf(input));
}

function corporaGets(): number {
  return fetchCalls().filter(
    (url) => url.includes("/models/corpora/private-id") && !url.includes("/imports"),
  ).length;
}

async function flush() {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 25));
  });
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
}

async function ready() {
  await screen.findByLabelText(t.chooseFiles);
  await waitFor(() => {
    const calls = fetchCalls();
    expect(calls.some((url) => url.includes("/studio/projects"))).toBe(true);
    expect(corporaGets()).toBeGreaterThan(0);
  });
  await flush();
}

async function choose(files: File[]) {
  await ready();
  fireEvent.change(screen.getByLabelText(t.chooseFiles), {
    target: { files },
  });
}

function chooseRights(rights: string, author = "", evidence = "") {
  fireEvent.change(screen.getByLabelText(copy.rightsLabel), {
    target: { value: rights },
  });
  if (author) {
    fireEvent.change(screen.getByLabelText(copy.authorLabel), {
      target: { value: author },
    });
  }
  if (evidence) {
    fireEvent.change(screen.getByLabelText(copy.evidenceLabel), {
      target: { value: evidence },
    });
  }
}

async function settled(beforeRefetch: number) {
  await waitFor(() => {
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(corporaGets()).toBeGreaterThan(beforeRefetch);
  });
  await flush();
}

function chunkRows(): Record<string, unknown>[] {
  const call = run.mock.calls.find(([key]) => String(key).includes("/chunks/"));
  const body = call?.[1] as { rows?: Record<string, unknown>[] } | undefined;
  return body?.rows ?? [];
}

afterEach(() => {
  vi.restoreAllMocks();
});

it("imports DOCX, PDF, EPUB and Markdown through the right boundaries", async () => {
  const service = [
    "Docx one.\n\nDocx two.",
    "PDF one.\n\nPDF two.",
  ];
  let calls = 0;
  const epub = file(
    "book.epub",
    await makeEpub(["Epub one.", "Epub two."], { deflate: true }),
  );
  open("/private-id/add", {
    [imports]: { id: "part" },
    [batch + "/preview"]: {
      id: "part",
      digest: "reviewed",
      issues: [],
      accepted: 4,
      total: 4,
    },
    "/api/v1/formats/import": () => ({ text: service[calls++] ?? "" }),
  });
  await choose([
    file("letter.docx", "synthetic-docx"),
    file("scan.pdf", "synthetic-pdf"),
    epub,
    file("notes.md", "Md one.\n\nMd two."),
  ]);
  chooseRights("own", "Writer");
  const beforeRefetch = corporaGets();
  await press(t.previewImport);
  await screen.findByText(/samples new or changed/);
  await settled(beforeRefetch);
  expect(chunkRows().map((row) => row.text)).toEqual([
    "Docx one.\n\nDocx two.",
    "PDF one.\n\nPDF two.",
    "Epub one.\n\nEpub two.",
    "Md one.\n\nMd two.",
  ]);
  for (const row of chunkRows()) {
    expect(row).toMatchObject({
      rights: "own",
      authorId: "Writer",
      use: "exclude",
      localInference: false,
      evidence: "",
    });
  }
  const fetchMock = vi.mocked(fetch);
  const uploads = fetchMock.mock.calls.filter(([input]) =>
    urlOf(input).includes("/formats/import"),
  );
  expect(uploads).toHaveLength(2);
  const names = uploads.map(([, init]) =>
    ((init as RequestInit).body as FormData).get("file"),
  );
  expect(names.map((entry) => (entry as File | null)?.name)).toEqual([
    "letter.docx",
    "scan.pdf",
  ]);
});

it("requires explicit rights and permission evidence before staging", async () => {
  open("/private-id/add", {
    [imports]: { id: "part" },
    [batch + "/preview"]: {
      id: "part",
      digest: "reviewed",
      issues: [],
      accepted: 1,
      total: 1,
    },
  });
  await choose([file("notes.md", "A paragraph.")]);
  await press(t.previewImport);
  await screen.findByText(copy.chooseRightsError);
  expect(run.mock.calls.some(([key]) => String(key).includes("/chunks/"))).toBe(
    false,
  );
  chooseRights("permission", "Writer");
  await press(t.previewImport);
  await screen.findByText(copy.evidenceError);
  expect(run.mock.calls.some(([key]) => String(key).includes("/chunks/"))).toBe(
    false,
  );
  chooseRights("permission", "", "Signed permission");
  const beforeRefetch = corporaGets();
  await press(t.previewImport);
  await screen.findByText(/samples new or changed/);
  await settled(beforeRefetch);
  expect(chunkRows()[0]).toMatchObject({
    rights: "permission",
    authorId: "Writer",
    evidence: "Signed permission",
    use: "exclude",
    localInference: false,
  });
});

it("shows row-addressable issues with source and both duplicate excerpts", async () => {
  const shared =
    "A shared passage that is long enough to appear in private review.";
  const issueMessage = "repeated source ID";
  open("/private-id/add", {
    [imports]: { id: "part" },
    [batch + "/preview"]: {
      id: "part",
      digest: "reviewed",
      issues: ["Row 2: " + issueMessage],
      accepted: 1,
      total: 2,
    },
  });
  await choose([file("a.md", shared), file("b.md", shared)]);
  chooseRights("unknown");
  const beforeRefetch = corporaGets();
  await press(t.previewImport);
  await screen.findByText(/samples new or changed/);
  await settled(beforeRefetch);
  expect(await screen.findByText(issueMessage)).toBeVisible();
  expect(screen.getByText(copy.duplicateText)).toBeVisible();
  expect(screen.getByText(copy.sharedPassage)).toBeVisible();
  expect(screen.getAllByText(new RegExp("b.md")).length).toBeGreaterThan(0);
  expect(screen.getAllByText(shared).length).toBeGreaterThan(0);
  await press(/Skip invalid rows/);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      batch + "/commit",
      { digest: "reviewed", skipInvalid: true },
      expect.objectContaining({ "If-Match": "4" }),
    ),
  );
});
