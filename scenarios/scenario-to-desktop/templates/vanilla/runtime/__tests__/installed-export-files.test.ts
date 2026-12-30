import { describe, expect, it } from "vitest";
import {
    chmodSync, existsSync, lstatSync, linkSync, mkdirSync, mkdtempSync, readFileSync,
    readdirSync, rmSync, symlinkSync, writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { basename, dirname, join } from "node:path";
import {
    MAX_EXPORT_SPOOL_BYTES, createExportSpool, reapExportSpools, writeNewExport,
} from "../installed-export-files";

const POSIX = process.platform !== "win32";

function makeRoot() {
    const base = mkdtempSync(join(tmpdir(), "vrooli-export-spool-test-"));
    const root = join(base, "userData");
    mkdirSync(root, { mode: 0o700 });
    if (POSIX) chmodSync(root, 0o700);
    return { base, root };
}

function writePrivate(path: string, data: Buffer | string): void {
    writeFileSync(path, data, { mode: 0o600 });
    if (POSIX) chmodSync(path, 0o600);
}

function deadPid(): number {
    for (let pid = 999999; pid < 1000100; pid += 1) {
        try {
            process.kill(pid, 0);
        } catch (error) {
            if ((error as NodeJS.ErrnoException).code === "ESRCH") return pid;
        }
    }
    throw new Error("No dead pid available for test.");
}

describe("installed export spool", () => {
    it("does no filesystem work until the path is assigned", () => {
        const { base, root } = makeRoot();
        try {
            const spool = createExportSpool(root);
            expect(readdirSync(root)).toEqual([]);
            const path = spool.path;
            const directories = readdirSync(root);
            expect(directories).toHaveLength(1);
            expect(directories[0]).toMatch(new RegExp(`^\\.vrooli-export-${process.pid}-[A-Za-z0-9]{6}$`));
            const directory = join(root, directories[0]!);
            expect(dirname(path)).toBe(directory);
            expect(basename(path)).toBe("export.spool");
            expect(spool.path).toBe(path);
            if (POSIX) expect(lstatSync(directory).mode & 0o777).toBe(0o700);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it("takes exact bytes and removes the spool", async () => {
        const { base, root } = makeRoot();
        try {
            const spool = createExportSpool(root);
            const data = Buffer.from("completed export bytes");
            writePrivate(spool.path, data);
            await expect(spool.take(data.length)).resolves.toEqual(data);
            expect(readdirSync(root)).toEqual([]);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it.each([
        ["short", 7, "export spool size does not match"],
        ["long", 3, "export spool size does not match"],
    ])("discards and fails closed on %s byte mismatch", async (_label, expected, message) => {
        const { base, root } = makeRoot();
        try {
            const spool = createExportSpool(root);
            writePrivate(spool.path, Buffer.from("12345"));
            await expect(spool.take(expected)).rejects.toThrow(new RegExp(message, "i"));
            expect(readdirSync(root)).toEqual([]);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it.runIf(POSIX)("accepts the default Chromium file mode inside the private directory", async () => {
        const { base, root } = makeRoot();
        try {
            const spool = createExportSpool(root);
            const file = spool.path;
            const data = Buffer.from("backup");
            writePrivate(file, data);
            chmodSync(file, 0o644);
            await expect(spool.take(data.length)).resolves.toEqual(data);
            expect(existsSync(dirname(file))).toBe(false);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it.runIf(POSIX)("refuses a public spool directory without changing its contents", async () => {
        const { base, root } = makeRoot();
        try {
            const spool = createExportSpool(root);
            const file = spool.path;
            const data = Buffer.from("backup");
            writePrivate(file, data);
            chmodSync(file, 0o644);
            chmodSync(dirname(file), 0o755);
            await expect(spool.take(data.length)).rejects.toThrow(/directory is not private/);
            expect(lstatSync(file).mode & 0o777).toBe(0o644);
            expect(readFileSync(file)).toEqual(data);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it("discards and fails closed over the size limit", async () => {
        const { base, root } = makeRoot();
        try {
            const spool = createExportSpool(root);
            writePrivate(spool.path, Buffer.from("tiny"));
            await expect(spool.take(MAX_EXPORT_SPOOL_BYTES + 1)).rejects.toThrow(/limit/i);
            expect(readdirSync(root)).toEqual([]);
            await expect(spool.take(4)).rejects.toThrow(/no longer available/i);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it("fails closed on a symlinked spool and leaves the target untouched", async () => {
        const { base, root } = makeRoot();
        try {
            const external = join(base, "external.json");
            writePrivate(external, Buffer.from("external"));
            const spool = createExportSpool(root);
            symlinkSync(external, spool.path);
            await expect(spool.take(8)).rejects.toThrow(/owned regular file/i);
            expect(readFileSync(external)).toEqual(Buffer.from("external"));
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it("fails closed on a hardlinked spool and leaves the link target untouched", async () => {
        const { base, root } = makeRoot();
        try {
            const external = join(base, "external.json");
            writePrivate(external, Buffer.from("external"));
            const spool = createExportSpool(root);
            linkSync(external, spool.path);
            await expect(spool.take(8)).rejects.toThrow(/owned regular file/i);
            expect(existsSync(external)).toBe(true);
            // The private directory remains because discard refuses links.
            expect(readdirSync(root)).toHaveLength(1);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it("discards idempotently and never removes unrelated entries", async () => {
        const { base, root } = makeRoot();
        try {
            const spool = createExportSpool(root);
            const spoolPath = spool.path;
            writePrivate(spoolPath, Buffer.from("data"));
            const sibling = join(dirname(spoolPath), "unrelated.txt");
            writePrivate(sibling, Buffer.from("keep"));
            await expect(spool.discard()).rejects.toThrow();
            expect(existsSync(sibling)).toBe(true);
            expect(existsSync(spoolPath)).toBe(false);
            await expect(spool.discard()).resolves.toBeUndefined();
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it("treats discard before creation as a no-op", async () => {
        const { base, root } = makeRoot();
        try {
            const spool = createExportSpool(root);
            await expect(spool.discard()).resolves.toBeUndefined();
            expect(readdirSync(root)).toEqual([]);
            expect(() => spool.path).toThrow(/no longer available/i);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it("rejects a symlinked root", async () => {
        const { base, root } = makeRoot();
        try {
            const linked = join(base, "linked");
            symlinkSync(root, linked);
            const spool = createExportSpool(linked);
            expect(() => spool.path).toThrow(/Unsafe export spool root/i);
            await expect(reapExportSpools(linked)).rejects.toThrow(/Unsafe export spool root/i);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it("reaps missing root as a no-op", async () => {
        const base = mkdtempSync(join(tmpdir(), "vrooli-export-spool-test-"));
        try {
            await expect(reapExportSpools(join(base, "missing"))).resolves.toBeUndefined();
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });
});

describe("new export writes", () => {
    it("creates a private file exclusively and never overwrites", async () => {
        const base = mkdtempSync(join(tmpdir(), "vrooli-export-write-test-"));
        try {
            const destination = join(base, "export.json");
            const data = Buffer.from("{\"ok\":true}");
            await writeNewExport(destination, data);
            expect(existsSync(destination)).toBe(true);
            if (POSIX) expect(lstatSync(destination).mode & 0o777).toBe(0o600);
            expect(readFileSync(destination)).toEqual(data);

            const other = Buffer.from("overwrite attempt");
            await expect(writeNewExport(destination, other)).rejects.toMatchObject({ code: "EEXIST" });
            expect(readFileSync(destination)).toEqual(data);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it("refuses symlink destinations and preserves the target", async () => {
        const base = mkdtempSync(join(tmpdir(), "vrooli-export-write-test-"));
        try {
            const target = join(base, "target.json");
            writePrivate(target, Buffer.from("target"));
            const destination = join(base, "export.json");
            symlinkSync(target, destination);
            await expect(writeNewExport(destination, Buffer.from("new"))).rejects.toMatchObject({ code: "EEXIST" });
            expect(readFileSync(target)).toEqual(Buffer.from("target"));
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });

    it("rejects over-limit exports before creating a file", async () => {
        const base = mkdtempSync(join(tmpdir(), "vrooli-export-write-test-"));
        try {
            const destination = join(base, "export.json");
            const huge = Buffer.alloc(MAX_EXPORT_SPOOL_BYTES + 1);
            await expect(writeNewExport(destination, huge)).rejects.toThrow(/limit/i);
            expect(existsSync(destination)).toBe(false);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });
});

describe("reaping export spools", () => {
    it("removes only attributable private work for dead processes", async () => {
        const { base, root } = makeRoot();
        try {
            const dead = deadPid();
            const stale = join(root, `.vrooli-export-${dead}-AbC123`);
            mkdirSync(stale, { mode: 0o700 });
            if (POSIX) chmodSync(stale, 0o700);
            writePrivate(join(stale, "export.spool"), Buffer.from("stale"));

            const emptyStale = join(root, `.vrooli-export-${dead}-ZzZ999`);
            mkdirSync(emptyStale, { mode: 0o700 });
            if (POSIX) chmodSync(emptyStale, 0o700);

            const live = join(root, `.vrooli-export-${process.pid}-Live01`);
            mkdirSync(live, { mode: 0o700 });
            if (POSIX) chmodSync(live, 0o700);
            writePrivate(join(live, "export.spool"), Buffer.from("live"));

            const unknownName = join(root, "other-temp");
            mkdirSync(unknownName, { mode: 0o700 });
            writePrivate(join(unknownName, "anything"), Buffer.from("keep"));

            const unknownEntry = join(root, `.vrooli-export-${dead}-UnKn0w`);
            mkdirSync(unknownEntry, { mode: 0o700 });
            writePrivate(join(unknownEntry, "extra.txt"), Buffer.from("keep"));

            const external = join(base, "external.json");
            writePrivate(external, Buffer.from("external"));

            const linkedDirTarget = join(base, "target-dir");
            mkdirSync(linkedDirTarget, { mode: 0o700 });
            writePrivate(join(linkedDirTarget, "export.spool"), Buffer.from("target"));
            const linkedDir = join(root, `.vrooli-export-${dead}-Lnk001`);
            symlinkSync(linkedDirTarget, linkedDir);

            const linkedFile = join(root, `.vrooli-export-${dead}-Lnk002`);
            mkdirSync(linkedFile, { mode: 0o700 });
            if (POSIX) chmodSync(linkedFile, 0o700);
            symlinkSync(external, join(linkedFile, "export.spool"));

            const hardlinkedFile = join(root, `.vrooli-export-${dead}-Hrd001`);
            mkdirSync(hardlinkedFile, { mode: 0o700 });
            if (POSIX) chmodSync(hardlinkedFile, 0o700);
            linkSync(external, join(hardlinkedFile, "export.spool"));

            let wideDirectory: string | undefined;
            if (POSIX) {
                wideDirectory = join(root, `.vrooli-export-${dead}-Wide01`);
                mkdirSync(wideDirectory, { mode: 0o755 });
                chmodSync(wideDirectory, 0o755);
                writePrivate(join(wideDirectory, "export.spool"), Buffer.from("wide"));
            }

            await reapExportSpools(root);

            expect(existsSync(stale)).toBe(false);
            expect(existsSync(emptyStale)).toBe(false);
            expect(existsSync(live)).toBe(true);
            expect(existsSync(unknownName)).toBe(true);
            expect(existsSync(unknownEntry)).toBe(true);
            expect(existsSync(linkedDir)).toBe(true);
            expect(existsSync(linkedDirTarget)).toBe(true);
            expect(existsSync(linkedFile)).toBe(true);
            expect(existsSync(hardlinkedFile)).toBe(true);
            expect(existsSync(external)).toBe(true);
            if (wideDirectory) expect(existsSync(wideDirectory)).toBe(true);
            expect(readdirSync(root).every(name => !name.startsWith(".vrooli-export-") || !name.endsWith("AbC123"))).toBe(true);
        } finally {
            rmSync(base, { recursive: true, force: true });
        }
    });
});
