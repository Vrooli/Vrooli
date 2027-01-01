import { renderWithProviders } from "../test-utils";
import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { Agent, Inbox, Suggest, ageOf } from "./inbox";
import { request } from "./request";
vi.mock("./request", () => ({ request: vi.fn() }));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.resetAllMocks();
});

const p = {
  id: 1,
  a: 0,
  st: "Published",
  name: "Opening",
  copy: "Open today",
  receipt: "https://x.com/shop/status/3",
};
const m = {
  id: 2,
  from: 1,
  n: "Alex",
  q: "What does it cost?",
  sourceURL: "https://x.com/reader/status/5",
  draft: "Keep this",
};
const s = {
  posts: [p],
  accounts: [{ p: "X", h: "@shop", mode: "Ready" }],
  msgs: [m],
  checks: [],
};
const props = () => ({
  s,
  initialTask: "Check replies and stats",
  prefs: { apps: { "Device Control": true, "Agent Manager": true } },
  patch: vi.fn(),
  done: vi.fn(),
  open: vi.fn(),
  back: vi.fn(),
});
const click = (name) => fireEvent.click(screen.getByRole("button", { name }));
const fill = (label, value) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });

it("imports a public reply once and keeps the original draft", () => {
  const args = props();
  renderWithProviders(<Agent {...args} />);
  fill("Public name", "Mo");
  fill("Comment", "Is it here?");
  fill("Comment link", m.sourceURL);
  click("Import reply");
  expect(screen.getByRole("alert").textContent).toMatch(/Already recorded/);
  expect(args.patch).not.toHaveBeenCalled();
  fill("Comment link", "https://x.com/mo/status/6");
  click("Import reply");
  expect(args.patch.mock.calls[0][0].msgs).toEqual([
    expect.objectContaining({ from: 1, q: "Is it here?", n: "Mo" }),
    m,
  ]);
  expect(request).not.toHaveBeenCalled();
});

it("previews before import and preserves zero views", async () => {
  const args = props();
  request.mockResolvedValueOnce({
    comments: [{ url: m.sourceURL, name: m.n, text: m.q }],
    views: 0,
  });
  renderWithProviders(<Agent {...args} />);
  click("Device Control");
  fill("Execution ID", "run-id");
  click("Preview reading");
  await screen.findByText("0 views");
  expect(request).toHaveBeenCalledWith(
    "/assistance/reading",
    expect.objectContaining({
      body: JSON.stringify({ id: "run-id", receipt: p.receipt }),
    }),
  );
  expect(args.patch).not.toHaveBeenCalled();
  click("Import new activity");
  expect(args.patch.mock.calls[0][0]).toEqual({
    msgs: [m],
    checks: [{ id: 1, key: "Views", value: 0, ref: "Device Control · run-id" }],
  });
});

it("keeps a manual draft when the selected run cannot be verified", async () => {
  const args = props();
  request.mockRejectedValueOnce(new Error("Wrong post"));
  renderWithProviders(<Agent {...args} />);
  fill("Public name", "Keep me");
  click("Device Control");
  fill("Execution ID", "run-id");
  click("Preview reading");
  await screen.findByText("Wrong post");
  click("Manual");
  expect(screen.getByLabelText("Public name").value).toBe("Keep me");
  expect(args.patch).not.toHaveBeenCalled();
});

it("filters open threads, gates handoff and never copies private text into a post", () => {
  const args = props(),
    edit = vi.fn();
  renderWithProviders(
    <Inbox {...args} edit={edit} s={{ ...s, paused: true }} />,
  );
  click("Resolved");
  expect(screen.queryByText(m.q)).toBeNull();
  click("Open");
  expect(screen.getByRole("button", { name: "Review reply" }).disabled).toBe(
    true,
  );
  click("Turn answer into a post");
  expect(edit.mock.calls[0][0]).toMatchObject({
    st: "Draft",
    copy: "",
    fromReply: true,
  });
  click("Resolve");
  expect(args.patch.mock.calls[0][0].msgs).toEqual([{ ...m, done: true }]);
});
it("offers a starter without disclosing the name or private draft to Agent Manager", async () => {
  const args = props();
  request.mockResolvedValueOnce({ id: "task-1" });
  renderWithProviders(<Suggest {...args} m={m} />);
  expect(request).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Ask Agent Manager"));
  click("Save task for review");
  await screen.findByText(/task-1/);
  expect(JSON.parse(request.mock.calls[0][1].body)).toEqual({
    kind: "reply",
    post: p.copy,
    comment: m.q,
  });
  click("Replace draft");
  expect(args.patch.mock.calls.at(-1)[0].msgs[0].draft).toContain(
    "quoting a price",
  );
  expect(args.back).toHaveBeenCalledOnce();
});
it("protects a recorded reply and its receipt", () => {
  const args = props();
  renderWithProviders(
    <Inbox
      {...args}
      s={{
        ...s,
        msgs: [{ ...m, sent: "Thank you!", receipt: "reply987", done: true }],
      }}
    />,
  );
  expect(screen.getByText(/Reply recorded · reply987/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Reopen" })).toBeNull();
  expect(screen.queryByLabelText("Reply")).toBeNull();
});
it("rejects reimport from another campaign before writing", () => {
  const args = props();
  renderWithProviders(<Agent {...args} all={s} s={{ ...s, msgs: [] }} />);
  fill("Public name", m.n);
  fill("Comment", m.q);
  fill("Comment link", m.sourceURL);
  click("Import reply");
  expect(screen.getByRole("alert").textContent).toMatch(/Already recorded/);
  expect(args.patch).not.toHaveBeenCalled();
});
it("keeps the unfinished manual import with its post when switching tasks", () => {
  const args = props();
  renderWithProviders(<Agent {...args} />);
  fill("Public name", "Mina");
  click("Find the next post");
  click("Check replies and stats");
  expect(screen.getByLabelText("Public name").value).toBe("Mina");
});

it("guides an empty campaign to planning and a published campaign to reply import", () => {
  const args = props(),
    visit = vi.fn();
  const { rerender } = renderWithProviders(
    <Inbox {...args} visit={visit} s={{ ...s, posts: [], msgs: [] }} />,
  );
  click("Open Planner");
  expect(visit).toHaveBeenCalledWith("Planner");
  rerender(<Inbox {...args} s={{ ...s, msgs: [] }} />);
  click("Check replies");
  expect(args.open).toHaveBeenCalledWith(
    "agent",
    null,
    "Check replies and stats",
  );
  rerender(<Agent {...args} visit={visit} s={{ ...s, posts: [], msgs: [] }} />);
  click("Open Accounts");
  expect(visit).toHaveBeenCalledWith("Accounts");
  click("Check campaign link");
  click("View linked posts");
  expect(args.open).toHaveBeenLastCalledWith("change");
});

it("selects a desktop conversation, preserves neighboring drafts and reviews the right reply", () => {
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  const args = props(),
    detail = vi.fn();
  const second = { id: 3, visibility:"public", sourceId:"x.com/6", n: "Ellie", q: "When is opening?", from: 1 };
  const workspace = { ...s, msgs: [m, second] };
  const { rerender } = renderWithProviders(
    <Inbox {...args} detail={detail} s={workspace} />,
  );
  click(/Ellie/);
  expect(screen.getByLabelText("Reply").value).toBe("");
  expect(screen.getByRole("button", { name: "Review reply" }).disabled).toBe(
    true,
  );
  click(/Opening/);
  expect(detail).toHaveBeenCalledWith(p);
  click("Suggest reply");
  expect(args.open).toHaveBeenCalledWith("suggest", second.id);
  fill("Reply", "On Monday.");
  const updated = args.patch.mock.calls[0][0];
  expect(updated.msgs).toEqual([m, { ...second, draft: "On Monday." }]);
  rerender(<Inbox {...args} s={{ ...workspace, ...updated }} />);
  click("Review reply");
  expect(args.open).toHaveBeenLastCalledWith("handoff", second.id, "reply");
  click("Resolve");
  expect(
    screen.getByRole("heading", { name: /Thread with Alex/ }),
  ).toBeTruthy();
});

it("filters by channel or name and opens a mobile thread in a sheet", () => {
  vi.stubGlobal("matchMedia", () => ({ matches: true }));
  const args = props();
  const other = { ...m, id: 3, n: "Mina", done: true };
  renderWithProviders(<Inbox {...args} s={{ ...s, msgs: [other, m] }} />);
  fill("Search conversations", "  MiNA ");
  expect(screen.queryByRole("button", { name: /Alex/ })).toBeNull();
  click("Reopen");
  expect(args.patch.mock.calls[0][0].msgs).toEqual([
    { ...other, done: false },
    m,
  ]);
  fill("Search conversations", "@shop");
  click(/Alex/);
  expect(args.open).toHaveBeenCalledWith("reply", m.id);
});

it("handles a failed task receipt, rejects a malformed success, and retries through the HTTP adapter", async () => {
  const args = props(),
    visit = vi.fn(),
    edit = vi.fn();
  const { request: realRequest } = await vi.importActual("./request");
  request.mockImplementation(realRequest);
  const send = vi
    .fn()
    .mockResolvedValueOnce(
      Response.json({ error: "Permission required" }, { status: 403 }),
    )
    .mockResolvedValueOnce(Response.json({}))
    .mockResolvedValueOnce(Response.json({ id: "task-42" }));
  vi.stubGlobal("fetch", send);
  renderWithProviders(
    <Agent {...args} initialTask={undefined} visit={visit} edit={edit} />,
  );
  fireEvent.click(screen.getByText("Ask Agent Manager"));
  click("Save task for review");
  await screen.findByText("Permission required");
  click("Save task for review");
  await screen.findByText(/did not confirm a task ID/);
  expect(args.patch).not.toHaveBeenCalled();
  click("Save task for review");
  await screen.findByText(/task-42/);
  expect(send).toHaveBeenCalledTimes(3);
  for (const [url, opts] of send.mock.calls) {
    expect(url).toMatch(/\/api\/v1\/assistance\/task$/);
    expect(opts.method).toBe("POST");
    expect(JSON.parse(opts.body)).toEqual({ kind: "followup", post: p.copy });
  }
  expect(args.patch).toHaveBeenCalledTimes(1);
  click("See evidence");
  expect(visit).toHaveBeenCalledWith("Inbox");
  click("Prepare draft");
  expect(edit.mock.calls[0][0]).toMatchObject({
    name: "Follow-up · Opening",
    st: "Draft",
    copy: "",
    a: 0,
  });
});

it("offers an evidence path without inventing replies when no conversations exist", () => {
  const args = props(),
    visit = vi.fn();
  renderWithProviders(
    <Agent
      {...args}
      s={{ ...s, msgs: [], posts: [p, { ...p, id: 4, name: "Latest" }] }}
      visit={visit}
      initialTask={undefined}
    />,
  );
  expect(screen.getByText(/Latest.*no imported replies/)).toBeTruthy();
  click("See evidence");
  expect(visit).toHaveBeenCalledWith("Results");
});

it("keeps unavailable services local and opens the requested integration", () => {
  const args = props(),
    prefs = { apps: {} };
  const { rerender } = renderWithProviders(<Agent {...args} prefs={prefs} />);
  click("Device Control");
  click("Review access");
  expect(args.open).toHaveBeenCalledWith("integrate", "Device Control");
  rerender(
    <Suggest
      {...args}
      prefs={prefs}
      m={{ ...m, q: "Link?", draft: "" }}
      s={{ ...s, posts: [{ ...p, link: "https://shop.example/start" }] }}
    />,
  );
  expect(screen.getByText(/https:\/\/shop.example\/start/)).toBeTruthy();
  click("Review Agent Manager access");
  expect(args.open).toHaveBeenCalledWith("integrate", "Agent Manager");
  click("Use suggestion");
  expect(request).not.toHaveBeenCalled();
});

it("offers a safe local answer for a broken link and avoids changing another draft", () => {
  const args = props();
  const other = { ...m, id: 8, q: "Where can I start?", draft: "" };
  const doc = {
    ...s,
    broken: true,
    msgs: [m, other],
    posts: [{ ...p, link: "https://shop.example/start" }],
  };
  const { rerender } = renderWithProviders(
    <Suggest {...args} m={other} s={doc} />,
  );
  expect(screen.queryByText(/shop.example/)).toBeNull();
  click("Use suggestion");
  expect(args.patch.mock.calls[0][0].msgs[0]).toEqual(m);
  rerender(<Suggest {...args} m={{ ...other, q: "A bug?" }} s={doc} />);
  expect(
    screen.getByText(/leave out any private account details/),
  ).toBeTruthy();
});

it("keeps per-post import fields separate and requires a real link to inspect a run", () => {
  const args = props();
  const other = { ...p, id: 5, a: 1, name: "Sale", receipt: "receipt-45" };
  const doc = {
    ...s,
    posts: [p, other],
    accounts: [...s.accounts, { p: "YouTube", h: "@movies" }],
  };
  renderWithProviders(<Agent {...args} s={doc} startAccount={1} />);
  click("Device Control");
  expect(screen.getByText(/public post link is required/)).toBeTruthy();
  click("Manual");
  fill("Public name", "Mira");
  fill("Comment", "Where?");
  fill("Comment link", "http://store.example/insecure");
  click("Import reply");
  expect(screen.getByRole("alert").textContent).toMatch(/HTTPS/);
  fill("Published post", "1");
  expect(screen.getByLabelText("Public name").value).toBe("");
  click("Add an observation");
  expect(args.open).toHaveBeenCalledWith("measure", p.id);
  fill("Published post", "5");
  expect(screen.getByLabelText("Public name").value).toBe("Mira");
  expect(request).not.toHaveBeenCalled();
  expect(args.patch).not.toHaveBeenCalled();
});

it("discards a preview and imports only distinct comments from a replacement reading", async () => {
  const args = props();
  const a = { name: "A", text: "Hours?", url: "https://x.com/reader/status/8" };
  const b = {
    name: "B",
    text: "Monday?",
    url: "https://x.com/reader/status/9",
  };
  request
    .mockResolvedValueOnce({ views: 99 })
    .mockResolvedValueOnce({
      comments: [a, b, { ...a, url: "https://X.COM/reader/status/8" }],
    });
  renderWithProviders(<Agent {...args} />);
  click("Device Control");
  fill("Execution ID", "first");
  click("Preview reading");
  await screen.findByText("99 views");
  click("Choose another reading");
  expect(args.patch).not.toHaveBeenCalled();
  fill("Execution ID", "second");
  click("Preview reading");
  await screen.findByText("Monday?");
  click("Import new activity");
  expect(args.patch.mock.calls[0][0].msgs.map((x) => x.n)).toEqual([
    "A",
    "B",
    "Alex",
  ]);
  expect(args.patch.mock.calls[0][0].checks).toEqual([]);
  expect(args.done).toHaveBeenCalledWith("Added 2 replies");
});

it("allows one view count per post from the same execution without double counting replays", async () => {
  const args = props();
  const other = {
    id: 22,
    ref: "Device Control · batch",
    key: "Views",
    value: 17,
  };
  const original = { ...s, checks: [other] };
  request.mockResolvedValue({ views: 51 });
  const { rerender } = renderWithProviders(<Agent {...args} s={original} />);
  click("Device Control");
  fill("Execution ID", "batch");
  click("Preview reading");
  await screen.findByText("51 views");
  click("Import new activity");
  const changes = args.patch.mock.calls[0][0];
  expect(changes.checks).toEqual([other, { ...other, id: p.id, value: 51 }]);
  rerender(<Agent {...args} s={{ ...s, ...changes }} />);
  click("Import new activity");
  expect(args.patch).toHaveBeenCalledTimes(1);
  expect(screen.getByRole("alert").textContent).toMatch(/Already recorded/);
});

it("shows the age of imported messages across minute, hour and day boundaries", () => {
  for (const [minutes, age] of [
    [0, "Just now"],
    [45, "45 min ago"],
    [60, "1 hr ago"],
    [1440, "1 d ago"],
  ]) {
    expect(
      ageOf({
        importedAt: new Date(Date.now() - minutes * 60000).toISOString(),
      }),
    ).toEqual(age);
  }
  expect(ageOf({ age: "Yesterday" })).toBe("Yesterday");
});

it("ranks follow-ups by conversation count and then publication date", () => {
  const args = props();
  const posts = [
    { ...p, d: "2026-11-01" },
    { ...p, id: 4, d: "2026-11-04", name: "Latest" },
    { ...p, id: 6, d: "2026-11-02", name: "Middle" },
  ];
  const doc = { ...s, posts, msgs: [m, { ...m, id: 8, n: "Mina" }] };
  const { rerender } = renderWithProviders(
    <Agent {...args} initialTask={undefined} s={doc} />,
  );
  expect(screen.getByText(/Opening.*2 imported replies/)).toBeTruthy();
  rerender(
    <Agent {...args} initialTask={undefined} s={{ ...doc, msgs: [] }} />,
  );
  expect(screen.getByText(/Latest.*no imported replies/)).toBeTruthy();
});

it("does not promise a link when the public post has none", () => {
  const args = props();
  renderWithProviders(
    <Suggest {...args} m={{ ...m, q: "Where can I start?", draft: "" }} />,
  );
  click("Use suggestion");
  expect(args.patch.mock.calls[0][0].msgs[0].draft).toContain(
    "Could you tell me",
  );
});
