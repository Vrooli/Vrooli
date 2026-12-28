// Local native packaging only. Store submission and public distribution have
// separate owners. Never copy profile contents, paths or tool logs to a receipt.
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const crypto = require("node:crypto");
const childProcess = require("node:child_process");

const schema = "vrooli.desktop-package.v1";
const logos = {
  "StoreLogo.png": 50,
  "Square44x44Logo.png": 44,
  "Square150x150Logo.png": 150,
};
const checks = {
  win: ["pe_x64", "store_assets", "makeappx"],
  mac: [
    "bundle_identity",
    "arm64",
    "developer_id",
    "hardened_runtime",
    "stapled",
    "gatekeeper",
  ],
};

function requireFact(condition, message) {
  if (!condition) throw new Error(message);
}

class GatekeeperRefusal extends Error {
  constructor() {
    super("Gatekeeper rejected the signed Mac application.");
  }
}

function run(tool, args) {
  const result = childProcess.spawnSync(tool, args, {
    encoding: "utf8",
    timeout: 300000,
    windowsHide: true,
  });
  // Require both the assessment denial exit and the verdict for this app.
  if (
    tool === "/usr/sbin/spctl" &&
    !result.error &&
    !result.signal &&
    result.status === 3 &&
    result.stderr.split(/\r?\n/).includes(args.at(-1) + ": rejected")
  )
    throw new GatekeeperRefusal();
  requireFact(
    !result.error && result.status === 0,
    tool + " could not verify or prepare this package.",
  );
  return result.stdout + result.stderr;
}

function version(value) {
  requireFact(
    /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(value) &&
      value.split(".").every((n) => Number(n) <= 65535),
    "Use three numeric version components between 0 and 65535.",
  );
  return value;
}

function xml(text) {
  requireFact(
    typeof text === "string" && text.trim() && !/[\x00-\x1f]/.test(text),
    "Missing or invalid manifest text.",
  );
  return text
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function manifest(pkg, profile) {
  const { identity, publisher, publisherDisplayName } = profile;
  requireFact(
    typeof identity === "string" && /^[A-Za-z0-9.-]{3,50}$/.test(identity),
    "Enter the reserved Partner Center package identity.",
  );
  requireFact(
    typeof publisher === "string" && /^CN=\S/.test(publisher),
    "Enter the publisher from the same reservation.",
  );
  const name = xml(pkg.build.productName);
  return `<?xml version="1.0" encoding="utf-8"?>
<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10"
 xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10"
 xmlns:rescap="http://schemas.microsoft.com/appx/manifest/foundation/windows10/restrictedcapabilities"
 IgnorableNamespaces="uap rescap">
 <Identity Name="${identity}" Publisher="${xml(publisher)}" Version="${version(pkg.version)}.0" ProcessorArchitecture="x64"/>
 <Properties><DisplayName>${name}</DisplayName><PublisherDisplayName>${xml(publisherDisplayName)}</PublisherDisplayName><Logo>Assets\\StoreLogo.png</Logo></Properties>
 <Dependencies><TargetDeviceFamily Name="Windows.Desktop" MinVersion="10.0.19041.0" MaxVersionTested="10.0.22621.0"/></Dependencies>
 <Resources><Resource Language="en-US"/></Resources>
 <Applications><Application Id="App" Executable="app\\${name}.exe" EntryPoint="Windows.FullTrustApplication">
 <uap:VisualElements DisplayName="${name}" Description="${xml(pkg.description)}" BackgroundColor="transparent"
 Square44x44Logo="Assets\\Square44x44Logo.png" Square150x150Logo="Assets\\Square150x150Logo.png"/>
 </Application></Applications>
 <Capabilities><rescap:Capability Name="runFullTrust"/></Capabilities>
</Package>`;
}

function readAt(file, length, offset = 0) {
  const fd = fs.openSync(file, "r");
  try {
    const data = Buffer.alloc(length);
    requireFact(
      fs.readSync(fd, data, 0, length, offset) === length,
      "Truncated package input.",
    );
    return data;
  } finally {
    fs.closeSync(fd);
  }
}

async function windowsInputs(pkg, profile) {
  const contents = manifest(pkg, profile);
  const exe = pkg.build.productName + ".exe";
  requireFact(
    !/[\\/:*?"<>|]/.test(exe),
    "The product name cannot be a Windows executable name.",
  );
  const file = path.join(profile.source, exe);
  const stage = JSON.parse(
    fs.readFileSync(path.resolve(profile.source) + ".store.json", "utf8"),
  );
  requireFact(
    stage.id === pkg.build.appId &&
      stage.version === pkg.version &&
      stage.archive ===
        (await fingerprint(path.join(profile.source, "resources", "app.asar"))),
    "Stage this Windows version again.",
  );
  const header = readAt(file, 64);
  const pe = readAt(file, 6, header.readUInt32LE(60));
  requireFact(
    header.readUInt16LE() === 0x5a4d &&
      pe.readUInt32LE() === 0x4550 &&
      pe.readUInt16LE(4) === 0x8664,
    "Stage the x64 Windows application.",
  );
  for (const [file, size] of Object.entries(logos)) {
    const data = readAt(path.join(profile.assets, file), 24);
    requireFact(
      data.subarray(0, 8).toString("hex") === "89504e470d0a1a0a" &&
        data.toString("ascii", 12, 16) === "IHDR" &&
        data.readUInt32BE(16) === size &&
        data.readUInt32BE(20) === size,
      "Wrong PNG or dimensions for " + file,
    );
  }
  return contents;
}

function verifyMac(pkg, profile, execute) {
  requireFact(
    /^[A-Z0-9]{10}$/.test(profile.team || ""),
    "Provide the Developer ID team identifier.",
  );
  const app = path.resolve(profile.source);
  requireFact(app.endsWith(".app"), "Stage the signed Mac application bundle.");
  const info = path.join(app, "Contents", "Info.plist");
  for (const [key, expected] of Object.entries({
    CFBundleIdentifier: pkg.build.appId,
    CFBundleShortVersionString: pkg.version,
  })) {
    requireFact(
      execute("/usr/bin/plutil", [
        "-extract",
        key,
        "raw",
        "-o",
        "-",
        info,
      ]).trim() === expected,
      "Bundle identity or version does not match this project.",
    );
  }
  const name = execute("/usr/bin/plutil", [
    "-extract",
    "CFBundleExecutable",
    "raw",
    "-o",
    "-",
    info,
  ]).trim();
  requireFact(
    name && path.basename(name) === name && name !== "." && name !== "..",
    "Invalid main executable name.",
  );
  const executable = path.join(app, "Contents", "MacOS", name);
  execute("/usr/bin/lipo", ["-verify_arch", "arm64", executable]);
  execute("/usr/bin/codesign", ["--verify", "--deep", "--strict", app]);
  const signature = execute("/usr/bin/codesign", [
    "--display",
    "--verbose=4",
    app,
  ]);
  requireFact(
    signature.split(/\r?\n/).includes("TeamIdentifier=" + profile.team) &&
      /^Authority=Developer ID Application: /m.test(signature),
    "Expected a Developer ID Application signature for this team.",
  );
  requireFact(
    /^CodeDirectory .*flags=.*\bruntime\b/m.test(signature),
    "Hardened runtime is missing.",
  );
  // A missing staple still blocks packaging, but is not a Gatekeeper verdict.
  let stapleError;
  try {
    execute("/usr/bin/xcrun", ["stapler", "validate", app]);
  } catch (error) {
    stapleError = error;
  }
  try {
    execute("/usr/sbin/spctl", [
      "--assess",
      "--type",
      "execute",
      "--verbose",
      app,
    ]);
  } catch (error) {
    if (error instanceof GatekeeperRefusal) {
      error.executable = executable;
      error.passed = checks.mac.slice(0, stapleError ? -2 : -1);
    }
    throw error;
  }
  if (stapleError) throw stapleError;
}

async function check(pkg, profile, platform = process.platform, execute = run) {
  requireFact(
    /^[a-z0-9][a-z0-9-]*$/.test(pkg.vrooliScenario || ""),
    "Regenerate the desktop project with its scenario identity.",
  );
  version(pkg.version);
  requireFact(
    typeof profile.source === "string" && profile.source.trim(),
    "A staged application is required.",
  );
  if (profile.shop === "win") {
    requireFact(
      platform === "win32",
      "Use a Windows machine with the Windows SDK.",
    );
    const contents = await windowsInputs(pkg, profile);
    execute("where.exe", ["MakeAppx.exe"]);
    return contents;
  }
  requireFact(profile.shop === "mac", "Choose win or mac.");
  requireFact(
    platform === "darwin",
    "Use a Mac with the Apple developer tools.",
  );
  verifyMac(pkg, profile, execute);
}

async function fingerprint(file) {
  const hash = crypto.createHash("sha256");
  for await (const chunk of fs.createReadStream(file)) hash.update(chunk);
  return hash.digest("hex");
}

async function pack(
  pkg,
  profile,
  out,
  platform = process.platform,
  execute = run,
) {
  let contents, refusal;
  try {
    contents = await check(pkg, profile, platform, execute);
  } catch (error) {
    if (!(error instanceof GatekeeperRefusal)) throw error;
    refusal = error;
  }
  const shop = profile.shop;
  const file = shop === "win" ? "package.msix" : "package.zip";
  const target = path.resolve(out, file);
  const relative = path.relative(path.resolve(profile.source), target);
  requireFact(
    relative.startsWith(".." + path.sep) || path.isAbsolute(relative),
    "Choose an output directory outside the staged application.",
  );
  if (refusal) {
    const evidence = await report(
      pkg,
      profile,
      refusal.executable,
      refusal.passed,
      "gatekeeper_refused",
    );
    fs.mkdirSync(out);
    writeReport(out, "refusal.json", evidence);
    throw refusal;
  }
  fs.mkdirSync(out);
  if (shop === "win") {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "store-msix-"));
    try {
      fs.cpSync(profile.source, path.join(dir, "app"), {
        recursive: true,
        filter: (src) => {
          requireFact(
            !fs.lstatSync(src).isSymbolicLink(),
            "Remove links from the Windows payload.",
          );
          return true;
        },
      });
      fs.mkdirSync(path.join(dir, "Assets"));
      for (const logo of Object.keys(logos))
        fs.copyFileSync(
          path.join(profile.assets, logo),
          path.join(dir, "Assets", logo),
        );
      fs.writeFileSync(path.join(dir, "AppxManifest.xml"), contents);
      execute("MakeAppx.exe", ["pack", "/d", dir, "/p", target]);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  } else {
    execute("/usr/bin/ditto", [
      "-c",
      "-k",
      "--sequesterRsrc",
      "--keepParent",
      path.resolve(profile.source),
      target,
    ]);
  }
  const receipt = await report(
    pkg,
    profile,
    target,
    checks[shop],
    "local_only",
  );
  writeReport(out, "receipt.json", receipt);
  return receipt;
}

async function report(pkg, profile, target, passed, status) {
  const { shop } = profile;
  const bytes = fs.statSync(target).size;
  requireFact(bytes > 0, "Empty package.");
  return {
    schema,
    app: pkg.vrooliScenario,
    shop,
    version: pkg.version,
    file: status === "local_only" ? path.basename(target) : "main-executable",
    bytes,
    sha256: await fingerprint(target),
    identity: shop === "win" ? profile.identity : pkg.build.appId,
    architecture: shop === "win" ? "x64" : "arm64",
    checks: passed,
    status,
    created_at: new Date().toISOString(),
  };
}

function writeReport(out, name, receipt) {
  fs.writeFileSync(
    path.join(out, name),
    JSON.stringify(receipt, null, 2) + "\n",
    { flag: "wx" },
  );
}

async function verify(pkg, directory) {
  const receipt = JSON.parse(
    fs.readFileSync(path.join(directory, "receipt.json"), "utf8"),
  );
  requireFact(
    receipt.schema === schema &&
      receipt.status === "local_only" &&
      receipt.app === pkg.vrooliScenario &&
      receipt.version === pkg.version &&
      receipt.architecture === (receipt.shop === "win" ? "x64" : "arm64") &&
      (receipt.shop === "win"
        ? /^[A-Za-z0-9.-]{3,50}$/.test(receipt.identity)
        : receipt.identity === pkg.build.appId) &&
      ["win", "mac"].includes(receipt.shop) &&
      receipt.file ===
        (receipt.shop === "win" ? "package.msix" : "package.zip") &&
      JSON.stringify(receipt.checks) === JSON.stringify(checks[receipt.shop]),
    "Receipt does not match this project.",
  );
  const file = path.join(directory, receipt.file);
  requireFact(
    receipt.bytes > 0 &&
      fs.statSync(file).size === receipt.bytes &&
      (await fingerprint(file)) === receipt.sha256,
    "Package bytes have changed.",
  );
  return receipt;
}

async function main([action, input, out]) {
  const pkg = require("../package.json");
  if (action === "verify") return verify(pkg, input);
  const profile = JSON.parse(fs.readFileSync(input, "utf8"));
  if (action === "pack") return pack(pkg, profile, out);
  requireFact(action === "check", "Expected check, pack or verify.");
  await check(pkg, profile);
  return { status: "inputs_checked", shop: profile.shop };
}

if (require.main === module)
  main(process.argv.slice(2))
    .then((result) => console.log(JSON.stringify(result)))
    .catch((error) => {
      console.error(
        JSON.stringify({
          status: "blocked",
          reason: error.code
            ? "Check the staged application and store inputs."
            : error.message,
        }),
      );
      process.exitCode = 1;
    });
module.exports = { check, pack, verify, fingerprint };
