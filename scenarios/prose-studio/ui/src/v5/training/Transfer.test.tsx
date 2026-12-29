import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { base, open, press, run, sample, t } from "../../test-utils/training";
import { importCopy } from "./importCopy";
import { read } from "./rows";

const imports = base + "/imports";
const batch = imports + "/part";
const field = () => screen.findByLabelText(t.chooseFiles);
function file(name: string, text: string) {
  const bytes = new TextEncoder().encode(text);
  return Object.assign(new File([bytes], name), {
    arrayBuffer: () => Promise.resolve(bytes.buffer),
  });
}
const row = {
  sourceKind: "file",
  sourceId: "chapter",
  text: "The crossing",
  rights: "own",
  evidence: "formerly allowed",
  use: "train",
  localInference: true,
};
it.each([
  ["notes.md", "binary\0data", t.binary],
  ["notes.pdf", "unsupported", t.chooseText],
  ["notes.jsonl", JSON.stringify(row) + "\n{", t.invalidJSON + "2"],
  ["notes.jsonl", "null", t.missingFields],
  ["notes.jsonl", '{"text":"Missing source"}', t.missingFields],
  ["notes.jsonl", JSON.stringify({ ...row, sourceId: "" }), t.missingFields],
])("rejects invalid %s input (%s)", async (name, text, message) => {
  await expect(read(file(name, text))).rejects.toThrow(message);
});

it.each([false, true])(
  "splits UTF-8 chunks, strips imported grants and commits the reviewed digest, issues=%s",
  async (skipInvalid) => {
    const issues = skipInvalid ? ["Repeated source"] : [];
    open("/private-id/add", {
      [imports]: { id: "part" },
      [batch + "/preview"]: {
        id: "part",
        digest: "reviewed",
        issues,
        total: 3,
        accepted: skipInvalid ? 2 : 3,
      },
    });
    const large = "潮".repeat(170000);
    const files = [
      file("a.md", large),
      file("b.txt", large),
      file("c.jsonl", JSON.stringify(row) + "\r\n"),
    ];
    fireEvent.change(await field(), { target: { files } });
    fireEvent.change(
      screen.getByLabelText(importCopy().rightsLabel),
      { target: { value: "unknown" } },
    );
    await press(t.previewImport);
    await screen.findByText(/samples new or changed/);
    expect(run.mock.calls.map(([key]) => key)).toEqual([
      imports,
      batch + "/chunks/0",
      batch + "/chunks/1",
      batch + "/preview",
    ]);
    expect(run.mock.calls[2]?.[1].rows[1]).toEqual({
      ...row,
      title: "chapter",
      rights: "unknown",
      evidence: "",
      use: "exclude",
      localInference: false,
    });
    if (issues[0]) expect(screen.getByText(issues[0])).toBeVisible();
    await press(skipInvalid ? /Skip invalid rows/ : /Import 3/);
    await waitFor(() =>
      expect(run).toHaveBeenCalledWith(
        batch + "/commit",
        { digest: "reviewed", skipInvalid },
        expect.objectContaining({ "If-Match": "4" }),
      ),
    );
  },
);

it("rejects oversized selections before upload and oversized lines before chunking", async () => {
  open("/private-id/add", { [imports]: { id: "part" } });
  fireEvent.change(await field(), { target: { files: [{ size: 64000001 }] } });
  await press(t.previewImport);
  await screen.findByText(t.splitImport);
  expect(run).not.toHaveBeenCalled();
  fireEvent.change(await field(), {
    target: { files: [file("long.md", "潮".repeat(320000))] },
  });
  await press(t.previewImport);
  await screen.findByText(t.splitLong);
  expect(run.mock.calls.map(([key]) => key)).toEqual([imports]);
});

afterEach(() => {
  vi.restoreAllMocks();
});
function captureDownload() {
  const capture = vi.fn((_blob: Blob) => "blob:download");
  const release = vi.fn();
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL = capture;
      static revokeObjectURL = release;
    },
  );
  const files: string[] = [];
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (
    this: HTMLAnchorElement,
  ) {
    files.push(this.download);
  });
  return { capture, release, files };
}
function content(blob: Blob) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () =>
      typeof reader.result === "string"
        ? resolve(reader.result)
        : reject(new Error("Expected JSONL text"));
    reader.onerror = () =>
      reject(reader.error ?? new Error("Download unreadable"));
    reader.readAsText(blob);
  });
}
it("exports paged metadata by default and opts into text only once without exporting grants", async () => {
  const { capture, release, files } = captureDownload();
  const pages = vi.fn((q: URLSearchParams) => ({
    items: [
      {
        ...sample,
        sourceId: q.get("offset"),
        evidence: "Private agreement",
        localInference: true,
        revision: 3,
      },
    ],
    total: 2,
    revision: 4,
  }));
  open("/private-id/details", { [base + "/export"]: pages });
  fireEvent.click(await screen.findByText(t.exportSamples));
  await press(t.metadata);
  await waitFor(() => expect(files).toHaveLength(1));
  const checkbox = screen.getByRole("checkbox");
  fireEvent.click(checkbox);
  await press(t.privateText);
  await waitFor(() => expect(checkbox).not.toBeChecked());
  expect(files).toEqual([
    "writing-private-id-metadata.jsonl",
    "writing-private-id-private.jsonl",
  ]);
  expect(pages.mock.calls.map(([q]) => q.get("text"))).toEqual([
    "false",
    "false",
    "true",
    "true",
  ]);
  for (const [i, [blob]] of capture.mock.calls.entries()) {
    const rows = (await content(blob))
      .trim()
      .split("\n")
      .map((s) => JSON.parse(s));
    expect(rows).toEqual(
      ["0", "1"].map((sourceId) => ({
        sourceId,
        sourceKind: sample.sourceKind,
        title: sample.title,
        ...(i === 0 ? { use: "exclude", revision: 3 } : { text: sample.text }),
      })),
    );
  }
  await waitFor(() => expect(release).toHaveBeenCalledTimes(2), {
    timeout: 2000,
  });
});
it.each([
  [5, t.changedExport],
  [4, t.earlyExport],
] as const)(
  "discards partial downloads after a paging error, revision=%s",
  async (revision, error) => {
    const { capture } = captureDownload();
    open("/private-id/details", {
      [base + "/export"]: (q: URLSearchParams) => ({
        revision,
        items: q.get("offset") === "0" ? [sample] : [],
        total: 2,
      }),
    });
    fireEvent.click(await screen.findByText(t.exportSamples));
    await press(t.metadata);
    await screen.findByText(error);
    expect(capture).not.toHaveBeenCalled();
  },
);
