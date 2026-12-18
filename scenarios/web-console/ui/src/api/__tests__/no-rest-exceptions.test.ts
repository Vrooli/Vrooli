import { describe, expect, it } from "vitest";
import { readFileSync, readdirSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";

const API_DIR = resolve(fileURLToPath(import.meta.url), "..", "..");
const SRC_DIR = resolve(API_DIR, "..");
const DIRECT_FETCH_BOUNDARY = new Set([
  "api/client.ts", // shared authenticated REST and Connect transport
  "api/clientFailures.ts", // fixed same-origin diagnostics, including failures of auth itself
  "api/health.ts", // pre-auth liveness probe
  "features/desktop/desktopTransport.ts", // separate native/Bridge Connect transports
  "features/desktop/PrivateBrowserLaunch.tsx", // isolated one-use local capability request
  "lib/auth.ts", // auth provider transport normalizes its own response contract
]);

function sourceFiles(directory: string, relative = ""): string[] {
  return readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
    const path = resolve(directory, entry.name);
    const child = relative ? `${relative}/${entry.name}` : entry.name;
    if (entry.isDirectory()) return sourceFiles(path, child);
    return /\.tsx?$/.test(entry.name) && !/\.test\.tsx?$/.test(entry.name) ? [child] : [];
  });
}

describe("UI raw fetch boundary", () => {
  it("keeps direct fetch calls inside shared or purpose-built transports", () => {
    const files = sourceFiles(SRC_DIR);
    const directFetchFiles = files.filter((name) => /\bfetch\s*\(/.test(readFileSync(resolve(SRC_DIR, name), "utf8")));

    expect(directFetchFiles.sort()).toEqual([...DIRECT_FETCH_BOUNDARY].sort());
  });
});
