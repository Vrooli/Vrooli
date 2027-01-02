const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const { check, pack, verify } = require("../store-package.cjs");
const pkg = {
  vrooliScenario: "hidden",
  version: "1.2.3",
  description: "One & two",
  build: { productName: "Hidden", appId: "example.app" },
};
const win = {
  shop: "win",
  identity: "Publisher.App",
  publisher: "CN=example",
  publisherDisplayName: "Owner & Co",
  source: "unused",
};
const mac = { shop: "mac", source: "Hidden.app", team: "ABCDE12345" };

function fixture(t) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "packaging-test-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  return dir;
}
test("unsupported hosts never touch tools or sign", async () => {
  const run = () => assert.fail("tool invoked");
  await assert.rejects(() => check(pkg, win, "linux", run), /Windows machine/);
  await assert.rejects(() => check(pkg, mac, "linux", run), /Mac/);
});
test("MSIX has a bound manifest, packaged application and store assets", async (t) => {
  const dir = fixture(t);
  const source = path.join(dir, "stage");
  fs.mkdirSync(source);
  const exe = Buffer.alloc(70);
  exe.write("MZ");
  exe.writeUInt32LE(64, 60);
  exe.write("PE", 64);
  exe.writeUInt16LE(0x8664, 68);
  fs.writeFileSync(path.join(source, "Hidden.exe"), exe);
  const profile = { ...win, source, assets: dir };
  await assert.rejects(
    () => check(pkg, { ...profile, publisher: "" }, "win32"),
    /publisher/,
  );
  await assert.rejects(
    () => check({ ...pkg, version: "1.2.99999" }, profile, "win32"),
    /version/,
  );
  for (const [name, n] of [
    ["Square44x44Logo", 44],
    ["Square150x150Logo", 150],
    ["StoreLogo", 50],
  ]) {
    const png = Buffer.alloc(24);
    Buffer.from("89504e470d0a1a0a", "hex").copy(png);
    png.write("IHDR", 12);
    png.writeUInt32BE(n, 16);
    png.writeUInt32BE(n, 20);
    fs.writeFileSync(path.join(dir, name + ".png"), png);
  }
  const out = path.join(dir, "result");
  fs.mkdirSync(path.join(source, "resources"));
  const archive = path.join(source, "resources", "app.asar");
  fs.writeFileSync(archive, "application");
  await require("../after-store-stage.cjs").default({
    electronPlatformName: "win32",
    appOutDir: source,
    outDir: dir,
    packager: {
      appInfo: {
        id: pkg.build.appId,
        version: pkg.version,
        productFilename: pkg.build.productName,
      },
    },
  });
  fs.writeFileSync(archive, "modified");
  await assert.rejects(() => check(pkg, profile, "win32"), /again/);
  fs.writeFileSync(archive, "application");
  await assert.rejects(
    () => check({ ...pkg, version: "1.2.4" }, profile, "win32"),
    /again/,
  );
  const receipt = await pack(pkg, profile, out, "win32", (tool, args) => {
    if (tool === "where.exe") return;
    assert.equal(tool, "MakeAppx.exe");
    assert.equal(args[0], "pack");
    const manifest = fs.readFileSync(
      path.join(args[2], "AppxManifest.xml"),
      "utf8",
    );
    assert.match(
      manifest,
      /Name="Publisher.App" Publisher="CN=example" Version="1.2.3.0"/,
    );
    assert.match(manifest, /Owner &amp; Co/);
    assert.ok(fs.existsSync(path.join(args[2], "app", "Hidden.exe")));
    fs.writeFileSync(args[4], "fixture");
  });
  assert.equal(receipt.file, "package.msix");
  assert.equal((await verify(pkg, out)).status, "local_only");
  fs.writeFileSync(path.join(out, receipt.file), "damaged");
  await assert.rejects(verify(pkg, out), /changed/);
});
test("Mac checks require matching identity, hardened runtime, staple and assessment", async (t) => {
  const tools = [];
  const run = (tool, args) => {
    tools.push(tool);
    if (tool.endsWith("plutil"))
      return args[1] === "CFBundleIdentifier" ? "example.app" : "1.2.3";
    if (args[0] === "--display")
      return "CodeDirectory v=20500 size=10 flags=0x10000(runtime)\nAuthority=Developer ID Application: Example\nTeamIdentifier=ABCDE12345";
    if (tool.endsWith("ditto")) fs.writeFileSync(args.at(-1), "archive");
    return "";
  };
  await assert.rejects(
    () => check(pkg, { ...mac, team: "1234567890" }, "darwin", run),
    /signature/,
  );
  await assert.rejects(
    () =>
      check(pkg, mac, "darwin", (...args) =>
        run(...args).replace("runtime", "none"),
      ),
    /Hardened/,
  );
  for (const blocked of ["codesign", "xcrun", "spctl"]) {
    await assert.rejects(
      () =>
        check(pkg, mac, "darwin", (tool, args) => {
          if (tool.endsWith(blocked)) throw new Error("missing verification");
          return run(tool, args);
        }),
      /missing verification/,
    );
  }
  const receipt = await pack(
    pkg,
    mac,
    path.join(fixture(t), "out"),
    "darwin",
    run,
  );
  assert.deepEqual(tools.slice(-3), [
    "/usr/bin/xcrun",
    "/usr/sbin/spctl",
    "/usr/bin/ditto",
  ]);
  assert.equal(receipt.status, "local_only");
  assert.ok(!JSON.stringify(receipt).includes(mac.team));
});

test("only an explicit Gatekeeper denial produces a refusal, even without a staple", async (t) => {
  const root = fixture(t);
  const source = path.join(root, "Sensitive Name.app");
  const executable = path.join(source, "Contents", "MacOS", "ActualBinary");
  fs.mkdirSync(path.dirname(executable), { recursive: true });
  fs.writeFileSync(executable, "abc");
  const verdict = {
    status: 3,
    stderr: source + ": rejected\nsource=private details",
  };
  let assessment = verdict;
  let stapled = true;
  let signed = true;
  t.mock.method(require("node:child_process"), "spawnSync", (tool, args) => {
    const ok = { status: 0, stdout: "", stderr: "" };
    switch (path.basename(tool)) {
      case "plutil":
        return {
          ...ok,
          stdout: {
            CFBundleIdentifier: pkg.build.appId,
            CFBundleShortVersionString: pkg.version,
            CFBundleExecutable: "ActualBinary",
          }[args[1]],
        };
      case "lipo":
        assert.equal(args.at(-1), executable);
        return ok;
      case "codesign":
        return {
          ...ok,
          status: signed ? 0 : 1,
          stderr:
            "CodeDirectory flags=0x10000(runtime)\nAuthority=Developer ID Application: Example\nTeamIdentifier=" +
            mac.team,
        };
      case "xcrun":
        return { ...ok, status: stapled ? 0 : 1 };
      case "spctl":
        assert.ok(args.includes("--verbose"));
        return { ...ok, ...assessment };
      default:
        assert.fail(tool);
    }
  });
  const attempt = (out) => pack(pkg, { ...mac, source }, out, "darwin");
  for (stapled of [true, false]) {
    const out = path.join(root, String(stapled));
    await assert.rejects(
      attempt(out),
      /^Error: Gatekeeper rejected the signed Mac application\.$/,
    );
    assert.deepEqual(fs.readdirSync(out), ["refusal.json"]);
    const report = JSON.parse(fs.readFileSync(path.join(out, "refusal.json")));
    assert.equal(new Date(report.created_at).toISOString(), report.created_at);
    assert.deepEqual(report, {
      schema: "vrooli.desktop-package.v1",
      app: "hidden",
      shop: "mac",
      version: "1.2.3",
      identity: "example.app",
      architecture: "arm64",
      status: "gatekeeper_refused",
      file: "main-executable",
      bytes: 3,
      sha256:
        "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
      checks: [
        "bundle_identity",
        "arm64",
        "developer_id",
        "hardened_runtime",
        ...(stapled ? ["stapled"] : []),
      ],
      created_at: report.created_at,
    });
    await assert.rejects(attempt(out), { code: "EEXIST" });
  }
  const out = path.join(root, "no-evidence");
  for (assessment of [
    { status: 0 },
    { ...verdict, status: 1 },
    { ...verdict, error: new Error("timeout") },
    { status: null, error: new Error("unavailable") },
    { status: 3, stderr: "Other.app: rejected" },
    { status: 3, stderr: "assessment failed" },
  ]) {
    await assert.rejects(attempt(out), /could not verify/);
    assert.equal(fs.existsSync(out), false);
  }
  assessment = verdict;
  signed = false;
  await assert.rejects(attempt(out), /codesign/);
  assert.equal(fs.existsSync(out), false);
});
