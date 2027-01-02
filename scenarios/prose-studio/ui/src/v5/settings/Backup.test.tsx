import { requestURL } from "../fetchFixture";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import { Backup } from "./Backup";

const c = en.studioSettings;
const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));
const select = (file: File) =>
  fireEvent.change(screen.getByLabelText(c.chooseAJSONBackup), {
    target: { files: [file] },
  });
const report = {
  digest: "a".repeat(64),
  intake: true,
  summary: {
    projects: 2,
    pieces: 4,
    versions: 6,
    notes: 1,
    requests: 0,
    sets: 1,
    samples: 5,
  },
};
beforeEach(async () => {
  await setLocale("en");
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it("previews locally selected files only on request and binds copies to the preview across a retry", async () => {
  const file = new File(['{"schema":1}'], "library.json", {
    type: "application/json",
  });
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(Response.json(report))
    .mockResolvedValueOnce(
      Response.json({ error: "Unconfirmed write" }, { status: 503 }),
    )
    .mockResolvedValueOnce(Response.json({ ok: true }));
  renderWithProviders(<Backup />);
  select(file);
  expect(fetcher).not.toHaveBeenCalled();
  click(c.reviewRestore);
  expect(await screen.findByRole("status")).toHaveTextContent("5");
  expect(screen.getByText(/2 projects/)).toHaveTextContent(c.unfinished);
  expect(fetcher).toHaveBeenCalledOnce();
  click(c.addCopiesToLibrary);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Unconfirmed write",
  );
  click(c.addCopiesToLibrary);
  expect(await screen.findByText(c.copiesAddedToTheLibrary)).toBeVisible();
  expect(screen.queryByText(c.addCopiesToLibrary)).toBeNull();
  const writes = fetcher.mock.calls.slice(1);
  expect(writes).toHaveLength(2);
  const keys = writes.map(([url, options]) => {
    expect(requestURL(url)).toMatch(/\/settings\/restore$/);
    expect(options?.body).toBe(file);
    const headers = new Headers(options?.headers);
    expect(headers.get("If-Match")).toBe(JSON.stringify(report.digest));
    return headers.get("Idempotency-Key");
  });
  expect(keys[0]).toBeTruthy();
  expect(keys[0]).toEqual(keys[1]);
});

it("resets the picker on cancellation and refuses a missing digest or oversized backup", async () => {
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(Response.json(report))
    .mockResolvedValueOnce(Response.json({ ...report, digest: "incomplete" }));
  renderWithProviders(<Backup />);
  select(new File(["{}"], "full.json"));
  click(c.reviewRestore);
  await screen.findByText(c.addCopiesToLibrary);
  click(c.cancel);
  expect(screen.queryByText(c.reviewRestore)).toBeNull();
  expect(screen.queryByText(c.addCopiesToLibrary)).toBeNull();
  select(new File(["{}"], "bad.json"));
  click(c.reviewRestore);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Could not verify",
  );
  const large = new File(["{}"], "huge.json");
  Object.defineProperty(large, "size", { value: 128 * 1024 * 1024 + 1 });
  select(large);
  click(c.reviewRestore);
  expect(await screen.findByRole("alert")).toHaveTextContent("128 MiB");
  expect(fetcher).toHaveBeenCalledTimes(2);
  expect(screen.queryByText(c.addCopiesToLibrary)).toBeNull();
});

it("starts a dated download only after the backup succeeds", async () => {
  vi.spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(
      Response.json({ error: "Storage unavailable" }, { status: 503 }),
    )
    .mockResolvedValueOnce(Response.json({ projects: [] }));
  const create = vi.fn(() => "blob:library");
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL = create;
      static revokeObjectURL = vi.fn();
    },
  );
  const files: string[] = [];
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (
    this: HTMLAnchorElement,
  ) {
    files.push(this.download);
  });
  renderWithProviders(<Backup />);
  click(c.backUpLibrary);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Storage unavailable",
  );
  expect(files).toEqual([]);
  click(c.backUpLibrary);
  expect(await screen.findByRole("status")).toHaveTextContent(
    c.downloadStarted,
  );
  expect(create).toHaveBeenCalledOnce();
  expect(files).toEqual([
    expect.stringMatching(/^prose-library-\d{4}-\d{2}-\d{2}\.json$/),
  ]);
});
