import { constants, lstatSync, mkdtempSync, realpathSync, rmdirSync, type Stats } from "node:fs";
import { lstat, open, readdir, rmdir, unlink, type FileHandle } from "node:fs/promises";
import { isAbsolute, join, resolve } from "node:path";

// Installed-app exports are bounded by the same limit as the download policy.
export const MAX_EXPORT_SPOOL_BYTES = 64 * 1024 * 1024;

// Privacy uses POSIX modes 0700/0600. On Windows those modes are largely
// ignored, so the host precondition is a private userData directory ACL that
// excludes other local users; paths are built with node:path for both hosts.

// Fixed, reserved name inside a private spool directory. It is never derived
// from the renderer-supplied download filename.
const SPOOL_FILE = "export.spool";
const SPOOL_PREFIX = ".vrooli-export-";
const SPOOL_DIRECTORY = /^\.vrooli-export-(\d{1,10})-([A-Za-z0-9]{6})$/;
const POSIX = process.platform !== "win32";

export interface ExportSpool {
    path: string;
    take(bytes: number): Promise<Buffer>;
    discard(): Promise<void>;
}

function isMissing(error: unknown): boolean {
    return Boolean(error && typeof error === "object" && (error as { code?: string }).code === "ENOENT");
}

function canonicalRoot(root: string): string {
    if (typeof root !== "string" || !isAbsolute(root) || root.includes("\0")) {
        throw new Error("Invalid export spool root.");
    }
    const candidate = resolve(root);
    let rootStat: Stats;
    try {
        rootStat = lstatSync(candidate);
    } catch (error) {
        if (isMissing(error)) throw error;
        throw new Error("Export spool root is not accessible.");
    }
    if (rootStat.isSymbolicLink() || !rootStat.isDirectory()) {
        throw new Error("Unsafe export spool root.");
    }
    let canonical: string;
    try {
        canonical = realpathSync(candidate);
    } catch {
        throw new Error("Export spool root could not be verified.");
    }
    const canonicalStat = lstatSync(canonical);
    if (canonicalStat.isSymbolicLink() || !canonicalStat.isDirectory()) {
        throw new Error("Unsafe export spool root.");
    }
    return canonical;
}

function assertPrivateDirectory(stat: Stats): void {
    if (stat.isSymbolicLink() || !stat.isDirectory()) {
        throw new Error("Export spool is not a private directory.");
    }
    if (POSIX && ((stat.mode & 0o777) !== 0o700 || stat.uid !== process.getuid?.())) {
        throw new Error("Export spool directory is not private.");
    }
}

function assertOwnedRegularFile(stat: Stats, expectedBytes?: number): void {
    if (stat.isSymbolicLink() || !stat.isFile() || stat.nlink !== 1 || (POSIX && stat.uid !== process.getuid?.())) {
        throw new Error("Export spool file is not an owned regular file.");
    }
    if (expectedBytes !== undefined && stat.size !== expectedBytes) {
        throw new Error("Export spool size does not match the completed export.");
    }
}

function assertByteCount(bytes: number): void {
    if (!Number.isSafeInteger(bytes) || bytes <= 0 || bytes > MAX_EXPORT_SPOOL_BYTES) {
        throw new Error("Export spool size is invalid or exceeds the allowed limit.");
    }
}

function isProcessAlive(pid: number): boolean {
    if (!Number.isSafeInteger(pid) || pid <= 0) return true;
    try {
        process.kill(pid, 0);
        return true;
    } catch (error) {
        return (error as { code?: string }).code !== "ESRCH";
    }
}

class InstalledExportSpool implements ExportSpool {
    private readonly root: string;
    private directory: string | undefined;
    private closed = false;

    constructor(root: string) {
        this.root = root;
    }

    get path(): string {
        if (this.closed) throw new Error("Export spool is no longer available.");
        if (!this.directory) {
            // Materialize only when will-download assigns the path synchronously.
            const root = canonicalRoot(this.root);
            const directory = mkdtempSync(join(root, `${SPOOL_PREFIX}${process.pid}-`), {
                encoding: "utf8",
            });
            let stat: Stats;
            try {
                stat = lstatSync(directory);
                assertPrivateDirectory(stat);
            } catch (error) {
                // mkdtemp created this exact directory; remove only that empty directory.
                try { rmdirSync(directory); } catch { /* leave for inspection */ }
                throw error;
            }
            this.directory = directory;
        }
        return join(this.directory, SPOOL_FILE);
    }

    async take(bytes: number): Promise<Buffer> {
        let failure: unknown;
        try {
            assertByteCount(bytes);
            if (this.closed) throw new Error("Export spool is no longer available.");
            const file = this.path;
            assertPrivateDirectory(await lstat(this.directory!));
            const before = await lstat(file);
            assertOwnedRegularFile(before, bytes);
            const flags = constants.O_RDONLY | (constants.O_NOFOLLOW ?? 0);
            const handle: FileHandle = await open(file, flags);
            const output = Buffer.alloc(bytes);
            try {
                const opened = await handle.stat();
                assertOwnedRegularFile(opened, bytes);
                if (opened.dev !== before.dev || opened.ino !== before.ino) throw new Error("Export file changed.");
                // Chromium applies the user's umask, commonly creating 0644 files.
                // The 0700 directory isolates the download until we can restrict
                // its verified descriptor without following a replacement path.
                if (POSIX && (opened.mode & 0o077) !== 0) {
                    await handle.chmod(opened.mode & 0o600);
                    const restricted = await handle.stat();
                    assertOwnedRegularFile(restricted, bytes);
                    if ((restricted.mode & 0o077) !== 0) throw new Error("Export spool file is not private.");
                }
                let offset = 0;
                while (offset < bytes) {
                    const { bytesRead } = await handle.read(output, offset, bytes - offset, offset);
                    if (bytesRead === 0) {
                        throw new Error("Export spool ended before the expected size.");
                    }
                    offset += bytesRead;
                }
                const extra = Buffer.alloc(1);
                const probe = await handle.read(extra, 0, 1, bytes);
                if (probe.bytesRead !== 0) {
                    throw new Error("Export spool exceeds the expected size.");
                }
                const after = await handle.stat();
                assertOwnedRegularFile(after, bytes);
            } finally {
                await handle.close();
            }
            return output;
        } catch (error) {
            failure = error;
            throw error;
        } finally {
            try {
                await this.discard();
            } catch (cleanupError) {
                if (failure === undefined) throw cleanupError;
            }
        }
    }

    async discard(): Promise<void> {
        if (this.closed) return;
        const directory = this.directory;
        if (!directory) {
            this.closed = true;
            return;
        }
        this.closed = true;
        let directoryStat: Stats;
        try {
            directoryStat = await lstat(directory);
        } catch (error) {
            if (isMissing(error)) return;
            throw error;
        }
        assertPrivateDirectory(directoryStat);
        const file = join(directory, SPOOL_FILE);
        let fileStat: Stats | undefined;
        try {
            fileStat = await lstat(file);
        } catch (error) {
            if (!isMissing(error)) throw error;
        }
        if (fileStat) {
            assertOwnedRegularFile(fileStat);
            await unlink(file);
        }
        // rmdir removes only this now-empty directory and never recurses.
        await rmdir(directory);
    }
}

export function createExportSpool(root: string): ExportSpool {
    if (typeof root !== "string" || !isAbsolute(root) || root.includes("\0")) {
        throw new Error("Invalid export spool root.");
    }
    return new InstalledExportSpool(root);
}

export async function reapExportSpools(root: string): Promise<void> {
    let canonical: string;
    try {
        canonical = canonicalRoot(root);
    } catch (error) {
        if (isMissing(error)) return;
        throw error;
    }
    const entries = await readdir(canonical);
    for (const name of entries) {
        const match = SPOOL_DIRECTORY.exec(name);
        if (!match) continue;
        const pid = Number(match[1]);
        if (!Number.isSafeInteger(pid) || pid <= 0 || isProcessAlive(pid)) continue;
        const directory = join(canonical, name);
        try {
            const stat = await lstat(directory);
            assertPrivateDirectory(stat);
            const children = await readdir(directory);
            if (children.length === 0) {
                await rmdir(directory);
                continue;
            }
            if (children.length !== 1 || children[0] !== SPOOL_FILE) continue;
            const file = join(directory, SPOOL_FILE);
            const fileStat = await lstat(file);
            assertOwnedRegularFile(fileStat);
            await unlink(file);
            await rmdir(directory);
        } catch {
            // Per-entry failure: leave the entry untouched and continue.
        }
    }
}

export async function writeNewExport(destination: string, bytes: Buffer): Promise<void> {
    if (typeof destination !== "string" || destination.length === 0
        || destination.includes("\0") || !isAbsolute(destination)) {
        throw new Error("Invalid export destination.");
    }
    if (!Buffer.isBuffer(bytes)) throw new Error("Invalid export bytes.");
    assertByteCount(bytes.length);
    const destinationPath = resolve(destination);
    const flags = constants.O_WRONLY | constants.O_CREAT | constants.O_EXCL;
    const handle = await open(destinationPath, flags, 0o600);
    let created: Stats | undefined;
    try {
        created = await handle.stat();
        let offset = 0;
        while (offset < bytes.length) {
            const { bytesWritten } = await handle.write(bytes, offset, bytes.length - offset, offset);
            if (bytesWritten <= 0) throw new Error("Export write did not make progress.");
            offset += bytesWritten;
        }
        await handle.sync();
        await handle.close();
    } catch (error) {
        await handle.close().catch(() => undefined);
        if (created) {
            try {
                const current = await lstat(destinationPath);
                if (!current.isSymbolicLink() && current.isFile()
                    && current.dev === created.dev && current.ino === created.ino) {
                    await unlink(destinationPath);
                }
            } catch {
                // Never remove an entry that is not provably the file we created.
            }
        }
        throw error;
    }
}
