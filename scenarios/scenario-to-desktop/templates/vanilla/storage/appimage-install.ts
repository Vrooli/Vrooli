import { createHash, randomUUID } from "node:crypto";
import path from "node:path";

export interface AppImageInstallFileSystem {
    copyFile(source: string, destination: string): Promise<void>;
    readFile(filePath: string): Promise<Buffer>;
    chmod(filePath: string, mode: number): Promise<void>;
    rename(source: string, destination: string): Promise<void>;
    unlink(filePath: string): Promise<void>;
}

function sha512ArtifactRef(bytes: Buffer): string {
    return `sha512:${createHash("sha512").update(bytes).digest("base64")}`;
}

/** Replace an AppImage only with the exact artifact that passed feed verification. */
export async function installVerifiedAppImage(options: {
    fileSystem: AppImageInstallFileSystem;
    currentPath: string;
    downloadedFile: string;
    artifactRef: string;
}): Promise<string> {
    const { fileSystem, currentPath, downloadedFile, artifactRef } = options;
    if (!path.isAbsolute(currentPath) || !path.isAbsolute(downloadedFile)) throw new Error("AppImage paths must be absolute");
    const sourceBytes = await fileSystem.readFile(downloadedFile);
    if (sha512ArtifactRef(sourceBytes) !== artifactRef) throw new Error("downloaded AppImage does not match the verified artifact digest");

    // Keep the installed path stable so desktop entries and user shortcuts
    // still point at the successor after an ordinary Later-then-quit install.
    const destination = currentPath;
    const temporary = path.join(path.dirname(destination), `.${path.basename(destination)}.update-${randomUUID()}`);
    try {
        await fileSystem.copyFile(downloadedFile, temporary);
        await fileSystem.chmod(temporary, 0o755);
        const stagedBytes = await fileSystem.readFile(temporary);
        if (sha512ArtifactRef(stagedBytes) !== artifactRef) throw new Error("staged AppImage does not match the verified artifact digest");
        await fileSystem.rename(temporary, destination);
        return destination;
    } catch (error) {
        try { await fileSystem.unlink(temporary); } catch { /* preserve the installation failure */ }
        throw error;
    }
}
