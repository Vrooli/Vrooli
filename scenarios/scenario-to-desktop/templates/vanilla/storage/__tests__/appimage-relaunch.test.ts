import { createHash } from "node:crypto";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { describe, expect, it, vi } from "vitest";
import { relaunchAppImage, relaunchTrial } from "../appimage-relaunch";

describe("AppImage restart", () => {
    it("starts the exact successor without requiring a privileged FUSE mount", () => {
        const schedule = vi.fn();
        const args = process.argv;
        try {
            process.argv = ["/tmp/predecessor", "--user-data-dir=/tmp/shopper", "--appimage-extract-and-run", "--lang=fr"];
            relaunchAppImage("/apps/Aquila.AppImage", schedule);
            expect(schedule).toHaveBeenCalledTimes(1);
            expect(schedule).toHaveBeenCalledWith({
                execPath: "/apps/Aquila.AppImage",
                args: ["--appimage-extract-and-run", "--user-data-dir=/tmp/shopper", "--lang=fr"],
            });
        } finally {
            process.argv = args;
        }
    });

    it("propagates scheduling errors so an update is never reported as applied", () => {
        expect(() => relaunchAppImage("/apps/test", () => { throw new Error("failed"); })).toThrow("failed");
    });
});

describe.skipIf(process.platform !== "linux")("Linux trial supervision", () => {
    it("rechecks both executables and treats paths and arguments as data", async () => {
        const dir = await mkdtemp(path.join(tmpdir(), "trial ' $() "));
        const original = path.join(dir, "Good app");
        const candidate = path.join(dir, "New app");
        const log = path.join(dir, "started");
        const stable = '#!/bin/sh\nprintf "%s" "$2" >> "$LOG"\n';
        const broken = "#!/bin/sh\nexit 17\n";
        const changed = '#!/bin/sh\necho changed > "$LOG"\n';
        const ref = (script: string) => "sha512:" + createHash("sha512").update(script).digest("base64");
        const args = process.argv;
        const literal = "a quote ' and $(exit 1)";
        function restart() {
            relaunchTrial({ original, candidate, previous: ref(stable), digest: ref(broken) }, ({ execPath, args }) => {
                const child = spawnSync(execPath, args, { env: { LOG: log } });
                expect(child.status).toBe(0);
            });
        }
        try {
            process.argv = [original, literal];
            await writeFile(original, stable, { mode: 0o755 });
            await writeFile(candidate, changed, { mode: 0o755 });
            restart();
            expect(await readFile(log, "utf8")).toBe(literal);
            await rm(log);
            await writeFile(original, changed);
            await writeFile(candidate, broken);
            restart();
            await expect(readFile(log)).rejects.toMatchObject({ code: "ENOENT" });
        } finally {
            process.argv = args;
            await rm(dir, { recursive: true, force: true });
        }
    });
});
