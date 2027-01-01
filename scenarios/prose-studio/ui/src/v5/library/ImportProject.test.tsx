import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { expect, it } from "vitest";
import { i18n, setLocale } from "../../i18n";
import { strings } from "../../consts/strings";
import { open, requests } from "../../test-utils/library";
import {
  maxProjectFileBytes,
  parseProjectFile,
  serializeProjectFile,
  type ProjectFile,
} from "./projectFile";

function encoded(s: string) {
  return new TextEncoder().encode(s).buffer;
}

function studioFile(name: string, text: string) {
  return Object.assign(new File([], name), {
    arrayBuffer: () => Promise.resolve(encoded(text)),
  });
}

const sample: ProjectFile = {
  schema: "prose-studio/project-v1",
  title: "Harbour Notes",
  format: "Chapter",
  artwork: "book:1:2",
  pieces: [
    {
      title: "Quay",
      format: "Chapter",
      text: "  Line one.\r\n\r\nLine two — 中文.  ",
      brief: "Keep the tide in view.",
      source: "Dock log, p. 4",
    },
    {
      title: "Ferry",
      format: "Essay",
      text: "Last paragraph.\n\n",
    },
  ],
};

it("parses and serializes the portable project contract verbatim", () => {
  const raw = JSON.stringify(sample);
  const parsed = parseProjectFile(raw);
  expect(parsed).toEqual(sample);
  expect(parsed.pieces[0]?.text).toBe("  Line one.\r\n\r\nLine two — 中文.  ");
  expect(serializeProjectFile(parsed)).toBe(raw);
  expect(Object.keys(parseProjectFile(serializeProjectFile(parsed)))).toEqual([
    "schema",
    "title",
    "format",
    "artwork",
    "pieces",
  ]);
});

it("rejects malformed, extended and mistyped project files with localized errors", () => {
  const invalid = i18n.t(strings.studioShelf.projectFileInvalid);
  const cases = [
    "not json",
    "[]",
    JSON.stringify({ ...sample, schema: "prose-studio/project-v2" }),
    JSON.stringify({ ...sample, extra: true }),
    JSON.stringify({
      ...sample,
      pieces: [{ ...sample.pieces[0], runId: "hidden", reviewed: true }],
    }),
    JSON.stringify({ ...sample, pieces: [] }),
    JSON.stringify({ ...sample, title: "  " }),
    JSON.stringify({
      ...sample,
      pieces: [{ ...sample.pieces[0], text: 42 }],
    }),
  ];
  for (const raw of cases) {
    expect(() => parseProjectFile(raw)).toThrow(invalid);
  }
  expect(() =>
    serializeProjectFile({ ...sample, extra: true } as ProjectFile),
  ).toThrow(invalid);
  expect(() =>
    parseProjectFile(
      JSON.stringify({
        ...sample,
        pieces: [{ ...sample.pieces[0], brief: null }],
      }),
    ),
  ).toThrow(invalid);
});

it("enforces the byte bound and keeps parse failures translated", async () => {
  const oversized = " ".repeat(maxProjectFileBytes + 1);
  expect(() => parseProjectFile(oversized)).toThrow(
    i18n.t(strings.studioShelf.projectFileTooLarge),
  );
  expect(() =>
    serializeProjectFile({
      ...sample,
      pieces: [{ ...sample.pieces[0]!, text: oversized }],
    }),
  ).toThrow(i18n.t(strings.studioShelf.projectFileTooLarge));
  await setLocale("ja");
  expect(() => parseProjectFile("{}")).toThrow(
    i18n.t(strings.studioShelf.projectFileInvalid),
  );
  expect(i18n.t(strings.studioShelf.projectFileInvalid)).not.toBe(
    "Choose a valid Studio project file.",
  );
});

it("keeps the export copy available in the catalog", async () => {
  await setLocale("en");
  expect(i18n.t(strings.studioShelf.projectFileDownload)).toBe(
    "Download Studio project",
  );
  expect(i18n.t(strings.studioShelf.projectFileDetails)).toBe(
    "Includes active drafts, briefs and private source notes. Excludes edits in progress, comments and history.",
  );
  expect(i18n.t(strings.studioShelf.projectFileExportError)).toBe(
    "Couldn’t export. Reload the project and try again.",
  );
});

it("previews pieces, reveals brief and source on demand and creates a new project", async () => {
  const router = open("/new?mode=import");
  const file = studioFile("harbour.prose.json", JSON.stringify(sample));
  fireEvent.change(
    await screen.findByLabelText(i18n.t(strings.studioShelf.projectFileChooseFile)),
    { target: { files: [file] } },
  );
  expect(await screen.findByText(/Harbour Notes/)).toBeVisible();
  expect(screen.getByText(/Pieces: 2/)).toBeVisible();
  const quay = screen.getByText(/^Quay$/).closest("li");
  expect(quay).not.toBeNull();
  const piece = within(quay as HTMLElement);
  const brief = piece.getByText(i18n.t(strings.studioShelf.projectFileBrief));
  const source = piece.getByText(i18n.t(strings.studioShelf.projectFileSource));
  expect(piece.queryByText(/Keep the tide in view/)).not.toBeVisible();
  fireEvent.click(brief);
  expect(piece.getByText(/Keep the tide in view/)).toBeVisible();
  fireEvent.click(source);
  expect(piece.getByText(/Dock log, p\. 4/)).toBeVisible();
  expect(
    screen.queryByRole("button", {
      name: i18n.t(strings.studioShelf.projectFileCreate),
    }),
  ).toBeVisible();
  expect(requests.some((r) => r.init?.method === "PUT")).toBe(false);
  fireEvent.click(
    screen.getByRole("button", {
      name: i18n.t(strings.studioShelf.projectFileCreate),
    }),
  );
  const link = await screen.findByRole("link", {
    name: i18n.t(strings.studioShelf.projectFileOpen),
  });
  expect(link).toHaveAttribute("href", "/projects/volume");
  await waitFor(() => expect(router()).toBe("/new?mode=import"));
  const post = requests.find((r) => r.init?.method === "POST");
  expect(post).toBeDefined();
  const rawBody = post?.init?.body;
  if (typeof rawBody !== "string") throw new Error("missing request body");
  const body = JSON.parse(rawBody) as Record<string, unknown>;
  expect(body).not.toHaveProperty("schema");
  expect(body).toMatchObject({
    title: "Harbour Notes",
    format: "Chapter",
    artwork: "book:1:2",
  });
  expect(body.pieces).toEqual(sample.pieces);
  expect(new Headers(post?.init?.headers).get("idempotency-key")).toBeTruthy();
  expect(requests.some((r) => r.url.pathname.endsWith("/intake") && r.init?.method === "PUT")).toBe(false);
});

it("reuses the same idempotency key when retrying a failed create", async () => {
  let posts = 0;
  open("/new?mode=import", (path, init) => {
    if (path.endsWith("/projects") && init?.method === "POST" && ++posts === 1) {
      return Response.json({ message: "Unavailable" }, { status: 500 });
    }
    return undefined;
  });
  fireEvent.change(
    await screen.findByLabelText(i18n.t(strings.studioShelf.projectFileChooseFile)),
    {
      target: {
        files: [studioFile("harbour.prose.json", JSON.stringify(sample))],
      },
    },
  );
  const create = await screen.findByRole("button", {
    name: i18n.t(strings.studioShelf.projectFileCreate),
  });
  fireEvent.click(create);
  expect(
    await screen.findByText(i18n.t(strings.studioShelf.projectFileCreateError)),
  ).toBeVisible();
  fireEvent.click(
    screen.getByRole("button", {
      name: i18n.t(strings.studioShelf.projectFileCreate),
    }),
  );
  await screen.findByRole("link", {
    name: i18n.t(strings.studioShelf.projectFileOpen),
  });
  const sent = requests.filter((r) => r.init?.method === "POST");
  expect(sent).toHaveLength(2);
  expect(sent[0]?.init?.body).toBe(sent[1]?.init?.body);
  expect(new Headers(sent[0]?.init?.headers).get("idempotency-key")).toBe(
    new Headers(sent[1]?.init?.headers).get("idempotency-key"),
  );
});

it("rejects oversized or invalid files before creating and renders text safely", async () => {
  open("/new?mode=import");
  const input = await screen.findByLabelText(
    i18n.t(strings.studioShelf.projectFileChooseFile),
  );
  const big = studioFile("big.prose.json", "{}");
  Object.defineProperty(big, "size", { value: maxProjectFileBytes + 1 });
  fireEvent.change(input, { target: { files: [big] } });
  expect(
    await screen.findByText(i18n.t(strings.studioShelf.projectFileTooLarge)),
  ).toBeVisible();
  fireEvent.change(input, {
    target: { files: [studioFile("broken.prose.json", "{bad")] },
  });
  expect(
    await screen.findByText(i18n.t(strings.studioShelf.projectFileInvalid)),
  ).toBeVisible();
  const unsafe = {
    ...sample,
    title: "<img src=x onerror=alert(1)>",
    pieces: [
      {
        title: "<script>window.pwned=1</script>",
        format: "Essay",
        text: "<b>plain</b> text",
        brief: "<img src=x>",
      },
    ],
  };
  fireEvent.change(input, {
    target: { files: [studioFile("unsafe.prose.json", JSON.stringify(unsafe))] },
  });
  expect(
    await screen.findByText(/<script>window\.pwned=1<\/script>/),
  ).toBeVisible();
  const list = document.querySelector(".project-file-pieces");
  expect(list?.querySelector("img, script, b")).toBeNull();
  expect(requests.some((r) => r.init?.method === "POST")).toBe(false);
});
