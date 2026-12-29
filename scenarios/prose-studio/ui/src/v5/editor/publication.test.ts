import { afterEach, expect, it, vi } from "vitest";
import { publication } from "./publication";

afterEach(() => {
  vi.unstubAllGlobals();
});

it("projects only chapter text and titles into a project export", async () => {
  const fetcher = vi.fn<typeof fetch>().mockResolvedValue(
    new Response("chapter", {
      headers: { "content-type": "text/markdown; charset=utf-8" },
    }),
  );
  vi.stubGlobal("fetch", fetcher);
  const receipts = [
    {
      title: "Second",
      text: "A heading",
      source: "private URL",
      notes: ["pending"],
      revisionId: "internal",
    },
    { title: "First", text: "Closing line", brief: "internal instructions" },
  ];
  const blob = await publication(
    "md",
    "Order",
    receipts,
    true,
    "und",
    "failed",
  );
  expect(blob.size).toBe(7);
  const [url, request] = fetcher.mock.calls[0] ?? [];
  expect(url).toContain("/api/v1/formats/export");
  expect(request?.cache).toBe("no-store");
  expect(JSON.parse(request?.body as string)).toEqual({
    title: "Order",
    format: "md",
    language: "und",
    chapters: [
      { title: "Second", text: "A heading" },
      { title: "First", text: "Closing line" },
    ],
  });
});

it("keeps the piece title out of a single piece body", async () => {
  const fetcher = vi
    .fn<typeof fetch>()
    .mockResolvedValue(
      new Response("hello", { headers: { "content-type": "text/plain" } }),
    );
  vi.stubGlobal("fetch", fetcher);
  await publication(
    "txt",
    "Subject",
    [{ title: "Subject", text: "hello" }],
    false,
    "und",
    "failed",
  );
  expect(JSON.parse(fetcher.mock.calls[0]?.[1]?.body as string)).toMatchObject({
    chapters: [{ title: "", text: "hello" }],
  });
});

it("rejects failed, empty and mislabelled files before initiating a download", async () => {
  for (const response of [
    new Response("Office unavailable", { status: 503 }),
    new Response("", { headers: { "content-type": "application/pdf" } }),
    new Response("<html>Sign in</html>", {
      headers: { "content-type": "text/html" },
    }),
  ]) {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response));
    await expect(
      publication(
        "pdf",
        "Title",
        [{ title: "Title", text: "Text" }],
        false,
        "und",
        "failed",
      ),
    ).rejects.toThrow();
  }
});
