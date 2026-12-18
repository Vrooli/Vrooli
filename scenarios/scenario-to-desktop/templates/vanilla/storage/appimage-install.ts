import { randomUUID } from "node:crypto";
import { constants, createReadStream } from "node:fs";
import { chmod, copyFile, rename, unlink } from "node:fs/promises";
import { artifactRefForStream } from "./artifact-ref";
import path from "node:path";

export interface AppImageInstallFileSystem {
    copyFile(source: string, destination: string, flags: number): Promise<void>;
    createReadStream(filePath: string): AsyncIterable<Uint8Array>;
    chmod(filePath: string, mode: number): Promise<void>;
    rename(source: string, destination: string): Promise<void>;
    unlink(filePath: string): Promise<void>;
}

const appImageFiles: AppImageInstallFileSystem = { copyFile, createReadStream, chmod, rename, unlink };

/** Replace an AppImage only with the exact artifact that passed feed verification. */
export async function installVerifiedAppImage(options: {
    fileSystem?: AppImageInstallFileSystem;
    currentPath: string;
    downloadedFile: string;
    artifactRef: string;
}): Promise<string> {
    const { fileSystem = appImageFiles, currentPath, downloadedFile, artifactRef } = options;
    if (!path.isAbsolute(currentPath) || !path.isAbsolute(downloadedFile)) throw new Error("AppImage paths must be absolute");
    const matches = async (file: string) =>
        await artifactRefForStream(fileSystem.createReadStream(file), "sha512") === artifactRef;
    if (!await matches(downloadedFile)) throw new Error("downloaded AppImage does not match the verified artifact digest");

    // Keep the installed path stable so desktop entries and user shortcuts
    // still point at the successor after an ordinary Later-then-quit install.
    const destination = currentPath;
    const temporary = path.join(path.dirname(destination), `.${path.basename(destination)}.update-${randomUUID()}`);
    // Acquire a unique sibling before cleanup can unlink anything. Verify
    // the staged bytes separately in case the download changed during copy.
    await fileSystem.copyFile(downloadedFile, temporary, constants.COPYFILE_EXCL);
    try {
        if (!await matches(temporary)) throw new Error("staged AppImage does not match the verified artifact digest");
        await fileSystem.chmod(temporary, 0o755);
        await fileSystem.rename(temporary, destination);
        return destination;
    } catch (error) {
        try { await fileSystem.unlink(temporary); } catch { /* preserve the installation failure */ }
        throw error;
    }
}
