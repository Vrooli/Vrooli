import type { Build } from "./builds";
export const names: Record<string, string> = {
  macos: "macOS",
  linux: "Linux",
  windows: "Windows",
};

export function downloadNames(ids: string[]) {
  return ids.map((id) => names[id]).join(", ");
}

export function reviewedDownloads(run: Build, platforms?: string[]) {
  const selected = platforms ?? run.platforms;
  if (
    !selected.length ||
    new Set(selected).size !== selected.length ||
    selected.some((p) => !names[p] || !run.platforms.includes(p))
  )
    throw new Error("The recorded platforms do not match this build.");
  return selected;
}

// The packager uses Go architecture names. Candidate reviews and the
// publication owner use Electron target names.
const ownerTargets: Record<string, string> = {
  "linux-amd64": "linux-x64",
  "linux-arm64": "linux-arm64",
  "win-amd64": "win-x64",
  "windows-amd64": "win-x64",
  "win-arm64": "win-arm64",
  "windows-arm64": "win-arm64",
  "mac-amd64": "darwin-x64",
  "macos-amd64": "darwin-x64",
  "mac-arm64": "darwin-arm64",
  "macos-arm64": "darwin-arm64",
};

export function matchTarget(run: Build, platform: string, target: string) {
  const track = run.tracks.find((t) => t.id === platform);
  if (!track || track.state !== "completed" || !track.artifacts?.length)
    return false;
  const os =
    platform === "windows" ? "win" : platform === "macos" ? "darwin" : platform;
  if (target !== os + "-x64" && target !== os + "-arm64") return false;
  return !!track.target && ownerTargets[track.target] === target;
}

export function canPrepare(run: Build) {
  return (
    run.platforms.length === 1 &&
    run.platforms[0] === "linux" &&
    matchTarget(run, "linux", "linux-x64")
  );
}
