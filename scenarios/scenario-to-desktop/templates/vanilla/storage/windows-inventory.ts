import { createHash } from "node:crypto";
import type { promises as fs } from "node:fs";
import { basename, dirname, join } from "node:path";

/** Identifies a verified NSIS download and its installed contents separately.
 * The caller obtains these fields from the approved candidate. A client
 * update feed or a local update marker cannot issue an approval.
 */
export interface WindowsInventory {
    installer: string;
    download: string;
    installerBytes: number;
    executable: string;
    uninstaller: string;
    payload: string;
    files: number;
    bytes: number;
}

function sha256(value: unknown): value is string {
    return typeof value === "string" && /^sha256:[a-f0-9]{64}$/.test(value);
}

function amount(value: unknown): value is number {
    return typeof value === "number" && Number.isSafeInteger(value) && value > 0;
}

export function validWindowsInventory(value: unknown): value is WindowsInventory {
    if (!value || typeof value !== "object" || Array.isArray(value) || Object.keys(value).length !== 8) return false;
    const w = value as WindowsInventory;
    return sha256(w.installer) && amount(w.installerBytes) &&
        typeof w.download === "string" && /^sha512:[a-zA-Z0-9+/]{86}==$/.test(w.download) &&
        sha256(w.executable) && sha256(w.uninstaller) && sha256(w.payload) &&
        new Set([w.installer, w.executable, w.uninstaller, w.payload]).size === 4 &&
        amount(w.files) && amount(w.bytes) && w.bytes <= 8 * 2 ** 30 && w.installerBytes <= 8 * 2 ** 30;
}

/** Project the file evidence owned by api/artifactcustody/windows_inventory.go.
 * The signed candidate and target must be approved independently of parsing.
 */
export function windowsInventory(
    installer: string, download: string, installerBytes: number, inputs: Record<string, string>,
): WindowsInventory {
    const decimal = (key: string) => /^[1-9][0-9]*$/.test(inputs[key] ?? "") ? Number(inputs[key]) : NaN;
    const result = {
        installer, download, installerBytes, executable: inputs["windows.executable_sha256"],
        uninstaller: inputs["windows.uninstaller_sha256"], payload: inputs["windows.payload_sha256"],
        files: decimal("windows.payload_files"), bytes: decimal("windows.payload_bytes"),
    };
    if (!validWindowsInventory(result)) throw new Error("Missing Windows candidate inventory");
    return result;
}

export type RawFiles = Pick<typeof fs, "open" | "lstat" | "readdir">;

function assertFile(condition: boolean): asserts condition {
    if (!condition) throw new Error("Windows installation differs from the approved release");
}

type FileIdentity = { dev: bigint; ino: bigint; size: bigint; mtimeNs: bigint; ctimeNs: bigint };

function unchanged(a: FileIdentity, b: FileIdentity): boolean {
    return a.dev === b.dev && a.ino === b.ino && a.size === b.size &&
        a.mtimeNs === b.mtimeNs && a.ctimeNs === b.ctimeNs;
}

async function readImage(io: RawFiles, file: string, maximum: number, download = false) {
    const entry = await io.lstat(file, { bigint: true });
    assertFile(entry.isFile() && entry.nlink === 1n && entry.size <= BigInt(maximum));
    const handle = await io.open(file, "r");
    let bytes = 0;
    const hash = createHash("sha256");
    const delivery = download ? createHash("sha512") : null;
    try {
        assertFile(unchanged(entry, await handle.stat({ bigint: true })));
        for await (const chunk of handle.createReadStream({ autoClose: false })) {
            bytes += chunk.length;
            assertFile(bytes <= maximum);
            hash.update(chunk);
            delivery?.update(chunk);
        }
        assertFile(BigInt(bytes) === entry.size && unchanged(entry, await handle.stat({ bigint: true })));
    } finally {
        await handle.close();
    }
    assertFile(unchanged(entry, await io.lstat(file, { bigint: true })));
    return {
        bytes, digest: "sha256:" + hash.digest("hex"),
        download: delivery ? "sha512:" + delivery.digest("base64") : undefined,
    };
}

export async function verifyWindowsDownload(io: RawFiles, file: string, approved: WindowsInventory): Promise<void> {
    assertFile(validWindowsInventory(approved));
    const observed = await readImage(io, file, approved.installerBytes, true);
    assertFile(observed.bytes === approved.installerBytes &&
        observed.digest === approved.installer && observed.download === approved.download);
}

export const removalInventory = "resources/desktop-files.v1";

type PayloadItem = { path: Buffer; digest: string; bytes: number };
type Folder = { path: string; count: number };

// Build and readback must agree on path handling, hashing and file identity.
// The generated uninstaller is verified separately from the packed files.
async function scanPayload(io: RawFiles, executable: string, approved?: WindowsInventory, finalized = false) {
    const name = basename(executable);
    const generated = "Uninstall " + name;
    assertFile(/\.exe$/i.test(name));
    const seen = new Set<string>();
    const rows: PayloadItem[] = [];
    const folders: Folder[] = [];
    const capacity = approved?.bytes ?? 8 * 2 ** 30;
    const count = approved?.files ?? 100000;
    let bytes = 0, foundExecutable = false, foundUninstaller = false;
    const checked = new Map<string, FileIdentity>();
    async function walk(root: string, prefix: string, depth = 0) {
        assertFile(depth <= 64 && checked.size <= 65 * count);
        const directory = await io.lstat(root, { bigint: true });
        assertFile(directory.isDirectory());
        checked.set(root, directory);
        const names = await io.readdir(root);
        const members = names.filter(segment => prefix + segment !== generated && prefix + segment !== removalInventory);
        folders.push({ path: prefix.slice(0, -1), count: members.length });
        for (const segment of names) {
            assertFile(!/[\\:"<>|?*\u0000-\u001f\u007f-\u009f\ufffd]/.test(segment) &&
                !/[. ]$/.test(segment) && !/^(AUX|CON|NUL|PRN|COM[1-9]|LPT[1-9])(?:\.|$)/i.test(segment));
            const key = prefix + segment;
            const alias = key.toLowerCase();
            assertFile(!seen.has(alias));
            seen.add(alias);
            const file = join(root, segment);
            const entry = await io.lstat(file, { bigint: true });
            if (key === generated) assertFile(Boolean(approved) && entry.isFile());
            if (key === removalInventory) assertFile((finalized || Boolean(approved)) && entry.isFile());
            if (entry.isDirectory()) {
                await walk(file, key + "/", depth + 1);
                continue;
            }
            checked.set(file, entry);
            if (key === generated) {
                const uninstaller = await readImage(io, file, 8 * 2 ** 30);
                assertFile(uninstaller.digest === approved?.uninstaller);
                foundUninstaller = true;
                continue;
            }
            assertFile(rows.length < count);
            const content = await readImage(io, file, capacity - bytes);
            bytes += content.bytes;
            if (key === name) {
                if (approved) assertFile(content.digest === approved.executable);
                foundExecutable = true;
            }
            rows.push({ path: Buffer.from(key), digest: content.digest.slice("sha256:".length), bytes: content.bytes });
        }
    }
    await walk(dirname(executable), "");
    assertFile(foundExecutable);
    if (approved) assertFile(foundUninstaller && rows.length === count && bytes === capacity);
    for (const [path, before] of checked) {
        assertFile(unchanged(before, await io.lstat(path, { bigint: true })));
    }
    return { rows: rows.sort((a, b) => Buffer.compare(a.path, b.path)), folders };
}

// NSIS reads Unicode lines as data, never as generated commands. Directory
// counts catch added files and empty folders. The setup also adds its own
// uninstaller at the root and this inventory under resources.
function encodeRemovalInventory(rows: PayloadItem[], folders: Folder[]): Buffer {
    const lines: string[] = [];
    const line = (kind: string, amount: number, path: string) => {
        const value = [kind, amount, path.replace(/\//g, "\\") || "."].join("\t");
        assertFile(value.length < 1000);
        lines.push(value + "\r\n");
    };
    assertFile(folders.some(folder => folder.path === "resources"));
    for (const folder of folders.sort((a, b) => Buffer.compare(Buffer.from(a.path), Buffer.from(b.path)))) {
        line("D", folder.count + Number(folder.path === "" || folder.path === "resources"), folder.path);
    }
    for (const row of rows) line(row.digest, row.bytes, row.path.toString());
    return Buffer.from(lines.join("") + "END\r\n", "utf16le");
}

export async function createRemovalInventory(io: RawFiles, executable: string): Promise<Buffer> {
    const { rows, folders } = await scanPayload(io, executable);
    return encodeRemovalInventory(rows, folders);
}

function verifyRemovalInventory(rows: PayloadItem[], folders: Folder[], required?: string): void {
    const guard = rows.find(row => row.path.toString() === removalInventory);
    if (required !== undefined) assertFile(required.length === 64 && guard?.digest === required);
    if (guard) {
        const expected = encodeRemovalInventory(rows.filter(row => row !== guard), folders);
        assertFile(createHash("sha256").update(expected).digest("hex") === guard.digest);
    }
}

// Electron Builder can make target-specific changes after the signing hook.
// Re-read the final unpacked tree, including any late additions.
export async function verifyFinalizedWindowsPayload(io: RawFiles, executable: string, digest: string): Promise<void> {
    const { rows, folders } = await scanPayload(io, executable, undefined, true);
    verifyRemovalInventory(rows, folders, digest);
}

// Use original-fs in Electron. app.asar must be read as a single file.
export async function verifyWindowsInstallation(io: RawFiles, executable: string, approved: WindowsInventory): Promise<string> {
    assertFile(validWindowsInventory(approved));
    const { rows, folders } = await scanPayload(io, executable, approved);
    const hash = createHash("sha256");
    for (const row of rows) hash.update(row.digest + "\t" + row.bytes + "\t" + row.path + "\n", "utf8");
    const payload = "sha256:" + hash.digest("hex");
    assertFile(payload === approved.payload);
    verifyRemovalInventory(rows, folders);
    return payload;
}

export function windowsPlatform(platform?: string): boolean {
    return platform === "win32" || platform === "windows" || platform === "win";
}

type WindowsTransition = {
    applicationId: string;
    channel: string;
    arch: string;
    fromVersion: string;
    toVersion: string;
    fromArtifactRef: string;
};

type TransitionRecord = Partial<WindowsTransition> & { platform?: string; toArtifactRef?: string };

/**
 * Only the authenticated release owner can supply this binding. It must
 * attest publisher, target, migration compatibility and the requested
 * predecessor. Task witnesses are opaque hashes of the same saved result.
 * Neither the updater feed nor a local marker is an authority.
 */
export interface ApprovedWindowsRelease extends WindowsTransition {
    releaseId: string;
    candidateId: string;
    targetId: string;
    installerPath: string;
    inventory: WindowsInventory;
    savedTask: string;
    reopenedTask?: string;
}

export function matchesWindowsTransition(intent: TransitionRecord, release: ApprovedWindowsRelease): boolean {
    return windowsPlatform(intent.platform) && validWindowsInventory(release.inventory) &&
        Boolean(release.applicationId && release.channel && release.arch &&
            release.targetId && release.releaseId && release.candidateId) &&
        intent.applicationId === release.applicationId && intent.channel === release.channel &&
        intent.arch === release.arch && intent.toVersion === release.toVersion &&
        intent.fromVersion === release.fromVersion && intent.fromVersion !== intent.toVersion &&
        sha256(release.fromArtifactRef) && intent.fromArtifactRef === release.fromArtifactRef &&
        intent.toArtifactRef === release.inventory.download && sha256(release.savedTask);
}

// This transient measurement never comes from a receipt or intent parsed
// from disk. Read both sides again on the healthy path before committing.
export class WindowsReadback {
    private readonly release: ApprovedWindowsRelease;
    private constructor(release: ApprovedWindowsRelease) { this.release = release; }

    static async measure(io: RawFiles, executable: string, intent: TransitionRecord, release: ApprovedWindowsRelease) {
        // Project exactly the public fields, in a stable order for a cold
        // retry. Other owner metadata must never reach a client receipt.
        const { installer, download, installerBytes, executable: shell, uninstaller, payload, files, bytes } = release.inventory;
        const inventory = Object.freeze({ installer, download, installerBytes, executable: shell, uninstaller, payload, files, bytes });
        const verified = { ...release, inventory };
        assertFile(matchesWindowsTransition(intent, verified));
        await verifyWindowsDownload(io, verified.installerPath, verified.inventory);
        await verifyWindowsInstallation(io, executable, verified.inventory);
        return new WindowsReadback(verified);
    }

    get inventory(): Readonly<WindowsInventory> { return this.release.inventory; }
    get savedTask(): string { return this.release.savedTask; }
    get reopenedTask(): string | undefined { return this.release.reopenedTask; }
    get restored(): boolean { return this.savedTask === this.reopenedTask; }

    matches(intent: TransitionRecord): boolean {
        return matchesWindowsTransition(intent, this.release);
    }

    /** Both measurements must concern the same release and saved work.
     * Readiness may add the reopened witness, never replace the original. */
    restoredFrom(before: WindowsReadback): boolean {
        const { releaseId, candidateId, targetId } = before.release;
        return this.restored && this.savedTask === before.savedTask &&
            this.boundTo(releaseId, candidateId, targetId) &&
            (Object.keys(before.inventory) as (keyof WindowsInventory)[]).every(key =>
                this.inventory[key] === before.inventory[key]);
    }

    boundTo(releaseId: string, candidateId: string, targetId: string): boolean {
        return this.release.releaseId === releaseId && this.release.candidateId === candidateId &&
            this.release.targetId === targetId;
    }
}
