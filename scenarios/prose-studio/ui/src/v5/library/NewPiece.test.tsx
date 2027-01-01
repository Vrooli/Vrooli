import { i18n } from "../../i18n";
import { strings } from "../../consts/strings";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { open, requests } from "../../test-utils/library";
import { readDraft, sections, hydrateDraft, deskFile } from "./intake";

it("saves private intake, opens manual text verbatim, then clears the intake", async () => {
  const router = open("/new");
  const text = "   あ\n\nText & more  ";
  fireEvent.change(await screen.findByLabelText(/Start writing or paste/), {
    target: { value: text },
  });
  fireEvent.click(
    screen.getByRole("button", {
      name: i18n.t(strings.studioShelf.openmanuscript),
    }),
  );
  await waitFor(() => expect(router()).toBe("/pieces/second/write"));
  const edits = requests
    .filter((r) => r.init?.method && r.init.method !== "GET")
    .map((r) => r.init);
  expect(edits.map((x) => x?.method)).toEqual(["PUT", "POST", "PUT"]);
  expect(edits[1]?.body).toContain(JSON.stringify(text));
  expect(new Headers(edits[1]?.headers).get("idempotency-key")).toBeTruthy();
  expect(edits[2]?.body).toBe('{"draft":null}');
});

it("preserves preamble, punctuation, blank lines and repeated headings", () => {
  expect(sections("Intro\n# One\n  A.\n\n# One\nB", "Title")).toEqual([
    { title: "Title", text: "Intro\n" },
    { title: "One", text: "  A.\n\n" },
    { title: "One", text: "B" },
  ]);
});

it("splits level-two chapters under a single document title", () => {
  expect(
    sections(
      "# The Load Rating\n\n## 1. Biennial\n\nOne.\n\n## 2. Load Limits\n\nTwo.\n",
      "novel",
    ),
  ).toEqual([
    { title: "1. Biennial", text: "\nOne.\n\n" },
    { title: "2. Load Limits", text: "\nTwo.\n" },
  ]);
});

it("keeps fenced headings inside chapters and preserves real preamble", () => {
  const text =
    "# Field Guide\n\nA real note.\n\n```md\n# Fake title\n## Fake one\n```\n\n## Opening\n\nBefore.\n\n~~~\n## Fake two\n~~~\n\nAfter.\n\n## Closing\n\nEnd.\n";
  expect(sections(text, "fallback")).toEqual([
    {
      title: "fallback",
      text: "\nA real note.\n\n```md\n# Fake title\n## Fake one\n```\n\n",
    },
    {
      title: "Opening",
      text: "\nBefore.\n\n~~~\n## Fake two\n~~~\n\nAfter.\n\n",
    },
    { title: "Closing", text: "\nEnd.\n" },
  ]);
});

it("imports only public fields from a Desk file", () => {
  const copy = deskFile(
    JSON.stringify({
      projectId: "unchecked",
      body: "Content",
      title: "Example",
      source: "private",
      notes: "private",
    }),
  );
  expect(copy.text).toBe("Content");
  expect(copy).not.toHaveProperty("source");
  expect(copy).not.toHaveProperty("projectId");
  expect(() => deskFile('{"body":true}')).toThrow();
});

it("flushes a quick note before following the library link", async () => {
  const router = open("/new?mode=scratch");
  fireEvent.change(await screen.findByLabelText(/Write now/), {
    target: { value: "An unfinished line" },
  });
  fireEvent.click(screen.getByRole("link", { name: /Library/ }));
  await waitFor(() => expect(router()).toBe("/"));
  expect(requests.find((r) => r.init?.method === "PUT")?.init?.body).toContain(
    "An unfinished line",
  );
});

it("resumes partial drafts without accepting fields with the wrong type", () => {
  const defaults = {
    key: "safe",
    title: "",
    format: "Essay",
    text: "",
    brief: "",
    source: "",
    project: "",
    name: "",
    voice: "",
    situation: "",
    excluded: [],
    split: false,
    receipt: "",
  };
  expect(
    hydrateDraft(
      {
        title: "Partial",
        text: "Body",
        voice: 42,
        key: "bad\nkey",
        excluded: [1, "no"],
      },
      defaults,
    ),
  ).toEqual({ ...defaults, title: "Partial", text: "Body", excluded: [1] });
});

it("excludes deselected manuscript sections before creating a project", async () => {
  const router = open("/new");
  fireEvent.change(await screen.findByLabelText(/Start writing or paste/), {
    target: { value: "# Opening\nAn empty car.\n# Afterword\nPrivate notes" },
  });
  fireEvent.click(
    screen.getByText(i18n.t(strings.studioShelf.splitAtHeading1)),
  );
  fireEvent.click(screen.getByRole("checkbox", { name: /Afterword/ }));
  fireEvent.click(
    screen.getByRole("button", {
      name: i18n.t(strings.studioShelf.addonepiece),
    }),
  );
  await waitFor(() => expect(router()).toBe("/pieces/second/write"));
  const payload = requests.find((x) => x.init?.method === "POST")?.init?.body;
  expect(payload).toContain("An empty car.");
  expect(payload).not.toContain("Private notes");
});

it("labels splitting for general headings and splits chapters under a document title", async () => {
  const router = open("/new");
  fireEvent.change(await screen.findByLabelText(/Start writing or paste/), {
    target: {
      value:
        "# The Load Rating\n\n## 1. Biennial\n\nOne.\n\n## 2. Load Limits\n\nTwo.\n",
    },
  });
  fireEvent.click(
    screen.getByRole("checkbox", {
      name: i18n.t(strings.studioShelf.splitAtHeading1),
    }),
  );
  expect(
    screen.getByRole("checkbox", { name: "1. Biennial" }),
  ).toBeChecked();
  expect(
    screen.getByRole("checkbox", { name: "2. Load Limits" }),
  ).toBeChecked();
  fireEvent.click(screen.getByRole("checkbox", { name: "2. Load Limits" }));
  fireEvent.click(
    screen.getByRole("button", {
      name: i18n.t(strings.studioShelf.addonepiece),
    }),
  );
  await waitFor(() => expect(router()).toBe("/pieces/second/write"));
  const payload = requests.find((x) => x.init?.method === "POST")?.init?.body;
  expect(payload).toContain("1. Biennial");
  expect(payload).toContain("One.");
  expect(payload).not.toContain("Load Limits");
});

it("rejects wrong, empty and oversized uploads before sending data", async () => {
  const send = vi.fn();
  vi.stubGlobal("fetch", send);
  const text = (s: string) =>
    Object.assign(new File([], "notes.md"), {
      arrayBuffer: () => Promise.resolve(new TextEncoder().encode(s).buffer),
    });
  await expect(readDraft(text("中文\n"))).resolves.toMatchObject({
    title: "notes",
    text: "中文\n",
  });
  await expect(readDraft(text("# Chapter Book\n\n## One\nText.\n"))).resolves.toMatchObject({
    title: "Chapter Book",
    text: "# Chapter Book\n\n## One\nText.\n",
  });
  await expect(readDraft(text("a\0b"))).rejects.toThrow(/UTF-8/);
  await expect(readDraft(text(" "))).rejects.toThrow(/UTF-8/);
  await expect(readDraft(new File([], "payload.exe"))).rejects.toThrow(/Word/);
  const tooBig = new File([], "large.docx");
  Object.defineProperty(tooBig, "size", { value: 20 * 1024 * 1024 });
  await expect(readDraft(tooBig)).rejects.toThrow(/20 MB/);
  expect(send).not.toHaveBeenCalled();
});

it("identifies omitted document furniture and reports scans with no editable text", async () => {
  const send = vi
    .fn()
    .mockResolvedValueOnce(
      Response.json({ text: "The draft.", header: "Folio", footer: "p. 4" }),
    )
    .mockResolvedValueOnce(Response.json({ text: " " }));
  vi.stubGlobal("fetch", send);
  const doc = await readDraft(new File([], "Opening.docx"));
  expect(doc).toMatchObject({
    text: "The draft.",
    format: "Chapter",
    title: "Opening",
  });
  expect(doc.receipt).toContain("Folio");
  expect(doc.receipt).toContain("p. 4");
  await expect(readDraft(new File([], "scan.pdf"))).rejects.toThrow(/scan/);
});

it("reads a legacy .doc through the document service", async () => {
  const send = vi.fn().mockResolvedValue(Response.json({ text: "Legacy." }));
  vi.stubGlobal("fetch", send);
  await expect(readDraft(new File([], "Opening.doc"))).resolves.toMatchObject({
    text: "Legacy.",
    format: "Chapter",
    title: "Opening",
  });
  expect(send).toHaveBeenCalled();
});

it("sends an edited import to a selected project with private provenance", async () => {
  const router = open("/new?mode=import");
  const file = Object.assign(new File([], "Ferry.md"), {
    arrayBuffer: () =>
      Promise.resolve(new TextEncoder().encode("The pier.").buffer),
  });
  fireEvent.change(
    await screen.findByLabelText(i18n.t(strings.studioShelf.chooseADraft)),
    {
      target: { files: [file] },
    },
  );
  fireEvent.click(screen.getByText(i18n.t(strings.studioShelf.readfile)));
  expect(await screen.findByDisplayValue(/^The pier\.$/)).toBeVisible();
  fireEvent.change(screen.getByLabelText(i18n.t(strings.studioShelf.title)), {
    target: { value: "Wharf" },
  });
  fireEvent.change(
    screen.getByLabelText(i18n.t(strings.studioShelf.privatebrief)),
    {
      target: { value: "For the port authority" },
    },
  );
  fireEvent.change(
    screen.getByLabelText(i18n.t(strings.studioShelf.privateSource)),
    {
      target: { value: "Dock plan" },
    },
  );
  fireEvent.change(
    screen.getByRole("combobox", { name: i18n.t(strings.studioShelf.format) }),
    {
      target: { value: "Chapter" },
    },
  );
  fireEvent.change(
    screen.getByRole("combobox", { name: /Where does it belong/ }),
    { target: { value: "volume" } },
  );
  const add = screen.getByRole("button", {
    name: i18n.t(strings.studioShelf.importprivately),
  });
  await waitFor(() => expect(add).toBeEnabled());
  fireEvent.click(add);
  await waitFor(() => expect(router()).toBe("/pieces/second/write"));
  const patch = requests.find((r) => r.init?.method === "PATCH")?.init;
  expect(new Headers(patch?.headers).get("If-Match")).toBe('"3"');
  expect(patch?.body).toContain("Wharf");
  expect(patch?.body).toContain("Dock plan");
  expect(patch?.body).toContain("For the port authority");
  expect(requests.some((r) => r.init?.method === "POST")).toBe(false);
});

it("shows situation and voice together without a duplicate preview heading", async () => {
  open("/new");
  expect(
    await screen.findByRole("combobox", {
      name: i18n.t(strings.studioShelf.situation),
    }),
  ).toBeVisible();
  expect(
    screen.getByRole("combobox", { name: i18n.t(strings.studioShelf.voice) }),
  ).toBeVisible();
  expect(
    screen.queryByRole("heading", { name: /^Untitled$/ }),
  ).toBeNull();
});
it("keeps situation and voice with an empty planned chapter", async () => {
  const router = open("/new", (path) =>
    path.endsWith("/voices")
      ? Response.json([{ key: "Guide" }])
      : path.endsWith("/situations")
        ? Response.json([{ id: "field", title: "Field notes" }])
        : undefined,
  );
  fireEvent.change(
    await screen.findByLabelText(i18n.t(strings.studioShelf.title)),
    {
      target: { value: "Bridge" },
    },
  );
  fireEvent.change(
    screen.getByLabelText(i18n.t(strings.studioShelf.projectName)),
    {
      target: { value: "Footpaths" },
    },
  );
  fireEvent.change(
    screen.getByRole("combobox", {
      name: i18n.t(strings.studioShelf.situation),
    }),
    {
      target: { value: "field" },
    },
  );
  fireEvent.change(
    screen.getByRole("combobox", { name: i18n.t(strings.studioShelf.voice) }),
    {
      target: { value: "Guide" },
    },
  );
  fireEvent.click(
    screen.getByRole("button", {
      name: i18n.t(strings.studioShelf.planWithABrief),
    }),
  );
  await waitFor(() => expect(router()).toBe("/pieces/second/brief"));
  const body = requests.find((r) => r.init?.method === "POST")?.init?.body;
  expect(body).toContain("Footpaths");
  expect(body).toContain("Guide");
  expect(body).toContain("field");
});

it("retains unsaved text on save failure and retries the same draft", async () => {
  let rejected = true;
  open("/new?mode=scratch", (_, init) =>
    init?.method === "PUT" && rejected
      ? Response.json({ message: "Conflict" }, { status: 409 })
      : undefined,
  );
  const input = await screen.findByLabelText(/Write now/);
  fireEvent.change(input, { target: { value: "Before dawn." } });
  expect(
    window.dispatchEvent(new Event("beforeunload", { cancelable: true })),
  ).toBe(false);
  const retry = await screen.findByText(
    i18n.t(strings.studioShelf.retrySave),
    {},
    { timeout: 3000 },
  );
  expect(input).toHaveValue("Before dawn.");
  rejected = false;
  fireEvent.click(retry);
  await waitFor(() =>
    expect(
      screen.queryByText(i18n.t(strings.studioShelf.retrySave)),
    ).toBeNull(),
  );
  const drafts = requests
    .filter((r) => r.init?.method === "PUT")
    .map((r) => r.init?.body);
  expect(drafts).toHaveLength(2);
  expect(drafts[0]).toBe(drafts[1]);
});
