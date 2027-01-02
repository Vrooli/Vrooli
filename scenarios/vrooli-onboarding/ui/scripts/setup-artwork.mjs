#!/usr/bin/env node
/**
 * Build the Windows installer sidebar from scenario UI code.
 *
 * The scene is drawn by the workspace's @vrooli/house-world package in a local,
 * offline Chromium page. The wordmark, type, gradient and copy are plain HTML
 * and CSS served from this process only. The customer name comes from
 * ui/desktop/desktop.json; nothing in the artwork hardcodes a product name.
 * The original Vrooli constellation mark is read from the UI icon module.
 *
 * Requirements (existing host tools, no added packages): Node 20+, a Chromium
 * binary (CHROME_PATH, google-chrome, chromium or chromium-browser), and ffmpeg
 * for the PNG -> 24-bit BMP conversion.
 */
import { spawn } from "node:child_process";
import { chmod, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { existsSync } from "node:fs";
import http from "node:http";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const SCRIPT_DIR = path.dirname(fileURLToPath(import.meta.url));
const UI_DIR = path.resolve(SCRIPT_DIR, "..");

export const SIZE = Object.freeze({ width: 164, height: 314 });
export const SCALE = 2;
export const DEFAULT_MANIFEST = path.join(UI_DIR, "desktop", "desktop.json");
export const DEFAULT_ASSET = path.join(UI_DIR, "desktop", "installerSidebar.bmp");
export const FONT_FILE = path.join(UI_DIR, "src", "fonts", "national-park.woff2");
export const ICONS_FILE = path.join(UI_DIR, "src", "components", "pieces", "icons.tsx");

/**
 * Both variants stay inside approved design B: same night house on the hills,
 * same palette, type, mark and copy. "faithful" is the approved full-height
 * crop used for the installer asset. "framed" reserves the copy band and the
 * footing for the house so the path is never cropped.
 */
export const VARIANTS = Object.freeze({
  faithful: Object.freeze({
    label: "B · faithful crop",
    panel: Object.freeze({ left: 0, top: 0, bottom: 0 }),
  }),
  framed: Object.freeze({
    label: "B · framed for the copy",
    panel: Object.freeze({ left: 0, top: 96, bottom: 24 }),
  }),
});

/** Radii used by approved design B's compact 20px wordmark layout. */
const MARK_RADII = Object.freeze([11, 9, 10, 8, 9]);
const MAX_DISPLAY_NAME = 64;

const HOUSE_WORLD_ENTRY = fileURLToPath(import.meta.resolve("@vrooli/house-world"));
const HOUSE_WORLD_DIST = path.dirname(HOUSE_WORLD_ENTRY);

export function validateDisplayName(value) {
  if (typeof value !== "string") throw new Error("desktop.json display_name must be a string");
  const trimmed = value.trim();
  if (!trimmed) throw new Error("desktop.json display_name must not be blank");
  if ([...trimmed].length > MAX_DISPLAY_NAME) {
    throw new Error(`desktop.json display_name must be at most ${MAX_DISPLAY_NAME} characters`);
  }
  if ([...trimmed].some((character) => {
    const code = character.codePointAt(0) ?? 0;
    return code < 0x20 || (code >= 0x7f && code <= 0x9f);
  }) || /["\\{}]/.test(trimmed)) {
    throw new Error("desktop.json display_name must be a single line without quotes, backslashes or braces");
  }
  return trimmed;
}

export async function readDisplayName(manifestPath = DEFAULT_MANIFEST) {
  const raw = await readFile(manifestPath, "utf8");
  let manifest;
  try {
    manifest = JSON.parse(raw);
  } catch (error) {
    throw new Error(`${manifestPath}: invalid JSON (${error.message})`);
  }
  if (!manifest || typeof manifest !== "object" || Array.isArray(manifest)) {
    throw new Error(`${manifestPath}: expected a JSON object`);
  }
  if (manifest.schema_version !== 1) {
    throw new Error(`${manifestPath}: schema_version must be 1`);
  }
  return validateDisplayName(manifest.display_name);
}

/**
 * Read the original Vrooli constellation mark from the UI icon module.
 * The mark's path and star centres are the source; design B's compact radii
 * and viewBox keep the approved 14x20 wordmark proportion.
 */
export async function readLogoMark(iconsPath = ICONS_FILE) {
  const source = await readFile(iconsPath, "utf8");
  const start = source.indexOf("export const Constellation");
  if (start < 0) throw new Error(`${iconsPath}: Constellation component not found`);
  const block = source.slice(start, source.indexOf(");", start) + 2);
  const pathMatch = block.match(/<path\s+d="([^"]+)"/);
  const starsBlock = source.slice(source.indexOf("const STARS"), start);
  const stars = [...starsBlock.matchAll(/\{\s*x:\s*(-?[\d.]+),\s*y:\s*(-?[\d.]+),\s*r:\s*(-?[\d.]+)\s*\}/g)]
    .map((match) => ({ x: Number(match[1]), y: Number(match[2]) }));
  if (!pathMatch || stars.length !== MARK_RADII.length) {
    throw new Error(`${iconsPath}: could not read the Constellation path and five stars`);
  }
  const circles = stars.map(({ x, y }, index) =>
    `<circle${x === 0 ? "" : ` cx="${x}"`}${y === 0 ? "" : ` cy="${y}"`} r="${MARK_RADII[index]}"/>`,
  ).join("");
  return {
    path: pathMatch[1],
    stars,
    markup: `<svg width="14" height="20" viewBox="-38 -110 76 128" aria-hidden="true"><g fill="#fff" stroke="#fff" stroke-width="2"><path d="${pathMatch[1]}" fill="none" stroke-width="6"/>${circles}</g></svg>`,
  };
}

function escapeHtml(value) {
  return value.replace(/[&<>"']/g, (character) => ({
    "&": "&amp;",
    "<": "&lt;",
    ">": "&gt;",
    '"': "&quot;",
    "'": "&#39;",
  })[character]);
}

function assertVariant(variant) {
  if (!Object.hasOwn(VARIANTS, variant)) {
    throw new Error(`unknown variant "${variant}" (expected ${Object.keys(VARIANTS).join(" or ")})`);
  }
}

export function buildArtworkHtml({ displayName, fontBase64, logoMarkup, variant = "faithful" }) {
  assertVariant(variant);
  const name = validateDisplayName(displayName);
  if (!fontBase64) throw new Error("font data is required");
  if (!logoMarkup) throw new Error("logo markup is required");
  const css = [
    `@font-face{font-family:Park;src:url(data:font/woff2;base64,${fontBase64}) format('woff2');font-weight:200 800;font-display:block}`,
    `html,body{margin:0;width:${SIZE.width}px;height:${SIZE.height}px;overflow:hidden;background:#17132f}`,
    `canvas{display:block;width:${SIZE.width}px;height:${SIZE.height}px}`,
    `aside{font:14px/1.0 Park;position:absolute;inset:0;z-index:2;color:white;padding:17px 14px;background:linear-gradient(#0f1239be,#1c173e29 47%, transparent 66%);}`,
    `.mark{display:flex;align-items:center;gap:5px;font-weight:660;letter-spacing:-.015em}`,
    `svg{height:20px;width:14px;flex:none}`,
    `h2{font-size:21px;line-height:1.05;letter-spacing:-.025em;margin:14px 0 8px;font-weight:720;color:#fff9ee}`,
    `span{color:#ffcf70;font-size:11px;font-weight:680}`,
  ].join("\n");
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'self'; font-src data:; img-src data: blob:; connect-src 'none'; base-uri 'none'; form-action 'none'">
<link rel="icon" href="data:,">
<title>Installer sidebar artwork</title>
<style>${css}</style>
</head>
<body>
<canvas width="${SIZE.width * SCALE}" height="${SIZE.height * SCALE}"></canvas>
<aside>
<div class="mark">${logoMarkup} Vrooli</div>
<h2>${escapeHtml(name)}</h2>
<span>Windows desktop</span>
</aside>
<script type="module" src="/scene.js"></script>
</body>
</html>
`;
}

export function buildSceneScript(variant = "faithful") {
  assertVariant(variant);
  const panel = VARIANTS[variant].panel;
  return `import { createWorld } from "/index.js";
const world = createWorld(document.querySelector("canvas"), {
  panel: ${JSON.stringify(panel)},
  allowSoftware3D: true,
});
world.setReducedMotion(true);
world.setHouse({
  shape: "house",
  world: { house: "town", place: "hills", light: "night" },
  rooms: [],
  parts: [],
  islands: [],
  closed: true,
});
world.look({ at: "front" });
`;
}

function findExecutable(envName, candidates) {
  const configured = process.env[envName]?.trim();
  if (configured) {
    if (existsSync(configured)) return configured;
    throw new Error(`${envName}=${configured} does not exist`);
  }
  const search = (process.env.PATH ?? "").split(path.delimiter).filter(Boolean);
  for (const candidate of candidates) {
    if (candidate.includes(path.sep)) {
      if (existsSync(candidate)) return candidate;
      continue;
    }
    for (const directory of search) {
      const found = path.join(directory, candidate);
      if (existsSync(found)) return found;
    }
  }
  throw new Error(`${envName} is not set and none of ${candidates.join(", ")} was found in PATH`);
}

function run(command, args, { timeout = 30_000, cwd } = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { cwd, stdio: ["ignore", "pipe", "pipe"] });
    let stdout = "";
    let stderr = "";
    const timer = setTimeout(() => {
      child.kill("SIGKILL");
      reject(new Error(`${command} timed out after ${timeout}ms`));
    }, timeout);
    child.stdout.on("data", (chunk) => {
      if (stdout.length < 64_000) stdout += chunk;
    });
    child.stderr.on("data", (chunk) => {
      if (stderr.length < 64_000) stderr += chunk;
    });
    child.on("error", (error) => {
      clearTimeout(timer);
      reject(error);
    });
    child.on("close", (code, signal) => {
      clearTimeout(timer);
      if (code === 0) resolve({ stdout, stderr });
      else reject(new Error(`${command} exited with ${code ?? signal}\n${stderr.slice(-4000)}`));
    });
  });
}

function contentType(fileName) {
  if (fileName.endsWith(".js")) return "text/javascript; charset=utf-8";
  if (fileName.endsWith(".json")) return "application/json; charset=utf-8";
  if (fileName.endsWith(".css")) return "text/css; charset=utf-8";
  return "application/octet-stream";
}

/** Serve only the generated page, scene module and house-world dist files. */
export function startArtworkServer({ html, sceneScript, distDir = HOUSE_WORLD_DIST }) {
  const root = path.resolve(distDir);
  const requests = [];
  const server = http.createServer(async (request, response) => {
    const pathname = new URL(request.url ?? "/", "http://127.0.0.1").pathname;
    requests.push(pathname);
    if (request.method !== "GET" && request.method !== "HEAD") {
      response.writeHead(405).end();
      return;
    }
    if (pathname === "/favicon.ico") {
      response.writeHead(204).end();
      return;
    }
    if (pathname === "/") {
      response.writeHead(200, { "content-type": "text/html; charset=utf-8", "cache-control": "no-store" });
      response.end(request.method === "HEAD" ? undefined : html);
      return;
    }
    if (pathname === "/scene.js") {
      response.writeHead(200, { "content-type": "text/javascript; charset=utf-8", "cache-control": "no-store" });
      response.end(request.method === "HEAD" ? undefined : sceneScript);
      return;
    }
    const target = path.resolve(root, `.${pathname}`);
    if (!target.startsWith(`${root}${path.sep}`)) {
      response.writeHead(403).end();
      return;
    }
    try {
      const data = await readFile(target);
      response.writeHead(200, { "content-type": contentType(target), "cache-control": "no-store" });
      response.end(request.method === "HEAD" ? undefined : data);
    } catch {
      response.writeHead(404).end();
    }
  });
  return new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const address = server.address();
      if (!address || typeof address === "string") {
        server.close();
        reject(new Error("artwork server did not bind a TCP port"));
        return;
      }
      resolve({
        url: `http://127.0.0.1:${address.port}/`,
        requests,
        close: () => new Promise((done) => server.close(() => done())),
      });
    });
  });
}

function browserArgs(profileDir, screenshotPath) {
  return [
    "--headless",
    "--no-sandbox",
    "--disable-gpu-sandbox",
    "--user-data-dir=" + profileDir,
    "--use-angle=swiftshader",
    "--enable-unsafe-swiftshader",
    "--hide-scrollbars",
    `--force-device-scale-factor=${SCALE}`,
    `--window-size=${SIZE.width},${SIZE.height}`,
    "--virtual-time-budget=2500",
    "--disable-background-networking",
    "--disable-component-update",
    "--disable-sync",
    "--disable-default-apps",
    "--disable-extensions",
    "--no-first-run",
    "--no-default-browser-check",
    "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1",
    `--screenshot=${screenshotPath}`,
  ];
}

/** Read the BMP header so callers can reject a resized or non-24-bit asset. */
export function inspectBmp(buffer) {
  if (!Buffer.isBuffer(buffer) || buffer.length < 54) throw new Error("BMP is too short");
  if (buffer.toString("ascii", 0, 2) !== "BM") throw new Error("BMP signature is missing");
  const fileSize = buffer.readUInt32LE(2);
  const offset = buffer.readUInt32LE(10);
  const dibSize = buffer.readUInt32LE(14);
  const width = buffer.readInt32LE(18);
  const height = buffer.readInt32LE(22);
  const planes = buffer.readUInt16LE(26);
  const bits = buffer.readUInt16LE(28);
  const compression = buffer.readUInt32LE(30);
  const imageSize = buffer.readUInt32LE(34);
  const rowStride = Math.ceil((width * bits) / 32) * 4;
  if (dibSize !== 40) throw new Error(`unexpected DIB header size ${dibSize}`);
  if (planes !== 1) throw new Error(`unexpected BMP plane count ${planes}`);
  if (bits !== 24) throw new Error(`expected 24-bit BMP, got ${bits}-bit`);
  if (compression !== 0) throw new Error(`expected uncompressed BMP, got compression ${compression}`);
  if (width !== SIZE.width || height !== SIZE.height) {
    throw new Error(`expected ${SIZE.width}x${SIZE.height}, got ${width}x${height}`);
  }
  if (offset !== 54) throw new Error(`unexpected pixel offset ${offset}`);
  if (imageSize !== rowStride * Math.abs(height)) throw new Error(`unexpected image size ${imageSize}`);
  if (fileSize !== buffer.length || fileSize !== offset + imageSize) {
    throw new Error(`BMP file size ${buffer.length} does not match header ${fileSize}`);
  }
  return { width, height, bits, compression, offset, imageSize, rowStride, fileSize };
}

/** Decode a bottom-up 24-bit BMP into a function returning [r, g, b]. */
export function decodeBmp(buffer) {
  const header = inspectBmp(buffer);
  const pixel = (x, y) => {
    if (!Number.isInteger(x) || !Number.isInteger(y) || x < 0 || y < 0 || x >= header.width || y >= header.height) {
      throw new Error(`pixel out of range: (${x}, ${y})`);
    }
    const row = header.height - 1 - y;
    const offset = header.offset + row * header.rowStride + x * 3;
    return [buffer[offset + 2], buffer[offset + 1], buffer[offset]];
  };
  return { ...header, pixel };
}

async function renderPng({ manifestPath = DEFAULT_MANIFEST, variant = "faithful", chromePath } = {}) {
  assertVariant(variant);
  const [displayName, logo, font] = await Promise.all([
    readDisplayName(manifestPath),
    readLogoMark(),
    readFile(FONT_FILE),
  ]);
  const html = buildArtworkHtml({
    displayName,
    fontBase64: font.toString("base64"),
    logoMarkup: logo.markup,
    variant,
  });
  const sceneScript = buildSceneScript(variant);
  const work = await mkdtemp(path.join(tmpdir(), "vrooli-setup-artwork-"));
  const profile = path.join(work, "profile");
  const screenshot = path.join(work, "sidebar.png");
  const server = await startArtworkServer({ html, sceneScript });
  try {
    const chrome = chromePath ?? findExecutable("CHROME_PATH", [
      "google-chrome",
      "google-chrome-stable",
      "chromium",
      "chromium-browser",
    ]);
    await run(chrome, [...browserArgs(profile, screenshot), server.url], { timeout: 30_000, cwd: work });
    const png = await readFile(screenshot);
    // The browser was pinned to 2x; guard against a silent viewport change.
    if (png.readUInt32BE(16) !== SIZE.width * SCALE || png.readUInt32BE(20) !== SIZE.height * SCALE) {
      throw new Error("browser screenshot did not have the expected 2x native dimensions");
    }
    return { png, displayName, variant, requests: server.requests };
  } finally {
    await server.close();
    await rm(work, { recursive: true, force: true });
  }
}

async function pngToBmp(png, ffmpegPath) {
  const work = await mkdtemp(path.join(tmpdir(), "vrooli-setup-bmp-"));
  const input = path.join(work, "sidebar.png");
  const output = path.join(work, "sidebar.bmp");
  try {
    await writeFile(input, png);
    const ffmpeg = ffmpegPath ?? findExecutable("FFMPEG", ["ffmpeg"]);
    await run(ffmpeg, [
      "-y",
      "-nostdin",
      "-loglevel", "error",
      "-i", input,
      "-vf", `scale=${SIZE.width}:${SIZE.height}:flags=lanczos`,
      "-pix_fmt", "bgr24",
      "-frames:v", "1",
      output,
    ], { timeout: 30_000, cwd: work });
    const bmp = await readFile(output);
    inspectBmp(bmp);
    return bmp;
  } finally {
    await rm(work, { recursive: true, force: true });
  }
}

/**
 * Render a variant. Returns { png, bmp, displayName, variant, requests }.
 * Nothing is written to the output path here; callers choose how to persist.
 */
export async function renderArtwork({ manifestPath = DEFAULT_MANIFEST, variant = "faithful", chromePath, ffmpegPath } = {}) {
  const rendered = await renderPng({ manifestPath, variant, chromePath });
  return { ...rendered, bmp: await pngToBmp(rendered.png, ffmpegPath) };
}

export async function checkArtwork({ manifestPath = DEFAULT_MANIFEST, assetPath = DEFAULT_ASSET, chromePath, ffmpegPath } = {}) {
  const rendered = await renderArtwork({ manifestPath, variant: "faithful", chromePath, ffmpegPath });
  const committed = await readFile(assetPath);
  inspectBmp(committed);
  if (!rendered.bmp.equals(committed)) {
    const a = inspectBmp(committed);
    const b = inspectBmp(rendered.bmp);
    let first = -1;
    const limit = Math.min(rendered.bmp.length, committed.length);
    for (let index = 0; index < limit; index += 1) {
      if (rendered.bmp[index] !== committed[index]) {
        first = index;
        break;
      }
    }
    throw new Error(
      `${assetPath} does not match the deterministic offline render`
      + ` (committed ${committed.length} bytes/${a.width}x${a.height}/${a.bits}-bit,`
      + ` rendered ${rendered.bmp.length} bytes/${b.width}x${b.height}/${b.bits}-bit,`
      + ` first difference at byte ${first})`,
    );
  }
  return { assetPath, displayName: rendered.displayName, bytes: committed.length, ...inspectBmp(committed) };
}

function usage() {
  return `Usage: node scripts/setup-artwork.mjs [options]

Options:
  --variant faithful|framed   Layout variant (default: faithful, approved B)
  --out <path>                Output path; .png writes the 2x browser preview,
                              .bmp (or no suffix) writes the 164x314 24-bit asset
  --manifest <path>           desktop.json to read display_name from
                              (default: desktop/desktop.json)
  --check                     Render offline and verify the committed asset
                              matches byte-for-byte; writes nothing
  --help                      Show this help
`;
}

function parseArgs(argv) {
  const options = { variant: "faithful", out: DEFAULT_ASSET, manifest: DEFAULT_MANIFEST, check: false };
  for (let index = 0; index < argv.length; index += 1) {
    const arg = argv[index];
    if (arg === "--help" || arg === "-h") {
      options.help = true;
    } else if (arg === "--check") {
      options.check = true;
    } else if (arg === "--variant") {
      options.variant = argv[++index];
      if (!options.variant) throw new Error("--variant needs faithful or framed");
    } else if (arg === "--out") {
      options.out = path.resolve(argv[++index] ?? "");
      if (!argv[index]) throw new Error("--out needs a path");
    } else if (arg === "--manifest") {
      options.manifest = path.resolve(argv[++index] ?? "");
      if (!argv[index]) throw new Error("--manifest needs a path");
    } else {
      throw new Error(`unknown option ${arg}`);
    }
  }
  return options;
}

async function main() {
  const options = parseArgs(process.argv.slice(2));
  if (options.help) {
    process.stdout.write(usage());
    return;
  }
  if (options.check) {
    const result = await checkArtwork({ manifestPath: options.manifest, assetPath: options.out });
    process.stdout.write(
      `Setup artwork matches ${result.assetPath}: ${result.width}x${result.height} ${result.bits}-bit BMP, `
      + `${result.bytes} bytes, display name "${result.displayName}".\n`,
    );
    return;
  }
  assertVariant(options.variant);
  const rendered = await renderArtwork({ manifestPath: options.manifest, variant: options.variant });
  if (options.out.toLowerCase().endsWith(".png")) {
    await writeFile(options.out, rendered.png);
    await chmod(options.out, 0o644);
    process.stdout.write(`Wrote ${options.out} (${SIZE.width * SCALE}x${SIZE.height * SCALE} preview, "${rendered.displayName}").\n`);
    return;
  }
  await writeFile(options.out, rendered.bmp);
  await chmod(options.out, 0o644);
  process.stdout.write(
    `Wrote ${options.out}: ${SIZE.width}x${SIZE.height} 24-bit BMP, ${rendered.bmp.length} bytes, `
    + `variant ${rendered.variant}, display name "${rendered.displayName}".\n`,
  );
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch((error) => {
    process.stderr.write(`${error.message}\n`);
    process.exitCode = 1;
  });
}
