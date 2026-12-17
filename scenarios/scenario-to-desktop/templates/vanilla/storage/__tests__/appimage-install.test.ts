import { createHash } from "node:crypto";
import { createReadStream, constants } from "node:fs";
import { mkdtemp, readdir, readFile, rm, writeFile, chmod, copyFile, rename, unlink, stat } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { installVerifiedAppImage } from "../appimage-install";

function artifactRef(bytes: Buffer): string {
    return `sha512:${createHash("sha512").update(bytes).digest("base64")}`;
}

describe("verified AppImage installation", () => {
    it.each([
        ["ordinary quit", false],
        ["Restart Now", true],
    ])("atomically stages the verified successor for %s while preserving the installed path", async (_name, versioned) => {
        const directory = await mkdtemp(path.join(tmpdir(), "appimage-install-"));
        try {
            const current = path.join(directory, versioned ? "Portal-1.0.0.AppImage" : "Portal.AppImage");
            const downloaded = path.join(directory, "Portal-1.1.0.AppImage");
            const bytes = Buffer.from("verified successor executable");
            await writeFile(current, "predecessor executable");
            await writeFile(downloaded, bytes);
            const result = await installVerifiedAppImage({
                currentPath: current,
                downloadedFile: downloaded,
                artifactRef: artifactRef(bytes),
            });
            expect(result).toBe(current);
            expect(await readFile(result)).toEqual(bytes);
            expect((await readFile(result)).length).toBe(bytes.length);
            expect((await stat(result)).mode & 0o111).not.toBe(0);
        } finally {
            await rm(directory, { recursive: true, force: true });
        }
    });

    it("rejects bytes that do not match the feed-bound artifact before replacing the current image", async () => {
        const directory = await mkdtemp(path.join(tmpdir(), "appimage-install-"));
        try {
            const current = path.join(directory, "Portal.AppImage");
            const downloaded = path.join(directory, "Portal-1.1.0.AppImage");
            await writeFile(current, "predecessor executable");
            await writeFile(downloaded, "different successor executable");
            await expect(installVerifiedAppImage({
                currentPath: current,
                downloadedFile: downloaded,
                artifactRef: artifactRef(Buffer.from("verified successor executable")),
            })).rejects.toThrow("does not match the verified artifact digest");
            await expect(readFile(current, "utf-8")).resolves.toBe("predecessor executable");
        } finally {
            await rm(directory, { recursive: true, force: true });
        }
    });

    it("checks the full staged stream after copy and removes a changed candidate", async () => {
        const directory = await mkdtemp(path.join(tmpdir(), "appimage-install-"));
        try {
            const current = path.join(directory, "Portal.AppImage");
            const downloaded = path.join(directory, "Portal-1.1.0.AppImage");
            const bytes = Buffer.alloc(1024 * 192, 42);
            await writeFile(current, "predecessor executable");
            await writeFile(downloaded, bytes);
            await expect(installVerifiedAppImage({
                fileSystem: {
                    async copyFile(source, destination, flags) {
                        expect(flags).toBe(constants.COPYFILE_EXCL);
                        await copyFile(source, destination, flags);
                        const changed = Buffer.from(bytes);
                        changed[changed.length - 1] = 43;
                        await writeFile(destination, changed);
                    },
                    createReadStream, chmod, rename, unlink,
                },
                currentPath: current, downloadedFile: downloaded, artifactRef: artifactRef(bytes),
            })).rejects.toThrow("staged AppImage does not match the verified artifact digest");
            await expect(readFile(current, "utf-8")).resolves.toBe("predecessor executable");
            expect((await readdir(directory)).sort()).toEqual(["Portal-1.1.0.AppImage", "Portal.AppImage"]);
        } finally {
            await rm(directory, { recursive: true, force: true });
        }
    });

    it("leaves the predecessor in place when atomic replacement fails", async () => {
        const directory = await mkdtemp(path.join(tmpdir(), "appimage-install-"));
        try {
            const current = path.join(directory, "Portal.AppImage");
            const downloaded = path.join(directory, "Portal-1.1.0.AppImage");
            const bytes = Buffer.from("verified successor executable");
            await writeFile(current, "predecessor executable");
            await writeFile(downloaded, bytes);
            await expect(installVerifiedAppImage({
                fileSystem: { copyFile, createReadStream, chmod, rename: async () => { throw new Error("atomic replace failed"); }, unlink },
                currentPath: current,
                downloadedFile: downloaded,
                artifactRef: artifactRef(bytes),
            })).rejects.toThrow("atomic replace failed");
            await expect(readFile(current, "utf-8")).resolves.toBe("predecessor executable");
        } finally {
            await rm(directory, { recursive: true, force: true });
        }
    });
});
