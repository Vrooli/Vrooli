import { existsSync } from "node:fs";
import { createHash } from "node:crypto";
import { mkdir, open, readFile, rename, unlink, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { parseArgs } from "node:util";

// Secrets Manager owns app-specific files. Materialize only the allowlisted
// template shell, with local branding substitutions for the splash screen.
export const ROOT_TEMPLATE_FILES = new Set([
  "scripts/post-build-windows.js",
  "scripts/setup-dmg-license.js",
  "tsconfig.json",
]);

export const TEMPLATE_FILES = Object.freeze([
  "auth/adapters.ts",
  "auth/desktop-link.ts",
  "auth/local-identity-proof.test.ts",
  "auth/local-identity-proof.ts",
  "auth/loopback-authorization.ts",
  "auth/session-storage.ts",
  "auth/session-types.ts",
  "auth/website-session.ts",
  "bundle/index.ts",
  "bundle/types.ts",
  "bundle/validator.ts",
  "ipc/desktop-handlers.ts",
  "ipc/index.ts",
  "native/activation-owner.ts",
  "native/menus.ts",
  "native/presentation.ts",
  "preload.ts",
  "runtime/bundled-environment.ts",
  "runtime/bundled-startup.ts",
  "runtime/control-client.ts",
  "runtime/diagnostics-dialog.ts",
  "runtime/exit-tracker.ts",
  "runtime/index.ts",
  "runtime/launch-helpers.ts",
  "runtime/local-vrooli-bootstrap.ts",
  "runtime/process-lifetime.ts",
  "runtime/required-secrets.ts",
  "runtime/secure-custom-scheme.ts",
  "runtime/secret-prompt.ts",
  "runtime/service-ports.ts",
  "runtime/smoke-probe.ts",
  "runtime/types.ts",
  "runtime/v8-cache-options.ts",
  "runtime/validation-context.ts",
  "splash-preload.ts",
  "splash/index.ts",
  "splash/manager.ts",
  "splash/server-readiness.ts",
  "splash/types.ts",
  "storage/app-storage.ts",
  "storage/desktop-updater.ts",
  "storage/update-apply.ts",
  "storage/index.ts",
  "storage/types.ts",
  "storage/update-recovery.ts",
  "storage/update-receipt.ts",
  "telemetry/index.ts",
  "telemetry/packaged-launch.ts",
  "telemetry/profiling.ts",
  "telemetry/recorder.ts",
  "telemetry/types.ts",
  "telemetry/uploader.ts",
  "window-state/display.ts",
  "window-state/index.ts",
  "window-state/manager.ts",
  "window-state/storage.test.ts",
  "window-state/storage.ts",
  "window-state/types.ts",
  "window-state/validator.ts",
  "splash.html",
  ...ROOT_TEMPLATE_FILES,
]);

const scriptRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repoRelativeTemplate = path.join("scenarios", "scenario-to-desktop", "templates", "vanilla");
const receiptName = ".generated-template-receipt.json";
const lockName = ".generated-template-receipt.lock";

function escapeSplashText(value) {
  return value.replace(/[&<>"']/g, (character) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  })[character]);
}

async function renderSplash(bytes) {
  const metadata = JSON.parse(await readFile(path.join(scriptRoot, "package.json"), "utf8"));
  const values = {
    APP_DISPLAY_NAME: escapeSplashText(metadata.build.productName),
    APP_DESCRIPTION: escapeSplashText(metadata.description),
    APP_ICON_PATH: "assets/icon.png",
    SPLASH_BACKGROUND_START: "#1a1a1a",
    SPLASH_BACKGROUND_END: "#2d2d2d",
    SPLASH_TEXT_COLOR: "#ffffff",
    SPLASH_ACCENT_COLOR: "#00d4ff",
  };
  return Buffer.from(bytes.toString("utf8").replace(/\{\{([A-Z][A-Z0-9_]*)\}\}/g, (_, name) => {
    if (!Object.hasOwn(values, name)) {
      throw new Error(`unknown splash template placeholder: ${name}`);
    }
    return values[name];
  }));
}

function renderPreload(bytes) {
  // Electron's sandbox loads one preload script. The full desktop shell has
  // account-link, credit and component handlers that this app does not register.
  const values = {
    ENABLE_SYSTEM_TRAY: "true",
    ENABLE_AUTO_UPDATER: "true",
    NATIVE_EXTENSION_CONFIG: "null",
  };
  const source = bytes.toString("utf8")
    .replace(/^\/\/ BEGIN FULL DESKTOP BRIDGE\n[\s\S]*?^\/\/ END FULL DESKTOP BRIDGE\n/gm, "")
    .replaceAll("installationId?: string;", "installationId: string;")
    .replace("}) => Promise<DesktopLinkStatus>;", "}) => Promise<void>;");
  if (source.includes("FULL DESKTOP BRIDGE") || source.includes("DesktopLinkStatus")) {
    throw new Error("could not render the Secrets Manager preload capability profile");
  }
  return Buffer.from(source.replace(/\{\{([A-Z][A-Z0-9_]*)\}\}/g, (_, name) => {
    if (!Object.hasOwn(values, name)) {
      throw new Error(`unknown preload template placeholder: ${name}`);
    }
    return values[name];
  }));
}

function isWithin(root, candidate) {
  const relative = path.relative(root, candidate);
  return relative === "" || (relative && !relative.startsWith("..") && !path.isAbsolute(relative));
}

function candidateTemplateRoots(start) {
  const roots = [];
  let current = path.resolve(start);
  while (true) {
    roots.push(path.join(current, repoRelativeTemplate));
    const parent = path.dirname(current);
    if (parent === current) break;
    current = parent;
  }
  return roots;
}

function digest(bytes) {
  return createHash("sha256").update(bytes).digest("hex");
}

async function readReceipt(target) {
  const receiptPath = path.join(target, receiptName);
  if (!existsSync(receiptPath)) return { path: receiptPath, files: {}, pending: {} };
  let parsed;
  try {
    parsed = JSON.parse(await readFile(receiptPath, "utf8"));
  } catch (error) {
    throw new Error(`invalid generated template receipt at ${receiptPath}: ${error.message}`);
  }
  if (
    parsed?.schema !== 1 ||
    !parsed.files ||
    typeof parsed.files !== "object" ||
    (parsed.pending !== undefined && (!parsed.pending || typeof parsed.pending !== "object"))
  ) {
    throw new Error(`invalid generated template receipt at ${receiptPath}: expected schema 1 and files`);
  }
  return { path: receiptPath, files: parsed.files, pending: parsed.pending || {} };
}

async function writeReceipt(receiptPath, files, pending = {}) {
  const temporaryPath = `${receiptPath}.tmp-${process.pid}`;
  const receipt = { schema: 1, files };
  if (Object.keys(pending).length > 0) receipt.pending = pending;
  await writeFile(
    temporaryPath,
    `${JSON.stringify(receipt, null, 2)}\n`,
    { mode: 0o644 },
  );
  await rename(temporaryPath, receiptPath);
}

async function acquireLock(target) {
  const lockPath = path.join(target, lockName);
  let handle;
  try {
    handle = await open(lockPath, "wx");
  } catch (error) {
    if (error.code === "EEXIST") {
      let owner;
      try {
        owner = JSON.parse(await readFile(lockPath, "utf8"));
      } catch {
        throw new Error(`template materialization lock is present and cannot be inspected: ${lockPath}`);
      }
      const ownerDescription = Number.isInteger(owner?.pid) ? `PID ${owner.pid}` : "unknown owner";
      throw new Error(
        `template materialization lock exists (${ownerDescription}): ${lockPath}; ` +
          "confirm no materializer process is active, then remove the lock manually and retry",
      );
    }
    throw error;
  }
  try {
    await handle.writeFile(`${JSON.stringify({ pid: process.pid, startedAt: new Date().toISOString() })}\n`);
  } catch (error) {
    await handle.close().catch(() => {});
    await unlink(lockPath).catch(() => {});
    throw error;
  }
  return async () => {
    await handle.close();
    await unlink(lockPath).catch((error) => {
      if (error.code !== "ENOENT") throw error;
    });
  };
}

async function writeMaterializedFile(targetPath, bytes) {
  const temporaryPath = `${targetPath}.tmp-${process.pid}`;
  await writeFile(temporaryPath, bytes, { mode: 0o644 });
  await rename(temporaryPath, targetPath);
}

export function resolveTemplateRoot({ templateRoot, start = scriptRoot } = {}) {
  const explicit = templateRoot || process.env.VROOLI_SCENARIO_TO_DESKTOP_TEMPLATE_ROOT;
  const candidates = explicit ? [path.resolve(explicit)] : candidateTemplateRoots(start);
  const found = candidates.find((candidate) => existsSync(path.join(candidate, "main.ts")));
  if (!found) {
    throw new Error(
      `scenario-to-desktop vanilla template not found; checked ${candidates.join(", ")}`,
    );
  }
  return found;
}

export async function materializeTemplate({
  targetRoot = scriptRoot,
  templateRoot,
  checkOnly = false,
} = {}) {
  const target = path.resolve(targetRoot);
  const source = resolveTemplateRoot({ templateRoot, start: target });
  const sourceRoot = path.resolve(source);
  await mkdir(target, { recursive: true });
  const releaseLock = await acquireLock(target);
  try {
    const receipt = await readReceipt(target);
    const targetSourceRoot = path.resolve(target, "src");
    const planned = [];
    const nextReceipt = {};

    // Read and validate the complete allowlist before changing any target file.
    for (const relativePath of TEMPLATE_FILES) {
      const sourcePath = path.resolve(sourceRoot, relativePath);
      const destinationRoot = ROOT_TEMPLATE_FILES.has(relativePath) ? target : targetSourceRoot;
      const targetPath = path.resolve(destinationRoot, relativePath);
      const targetLabel = path.relative(target, targetPath);
      if (!isWithin(sourceRoot, sourcePath) || !isWithin(destinationRoot, targetPath)) {
        throw new Error(`template materialization path escaped its allowlist: ${relativePath}`);
      }
      if (!existsSync(sourcePath)) {
        throw new Error(`allowlisted template file is missing: ${relativePath}`);
      }

      const templateBytes = await readFile(sourcePath);
      let sourceBytes = templateBytes;
      if (relativePath === "splash.html") sourceBytes = await renderSplash(templateBytes);
      if (relativePath === "preload.ts") sourceBytes = renderPreload(templateBytes);
      const sourceHash = digest(sourceBytes);
      nextReceipt[relativePath] = sourceHash;
      const pending = receipt.pending[relativePath];
      const acceptedHashes = new Set([
        receipt.files[relativePath],
        pending?.from,
        pending?.to,
      ].filter(Boolean));

      if (existsSync(targetPath)) {
        const targetBytes = await readFile(targetPath);
        const targetHash = digest(targetBytes);
        if (!targetBytes.equals(sourceBytes)) {
          if (!acceptedHashes.has(targetHash)) {
            throw new Error(`refusing to overwrite app-owned Electron source: ${targetLabel}`);
          }
          if (checkOnly) {
            throw new Error(`generated Electron source is stale: ${targetLabel}`);
          }
          planned.push({ relativePath, targetPath, sourceBytes, sourceHash, fromHash: targetHash, action: "updated" });
        }
      } else {
        if (checkOnly) {
          throw new Error(`materialized template file is missing: ${targetLabel}`);
        }
        planned.push({ relativePath, targetPath, sourceBytes, sourceHash, fromHash: null, action: "created" });
      }
    }

    if (checkOnly) {
      return {
        sourceRoot,
        targetRoot: target,
        receiptPath: receipt.path,
        results: TEMPLATE_FILES.map((relativePath) => ({ relativePath, action: "unchanged" })),
      };
    }

    const pending = Object.fromEntries(
      planned.map(({ relativePath, sourceHash, fromHash }) => [relativePath, {
        from: fromHash,
        to: sourceHash,
      }]),
    );
    if (planned.length > 0) await writeReceipt(receipt.path, receipt.files, pending);
    for (const item of planned) {
      await mkdir(path.dirname(item.targetPath), { recursive: true });
      await writeMaterializedFile(item.targetPath, item.sourceBytes);
    }
    await writeReceipt(receipt.path, nextReceipt);

    const plannedByPath = new Map(planned.map((item) => [item.relativePath, item.action]));
    return {
      sourceRoot,
      targetRoot: target,
      receiptPath: receipt.path,
      results: TEMPLATE_FILES.map((relativePath) => ({
        relativePath,
        action: plannedByPath.get(relativePath) || "unchanged",
      })),
    };
  } finally {
    await releaseLock();
  }
}

async function main() {
  const { values } = parseArgs({
    options: {
      check: { type: "boolean" },
      help: { type: "boolean", short: "h" },
    },
  });
  if (values.help) {
    console.log("Usage: node scripts/materialize-template.mjs [--check] [--help]");
    console.log("Without options, refresh the generated Electron files. Use --check to verify their content.");
    return;
  }
  const result = await materializeTemplate({ checkOnly: values.check });
  const created = result.results.filter(({ action }) => action === "created").length;
  const updated = result.results.filter(({ action }) => action === "updated").length;
  console.log(
    `${values.check ? "Checked" : "Materialized"} ${result.results.length} canonical Electron template files` +
      (created || updated ? ` (${created} created, ${updated} updated)` : ""),
  );
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  await main();
}
