import { renderWithProviders } from "../../test-utils";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, it, expect, vi } from "vitest";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import { readArchive } from "./xArchive";
import { ArchiveCollector } from "./ArchiveCollector";
import type { Corpus } from "./api";
const copy = en.studioX;
const accountId = "1234567890123456789";
const publication = "weaver";
function fixture(name: string, text: string) {
  return Object.assign(new File([text], name), {
    arrayBuffer: vi.fn(() =>
      Promise.resolve(new TextEncoder().encode(text).buffer),
    ),
  });
}
const account = () =>
  fixture(
    "account.js",
    "window.YTD.account.part0 = " +
      JSON.stringify([
        {
          account: {
            accountId,
            username: "Weaver",
            email: "never@example.org",
          },
        },
      ]),
  );
const tweets = (rows: object[]) =>
  fixture(
    "tweets.js",
    "window.YTD.tweets.part0 = " +
      JSON.stringify(rows.map((tweet) => ({ tweet }))) +
      ";",
  );
beforeEach(async () => {
  await setLocale("en");
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
it("rejects direct messages before reading any files and rejects executable wrappers", async () => {
  const files = [
    account(),
    tweets([{}]),
    fixture("direct-messages.js", "sentinel"),
  ];
  await expect(readArchive(files)).rejects.toThrow(copy.invalid);
  for (const f of files) expect(f.arrayBuffer).not.toHaveBeenCalled();
  await expect(
    readArchive([
      account(),
      fixture("tweet.js", "window.YTD.tweet.part0 = []; alert(0)"),
    ]),
  ).rejects.toThrow(copy.invalid);
});
it("keeps exact string IDs and exclusion signals without leaking profiles, private text or quoted material", async () => {
  const input = tweets([
    {
      id_str: accountId,
      id: Number(accountId),
      full_text: "Day three",
      user: { id_str: accountId, email: "never" },
      location: "never",
    },
    { id_str: "2", quoted_status: { full_text: "never" }, full_text: "never" },
    { id_str: "3", direct_message: { text: "never" }, full_text: "never" },
  ]);
  const archive = await readArchive([input, account()]);
  expect(archive).toMatchObject({ accountId, publication, count: 3 });
  expect(archive.pages[0]).toMatchObject([
    { tweet: { id_str: accountId, full_text: "Day three" } },
    { tweet: { quoted_status: true } },
    { tweet: { direct_message: true } },
  ]);
  expect(JSON.stringify(archive)).not.toContain("never");
});
it("bounds chunks by bytes even with multibyte characters", async () => {
  const archive = await readArchive([
    account(),
    tweets(
      Array.from({ length: 450 }, (_, i) => ({
        id_str: String(i + 1),
        full_text: "灯".repeat(900),
      })),
    ),
  ]);
  expect(archive.pages.length).toBe(2);
  for (const page of archive.pages)
    expect(new TextEncoder().encode(JSON.stringify(page)).length).toBeLessThan(
      950000,
    );
});
const corpus: Corpus = {
  id: "set-a",
  name: "Weaving",
  revision: 6,
  description: "",
  art: 1,
  kind: "",
  updatedAt: "",
  archived: false,
  train: 0,
  holdout: 0,
  exclude: 0,
  total: 0,
  authorId: "",
  sourceKind: "",
};
it.each([false, true])(
  "sends only unacknowledged pages after confirming the right owner, resuming=%s",
  async (resume) => {
    const run = {
      id: "checkpoint",
      corpusId: corpus.id,
      revision: 7,
      corpusRevision: 6,
      mode: "xArchive",
      sourceKind: "x_reply",
      status: "partial" as const,
      authorId: accountId,
      publication,
      origin: "https://x.com",
      limit: 501,
      pageLimit: 2,
      pages: 1,
      accepted: 1,
      excluded: 499,
      deadline: new Date(Date.now() + 60000).toISOString(),
      from: "2020-02-02",
      through: "2024-01-01",
    };
    const fetch = vi.fn((input: string, _init: RequestInit) =>
      Promise.resolve(
        Response.json(
          input.endsWith("/resume")
            ? { ...run, pages: 2, status: "review" }
            : run,
        ),
      ),
    );
    vi.stubGlobal("fetch", fetch);
    renderWithProviders(
      <ArchiveCollector c={corpus} run={resume ? run : undefined} />,
    );
    const input = tweets(
      Array.from({ length: 501 }, (_, i) => ({
        id_str: String(i + 1),
        full_text: "A thread",
        in_reply_to_status_id_str: "123",
      })),
    );
    fireEvent.change(screen.getByLabelText(copy.choose), {
      target: { files: [account(), input] },
    });
    const field = await screen.findByLabelText(copy.numeric);
    fireEvent.change(field, { target: { value: "234" } });
    if (!resume)
      fireEvent.change(screen.getByLabelText(copy.kind), {
        target: { value: "x_reply" },
      });
    fireEvent.click(screen.getByRole("checkbox"));
    const submit = screen.getByRole("button", {
      name: resume ? copy.resume : copy.start,
    });
    fireEvent.submit((submit as HTMLButtonElement).form ?? submit);
    expect(await screen.findByText(copy.check)).toBeInTheDocument();
    expect(fetch).not.toHaveBeenCalled();
    fireEvent.change(field, { target: { value: accountId } });
    fireEvent.submit((submit as HTMLButtonElement).form ?? submit);
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(resume ? 1 : 2));
    const calls = fetch.mock.calls.map(([path, init]) => ({
      path,
      headers: init.headers,
      body: JSON.parse(
        typeof init.body === "string" ? init.body : "{}",
      ) as unknown,
    }));
    if (!resume)
      expect(calls[0]).toMatchObject({
        headers: { "If-Match": "6" },
        body: {
          accountId,
          publication,
          authorId: accountId,
          mode: "xArchive",
          sourceKind: "x_reply",
          pageLimit: 2,
        },
      });
    expect(calls.at(-1)).toMatchObject({
      path: expect.stringMatching(/collections\/checkpoint\/resume$/),
      headers: { "If-Match": "7" },
      body: { accountId, publication, rows: [{ tweet: { id_str: "501" } }] },
    });
    expect(
      new Set(
        calls.map(
          (c) => (c.headers as Record<string, string>)["Idempotency-Key"],
        ),
      ).size,
    ).toBe(calls.length);
  },
);

it.each([
  { id: Number.MAX_SAFE_INTEGER + 1 },
  { id: "12", user: { screen_name: 10 } },
  { id: 2, display_text_range: [1] },
  { id: 3, entities: { urls: "not an array" } },
  { id: 4, user: [] },
])("refuses malformed archive metadata %j", async (data) => {
  await expect(readArchive([account(), tweets([data])])).rejects.toThrow(
    copy.invalid,
  );
});

it("recognizes embedded references and strips the identity of a reply target", async () => {
  const archive = await readArchive([
    account(),
    tweets([
      {
        id: 12,
        in_reply_to_screen_name: "private",
        full_text: "Reply",
        created_at: "2025-09-01",
        display_text_range: ["0", 5],
      },
      {
        id: 13,
        entities: { urls: [{ expanded_url: "https://example.org/status/1" }] },
      },
      { id: 14, user: { protected: true }, full_text: "private" },
    ]),
  ]);
  expect(archive.pages[0]).toMatchObject([
    {
      tweet: {
        id_str: "12",
        in_reply_to_user_id_str: true,
        display_text_range: ["0", 5],
      },
    },
    { tweet: { quoted_status: true } },
    { tweet: { user: { protected: true } } },
  ]);
  expect(JSON.stringify(archive)).not.toContain("private");
});

it("rejects mismatched wrappers, duplicate parts, empty archives, and excessive sizes", async () => {
  const part = tweets([{ id: 1 }]);
  for (const files of [
    [account(), part, part],
    [account(), tweets([])],
    [account(), fixture("tweet.js", "window.YTD.account.part0 = [{}]")],
    [
      fixture(
        "account.js",
        'window.YTD.account.part0 = [{"account":{"accountId":"0","username":"wrong"}}]',
      ),
      part,
    ],
    [account(), tweets([{ id: 1, full_text: "x".repeat(940000) }])],
  ])
    await expect(readArchive(files)).rejects.toThrow(copy.invalid);
  Object.defineProperty(part, "size", { value: 64 * 1024 * 1024 });
  await expect(readArchive([account(), part])).rejects.toThrow(copy.size);
});

it("pauses an archive at the last acknowledged page even when a request is in flight", async () => {
  let acknowledge: (value: Response) => void = () => {
    throw new Error("Upload did not start");
  };
  const fetch = vi.fn(
    () =>
      new Promise<Response>((resolve) => {
        acknowledge = resolve;
      }),
  );
  vi.stubGlobal("fetch", fetch);
  renderWithProviders(<ArchiveCollector c={corpus} />);
  const input = screen.getByLabelText(copy.choose);
  fireEvent.change(input, { target: { files: [account()] } });
  await screen.findByText(copy.invalid);
  expect(fetch).not.toHaveBeenCalled();
  const part = tweets(
    Array.from({ length: 501 }, (_, i) => ({
      id: i + 1,
      full_text: "A thread",
    })),
  );
  fireEvent.change(input, { target: { files: [account(), part] } });
  fireEvent.change(await screen.findByLabelText(copy.numeric), {
    target: { value: accountId },
  });
  fireEvent.click(screen.getByRole("checkbox"));
  const form = input.closest("form");
  if (!form) throw new Error("No archive form");
  fireEvent.submit(form);
  fireEvent.click(await screen.findByRole("button", { name: copy.pause }));
  acknowledge(
    Response.json({ id: "paused", pages: 1, status: "partial", revision: 8 }),
  );
  await screen.findByRole("button", { name: copy.start });
  expect(fetch).toHaveBeenCalledTimes(1);
});
