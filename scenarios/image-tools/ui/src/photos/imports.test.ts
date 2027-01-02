import { describe, expect, it, vi } from "vitest";
import { planFiles } from "./imports";

function archive(albums: string[], read: (n: number) => Promise<string>) {
  return albums.flatMap((name, i) =>
    ["bay.jpeg", "bay.jpeg.supplemental-metadata.json"].map((path) => {
      const file = new File(["..."], path, { lastModified: 5 });
      Object.defineProperty(file, "webkitRelativePath", { value: "Takeout/Google Photos/" + name + "/" + path });
      if (path.endsWith("json")) Object.defineProperty(file, "text", { value: () => read(i) });
      return file;
    }),
  );
}
describe("Bringing in an unpacked Google Photos download", () => {
  it("orders pictures by capture date and keeps duplicate names in their own albums", async () => {
    const files = archive(["Coast", "Photos from 2024", "Port"], (i) =>
      Promise.resolve(i === 1 ? "{" : JSON.stringify({ photoTakenTime: { timestamp: String(30 + i) } })),
    );
    const rows = await planFiles(files, true);
    expect(rows.map(({ album, date }) => [album, date])).toEqual([
      ["Port", 32000],
      ["Coast", 30000],
      ["", 0],
    ]);
  });
  it("bounds outstanding sidecar reads even for many separate albums", async () => {
    let open = 0,
      peak = 0;
    const files = archive(
      Array.from({ length: 180 }, (_, i) => String(i)),
      async () => {
        peak = Math.max(peak, ++open);
        await Promise.resolve();
        open--;
        return "{}";
      },
    );
    expect(await planFiles(files, true)).toHaveLength(180);
    expect(peak).toBeLessThanOrEqual(8);
  });
  it("can be stopped before any file is read", async () => {
    const read = vi.fn(() => Promise.resolve("{}"));
    const stop = new AbortController();
    stop.abort();
    await expect(planFiles(archive(["Park"], read), true, stop.signal)).rejects.toMatchObject({
      name: "AbortError",
    });
    expect(read).not.toHaveBeenCalled();
  });
});

it("uses the album title once per folder, prefers the current Takeout metadata and ignores implausible dates", async () => {
  const files = archive(["Coast", "Park"], (i) =>
    Promise.resolve(JSON.stringify({ photoTakenTime: { timestamp: i === 0 ? "37" : "-15" } })),
  );
  const title = vi.fn(() => Promise.resolve(JSON.stringify({ title: "The old coast" })));
  const metadata = Object.assign(new File(["{}"], "metadata.json"), {
    webkitRelativePath: "Takeout/Google Photos/Coast/metadata.json",
    text: title,
  });
  const old = Object.assign(new File(["{}"], "bay.jpeg.json"), {
    webkitRelativePath: "Takeout/Google Photos/Coast/bay.jpeg.json",
    text: () => Promise.resolve(JSON.stringify({ photoTakenTime: { timestamp: "40" } })),
  });
  const extra = Object.assign(new File(["x"], "bar.jpeg", { lastModified: 3 }), {
    webkitRelativePath: "Takeout/Google Photos/Coast/bar.jpeg",
  });
  const planned = await planFiles([...files, old, metadata, extra], true);
  expect(planned.map(({ album, date }) => [album, date])).toEqual([
    ["The old coast", 37000],
    ["Park", 0],
    ["The old coast", 0],
  ]);
  expect(title).toHaveBeenCalledOnce();
});
