import { describe, it, expect } from "vitest";
import { resolveConsoleLink } from "./consoleLinks";
const local = "http://localhost:21233";
const external = "https://console.example.test";
const routes = [
  { scenario: "web-console", local, external, apiPort: 16382 },
  {
    scenario: "device-control",
    local: "http://localhost:22111",
    external: "https://devices.example.test",
  },
];
const resolve = (value: string, origin = external) =>
  resolveConsoleLink(value, origin, routes);
describe("Web Console links", () => {
  it.each([
    local,
    external,
    "http://127.0.0.1:21233",
    external + "/_local/21233",
    local + "/_local/ipv6/21233",
    "",
  ])("recognizes Web Console files from %s", (base) => {
    expect(resolve(base + "/?file=%2Ftmp%2Fmy%20report.html#test")?.file).toBe(
      "/tmp/my report.html#test",
    );
  });
  it("recognizes a shared side pane and opaque preview without losing the session", () => {
    expect(
      resolve(
        external +
          "/sessions/foo?pane=files&filePath=%2Ftmp%2Ffile.txt&fileSession=foo",
        local,
      )?.file,
    ).toBe("/tmp/file.txt");
    const path = "/api/v1/sessions/abc/file-previews/ffab/blob";
    expect(resolve(local + "/_local/16382" + path)?.file).toBe(path);
    expect(resolve("http://localhost:16382" + path)?.file).toBe(path);
  });
  it("uses the current workspace for known console routes", () => {
    expect(resolve(local + "/sessions/foo/messages?q=x#part")?.workspace).toBe(
      "/sessions/foo/messages?q=x#part",
    );
    expect(resolve(external + "/settings/voice", local)?.workspace).toBe(
      "/settings/voice",
    );
  });
  it("offers a verified tunnel and retains the proxy, including query and fragment", () => {
    const suffix = "/control/abc?tab=one%20two#d";
    for (const prefix of [
      "http://localhost:22111",
      external + "/_local/22111",
    ]) {
      expect(resolve(prefix + suffix)).toMatchObject({
        href: "https://devices.example.test" + suffix,
        alternative: external + "/_local/22111" + suffix,
      });
    }
    expect(
      resolve("https://devices.example.test" + suffix, local),
    ).toMatchObject({
      href: "http://localhost:22111" + suffix,
      alternative: "https://devices.example.test" + suffix,
    });
  });
  it("keeps unknown ports proxied and unrelated sites untouched", () => {
    expect(resolve("http://localhost:3211/?file=x")).toEqual({
      href: external + "/_local/3211/?file=x",
    });
    expect(
      resolve("https://other.example.test/_local/21233/?file=x"),
    ).toBeUndefined();
    expect(
      resolve("https://console.example.test.evil.test/?file=x"),
    ).toBeUndefined();
    expect(resolve("http://someone@localhost:21233/?file=x")).toBeUndefined();
    expect(resolve("http://localhost:22111//other.example.test/x")?.href).toBe(
      "https://devices.example.test//other.example.test/x",
    );
    expect(resolve("/home/a/test.md")).toBeUndefined();
  });
});

it("keeps local filenames intact across a copied preview link", () => {
  const link = resolve("file://localhost/tmp/A%20%26%20B%2B1.mp4");
  expect(link?.file).toBe("/tmp/A & B+1.mp4");
  expect(resolve(link!.href)?.file).toBe(link?.file);
  for (const invalid of ["file://other/tmp/x", "file:////other/x", "file:///tmp/%00", "file:///tmp/%ZZ"]) {
    expect(resolve(invalid)).toBeUndefined();
  }
});
