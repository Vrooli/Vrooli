import { createHash, generateKeyPairSync, sign, verify, type KeyObject } from "node:crypto";
import { EventEmitter } from "node:events";
import { createReadStream, promises as fs } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createAppStorage, createNodeStorageFileSystem, createNodeStoragePathUtils } from "../app-storage";
import { createDesktopUpdater, type DesktopUpdateClient } from "../desktop-updater";
import { isNewerReleaseVersion } from "../update-apply";
import { createUpdateReceiptHandlers } from "../update-receipt";
import type { InstalledUpdateReceipt, UpdateIntent, UpdateRecoveryFileSystem } from "../update-recovery";
import { createUpdateSession } from "../update-session";
import { createUpdateTrial, type UpdateTrial } from "../update-trial";

const { application, show } = vi.hoisted(() => ({
    application: { isPackaged: true, quit: vi.fn(), relaunch: vi.fn() },
    show: vi.fn<(window: unknown, options?: unknown) => Promise<{ response: number }>>(),
}));
vi.mock("electron", () => ({ app: application, dialog: { showMessageBox: show } }));

const APP_ID = "com.example.portal";
const APP_KEY = "portal";
const CHANNEL = "stable";
const SERVER_URL = `https://fixture.invalid/api/v1/updates/${APP_KEY}/${CHANNEL}`;
// Test-only release authority key. It exists only in this process and is never
// persisted or accepted by shipping desktop builds.
const ephemeralReleaseKey = generateKeyPairSync("rsa", { modulusLength: 2048 });

const recoveryFS: UpdateRecoveryFileSystem = {
    readFile: (filePath, encoding) => fs.readFile(filePath, encoding),
    writeFile: (filePath, content, encoding) => fs.writeFile(filePath, content, encoding),
    rename: (from, to) => fs.rename(from, to),
    unlink: (filePath) => fs.unlink(filePath),
};

type ReleaseFeed = {
    version: string;
    path: string;
    sha512: string;
    releaseDate: string;
    files: Array<{ url: string; sha512: string; size: number }>;
    vrooli: {
        applicationId: string;
        applicationKey: string;
        channel: string;
        platform: string;
        architecture: string;
        artifactRef: string;
        trialId?: string;
    };
};

// Existing platform release-signature envelope (packages/resource-deployment/release_trust.go).
type ReleaseSignatureEnvelope = {
    schema_version: "v1";
    key_id: string;
    algorithm: "rsa-pkcs1v15-sha256";
    signature: string;
};

function sha256Ref(bytes: Buffer): string {
    return "sha256:" + createHash("sha256").update(bytes).digest("hex");
}

function sha512Base64(bytes: Buffer): string {
    return createHash("sha512").update(bytes).digest("base64");
}

function sha512Ref(bytes: Buffer): string {
    return "sha512:" + sha512Base64(bytes);
}

function buildFeed(options: { version: string; bytes: Buffer }): ReleaseFeed {
    const fileName = `Portal-${options.version}.AppImage`;
    const digest = sha512Base64(options.bytes);
    return {
        version: options.version,
        path: fileName,
        sha512: digest,
        releaseDate: "2026-12-29T00:00:00.000Z",
        files: [{ url: fileName, sha512: digest, size: options.bytes.length }],
        vrooli: {
            applicationId: APP_ID,
            applicationKey: APP_KEY,
            channel: CHANNEL,
            platform: process.platform === "win32" ? "win" : process.platform,
            architecture: process.arch,
            artifactRef: `sha512:${digest}`,
        },
    };
}

async function writeSignedRelease(root: string, feed: ReleaseFeed, artifactBytes: Buffer) {
    const dir = path.join(root, "release");
    await fs.mkdir(dir, { recursive: true });
    const metadataBytes = Buffer.from(JSON.stringify(feed), "utf8");
    const signature: ReleaseSignatureEnvelope = {
        schema_version: "v1",
        key_id: "ephemeral-lifecycle-fixture",
        algorithm: "rsa-pkcs1v15-sha256",
        signature: sign("sha256", metadataBytes, ephemeralReleaseKey.privateKey).toString("base64"),
    };
    const metadataPath = path.join(dir, "latest-linux.yml");
    const signaturePath = path.join(dir, "latest-linux.yml.sig.json");
    const artifactPath = path.join(dir, feed.path);
    await Promise.all([
        fs.writeFile(metadataPath, metadataBytes),
        fs.writeFile(signaturePath, JSON.stringify(signature)),
        fs.writeFile(artifactPath, artifactBytes),
    ]);
    return { dir, metadataPath, signaturePath, artifactPath };
}

/** Private, in-process release fixture. No network or external service is used. */
class OfflineReleaseServer {
    readonly metadataUrl = `https://fixture.invalid/api/v1/updates/${APP_KEY}/${CHANNEL}/latest-linux.yml`;
    readonly signatureUrl = this.metadataUrl + ".sig.json";
    readonly artifactUrl: string;
    private readonly routes: Map<string, string>;

    constructor(
        files: { metadataPath: string; signaturePath: string; artifactPath: string },
        feed: ReleaseFeed,
    ) {
        this.artifactUrl = `https://fixture.invalid/releases/${encodeURIComponent(feed.path)}`;
        this.routes = new Map([
            [this.metadataUrl, files.metadataPath],
            [this.signatureUrl, files.signaturePath],
            [this.artifactUrl, files.artifactPath],
        ]);
    }

    async get(url: string): Promise<Response> {
        const filePath = this.routes.get(url);
        if (!filePath) return new Response(null, { status: 404 });
        return new Response(await fs.readFile(filePath), {
            status: 200,
            headers: { "Cache-Control": "no-store", "Content-Type": "application/json" },
        });
    }
}

/** Stands in for electron-updater's feed/download boundary, never a real provider. */
class FixtureUpdateClient extends EventEmitter implements DesktopUpdateClient {
    autoInstallOnAppQuit = true;
    autoDownload = false;
    allowPrerelease = false;
    channel: string | null = null;
    quitAndInstall = vi.fn();
    checkForUpdatesAndNotify = vi.fn(async () => null);
    private feed: ReleaseFeed | undefined;

    constructor(
        private readonly server: OfflineReleaseServer,
        private readonly publicKey: KeyObject,
        private readonly downloadDir: string,
    ) {
        super();
    }

    async checkForUpdates(): Promise<{ isUpdateAvailable: boolean; updateInfo: ReleaseFeed }> {
        this.emit("checking-for-update");
        const metadata = await this.readSignedFeed();
        this.feed = metadata;
        this.emit("update-available", metadata);
        return { isUpdateAvailable: true, updateInfo: metadata };
    }

    async download(): Promise<string> {
        const feed = this.feed;
        if (!feed) throw new Error("no signed release metadata was verified");
        const response = await this.server.get(this.server.artifactUrl);
        if (!response.ok) throw new Error("fixture release artifact unavailable");
        const bytes = Buffer.from(await response.arrayBuffer());
        this.emit("download-progress", { percent: 50 });
        if (sha512Ref(bytes) !== `sha512:${feed.sha512}`) {
            const error = new Error("downloaded release bytes differ from signed metadata");
            this.emit("error", error);
            throw error;
        }
        await fs.mkdir(this.downloadDir, { recursive: true });
        const downloadedFile = path.join(this.downloadDir, feed.path);
        await fs.writeFile(downloadedFile, bytes);
        this.emit("update-downloaded", { ...feed, downloadedFile });
        return downloadedFile;
    }

    private async readSignedFeed(): Promise<ReleaseFeed> {
        const metadataResponse = await this.server.get(this.server.metadataUrl);
        if (!metadataResponse.ok) throw new Error("fixture release metadata unavailable");
        const metadataBytes = Buffer.from(await metadataResponse.arrayBuffer());
        const signatureResponse = await this.server.get(this.server.signatureUrl);
        if (!signatureResponse.ok) throw new Error("fixture release signature unavailable");
        const envelope = await signatureResponse.json() as ReleaseSignatureEnvelope;
        if (envelope.schema_version !== "v1" || envelope.algorithm !== "rsa-pkcs1v15-sha256" || !envelope.key_id.trim()) {
            throw new Error("release metadata signature envelope is invalid");
        }
        const signatureBytes = Buffer.from(envelope.signature, "base64");
        if (!verify("sha256", metadataBytes, this.publicKey, signatureBytes)) {
            throw new Error("release metadata signature is invalid");
        }
        const parsed = JSON.parse(metadataBytes.toString("utf8")) as ReleaseFeed;
        if (!parsed || typeof parsed.version !== "string" || typeof parsed.path !== "string" || typeof parsed.sha512 !== "string") {
            throw new Error("signed release metadata is malformed");
        }
        return parsed;
    }
}

type RecordedEvent = { event: string; details: Record<string, unknown>; level: string | undefined };

function createTelemetry(onEvent?: (event: string, details: Record<string, unknown>) => void | Promise<void>) {
    const events: RecordedEvent[] = [];
    const record = async (event: string, details: Record<string, unknown> = {}, level?: string): Promise<void> => {
        events.push({ event, details, level });
        await onEvent?.(event, details);
    };
    return { events, record };
}

function createRuntime(options: {
    root: string;
    version: string;
    installedExecutable: string;
    downloadDir: string;
    server: OfflineReleaseServer;
    telemetry: ReturnType<typeof createTelemetry>;
    onInstalledDigest?: () => Promise<void> | void;
    trial?: UpdateTrial;
}) {
    const userData = path.join(options.root, "userData");
    const intentPath = path.join(userData, "update-intent.json");
    const receiptPath = path.join(userData, "update-receipt.json");
    const statePath = path.join(userData, "update-state.json");
    const fetchSpy = vi.fn<typeof fetch>(async () => {
        throw new Error("unexpected external request");
    });
    const receipts = createUpdateReceiptHandlers({
        appID: APP_ID,
        installedExecutable: options.installedExecutable,
        openExecutable: (filePath) => createReadStream(filePath),
        recoveryFS,
        getUpdateReceiptPath: () => receiptPath,
        env: {},
        fetch: fetchSpy,
        recordTelemetry: options.telemetry.record,
    });
    const installedExecutableDigest = async () => {
        const digest = await receipts.installedExecutableDigest();
        await options.onInstalledDigest?.();
        return digest;
    };
    const client = new FixtureUpdateClient(options.server, ephemeralReleaseKey.publicKey, options.downloadDir);
    const desktop = createDesktopUpdater({
        ...(options.trial ? { trial: options.trial } : {}),
        appConfig: { ENABLE_AUTO_UPDATER: true, APP_ID, APP_VERSION: options.version },
        updateConfig: { PROVIDER: "generic", CHANNEL, SERVER_URL, AUTO_CHECK: false },
        isUpdateApplyTest: false,
        getMainWindow: () => null,
        getUpdater: () => client,
        recoveryFS,
        getUpdateIntentPath: () => intentPath,
        getUpdateStatePath: () => statePath,
        installedExecutableDigest,
        recordTelemetry: options.telemetry.record,
    });
    const session = createUpdateSession({
        version: options.version,
        installedExecutable: () => options.installedExecutable,
        receipts,
        recoveryFS,
        getUpdateIntentPath: () => intentPath,
        persistUpdateState: desktop.persistUpdateState,
        recordTelemetry: options.telemetry.record,
    });
    return { desktop, session, receipts, client, fetchSpy, intentPath, receiptPath, statePath, userData };
}

async function readJson<T>(filePath: string): Promise<T> {
    return JSON.parse(await fs.readFile(filePath, "utf8")) as T;
}

async function exists(filePath: string): Promise<boolean> {
    try {
        await fs.access(filePath);
        return true;
    } catch {
        return false;
    }
}

function shownOptions(call: unknown[] | undefined): Record<string, unknown> {
    return ((call?.[1] ?? call?.[0]) ?? {}) as Record<string, unknown>;
}

function titleOf(call: unknown[]): string | undefined {
    const title = shownOptions(call).title;
    return typeof title === "string" ? title : undefined;
}

function dialogTitles(): Array<string | undefined> {
    return show.mock.calls.map(call => titleOf(call));
}

const roots: string[] = [];

beforeEach(() => {
    application.isPackaged = true;
    application.quit.mockClear();
    application.relaunch.mockClear();
    show.mockReset();
    show.mockResolvedValue({ response: 0 });
});

afterEach(async () => {
    application.isPackaged = true;
    show.mockReset();
    vi.unstubAllEnvs();
    await Promise.all(roots.splice(0).map(root => fs.rm(root, { recursive: true, force: true })));
});

async function createScenario(options: { feed?: (feed: ReleaseFeed) => void; successor?: Buffer } = {}) {
    const root = await fs.mkdtemp(path.join(tmpdir(), "desktop-auth-lifecycle-"));
    roots.push(root);
    const installRoot = path.join(root, "install");
    const userData = path.join(root, "userData");
    const downloadDir = path.join(root, "downloads");
    await fs.mkdir(installRoot, { recursive: true });
    await fs.mkdir(userData, { recursive: true });
    const installedExecutable = path.join(installRoot, "Portal.AppImage");
    const predecessor = Buffer.from("fixture predecessor AppImage v1.0.0\n");
    const successor = options.successor ?? Buffer.from("fixture successor AppImage v1.1.0\n");
    await fs.writeFile(installedExecutable, predecessor);
    await fs.chmod(installedExecutable, 0o755);

    const storage = createAppStorage(createNodeStorageFileSystem(fs), createNodeStoragePathUtils(path), { userDataPath: userData });
    await storage.writeFile("conversation/draft.json", JSON.stringify({ thread: "synthetic-user-thread", draft: "preserve me" }));

    const fromVersion = "1.0.0";
    const toVersion = "1.1.0";
    const feed = buildFeed({ version: toVersion, bytes: successor });
    options.feed?.(feed);
    const release = await writeSignedRelease(root, feed, successor);
    const server = new OfflineReleaseServer(release, feed);
    const telemetry = createTelemetry();
    const runtime = createRuntime({
        root, version: fromVersion, installedExecutable, downloadDir, server, telemetry,
    });
    return {
        root, installRoot, userData, downloadDir, installedExecutable, predecessor, successor,
        storage, feed, release, server, telemetry, runtime, fromVersion, toVersion,
    };
}

async function readDraft(userData: string): Promise<string | null> {
    const storage = createAppStorage(createNodeStorageFileSystem(fs), createNodeStoragePathUtils(path), { userDataPath: userData });
    return storage.readTextFile("conversation/draft.json");
}

describe("authenticated desktop update lifecycle", () => {
    it("promotes only newer full release versions using the shared version contract", () => {
        expect(isNewerReleaseVersion("1.1.0", "1.0.0")).toBe(true);
        expect(isNewerReleaseVersion("1.0.0", "1.0.0")).toBe(false);
        expect(isNewerReleaseVersion("0.9.0", "1.0.0")).toBe(false);
        expect(isNewerReleaseVersion("1.0.0", "1.0.0-rc.2")).toBe(true);
        expect(isNewerReleaseVersion("1.0.0-rc.10", "1.0.0-rc.2")).toBe(true);
        expect(isNewerReleaseVersion("1.0.0+build.2", "1.0.0+build.1")).toBe(false);
        expect(isNewerReleaseVersion("1.0", "0.9.0")).toBe(false);
        expect(isNewerReleaseVersion("v1.1.0", "1.0.0")).toBe(false);
    });

    it("runs signed metadata through download, verified installation, relaunch recovery and healthy receipt", async () => {
        const fixture = await createScenario();
        vi.stubEnv("APPIMAGE", fixture.installedExecutable);
        await fixture.runtime.session.recoverUpdateIntent();
        expect(await exists(fixture.runtime.intentPath)).toBe(false);

        fixture.runtime.desktop.setupAutoUpdater();
        await fixture.runtime.desktop.checkForUpdatesManually();
        expect(dialogTitles()).toContain("Update Available");
        await vi.waitFor(async () => {
            expect(await readJson<{ state: string }>(fixture.runtime.statePath)).toMatchObject({ state: "offered" });
        }, { timeout: 3000 });

        await fixture.runtime.client.download();
        await vi.waitFor(() => {
            expect(application.relaunch).toHaveBeenCalledTimes(1);
            expect(application.quit).toHaveBeenCalledTimes(1);
        }, { timeout: 5000 });

        expect(application.relaunch).toHaveBeenCalledWith({
            execPath: fixture.installedExecutable,
            args: ["--appimage-extract-and-run", ...process.argv.slice(1).filter(arg => arg !== "--appimage-extract-and-run")],
        });
        expect(fixture.runtime.client.quitAndInstall).not.toHaveBeenCalled();
        const installedBytes = await fs.readFile(fixture.installedExecutable);
        expect(installedBytes).toEqual(fixture.successor);
        expect(sha512Ref(installedBytes)).toBe(fixture.feed.vrooli.artifactRef);
        expect((await fs.stat(fixture.installedExecutable)).mode & 0o111).not.toBe(0);
        expect(await fs.readdir(fixture.installRoot)).toEqual(["Portal.AppImage"]);

        const intent = await readJson<UpdateIntent>(fixture.runtime.intentPath);
        expect(intent).toMatchObject({
            schemaVersion: 1,
            state: "applying",
            applicationId: APP_ID,
            channel: CHANNEL,
            platform: process.platform,
            arch: process.arch,
            fromVersion: fixture.fromVersion,
            toVersion: fixture.toVersion,
            fromArtifactRef: sha256Ref(fixture.predecessor),
            toArtifactRef: sha512Ref(fixture.successor),
        });
        const appliedState = await readJson<{ state: string; transitions: Array<{ state: string }> }>(fixture.runtime.statePath);
        expect(appliedState.state).toBe("installing");
        expect(appliedState.transitions.map(entry => entry.state)).toEqual([
            "offered", "downloading", "verified", "apply_pending", "applying", "installing",
        ]);
        expect(await readDraft(fixture.userData)).toBe(JSON.stringify({ thread: "synthetic-user-thread", draft: "preserve me" }));
        expect(fixture.runtime.fetchSpy).not.toHaveBeenCalled();

        const successorTelemetry = createTelemetry();
        const successor = createRuntime({
            root: fixture.root, version: fixture.toVersion, installedExecutable: fixture.installedExecutable,
            downloadDir: fixture.downloadDir, server: fixture.server, telemetry: successorTelemetry,
        });
        await successor.session.recoverUpdateIntent();
        expect(await readJson<{ state: string }>(fixture.runtime.statePath)).toMatchObject({ state: "relaunched" });
        expect(await exists(fixture.runtime.receiptPath)).toBe(false);
        expect(successorTelemetry.events.map(event => event.event)).toContain("update_recovery_applied");

        await successor.session.finalizeUpdateReceipt();
        const receipt = await readJson<InstalledUpdateReceipt>(fixture.runtime.receiptPath);
        expect(receipt).toMatchObject({
            schemaVersion: 1,
            outcome: "applied",
            health: "passed",
            applicationId: APP_ID,
            channel: CHANNEL,
            platform: process.platform,
            arch: process.arch,
            fromVersion: fixture.fromVersion,
            toVersion: fixture.toVersion,
            fromArtifactRef: sha256Ref(fixture.predecessor),
            toArtifactRef: sha512Ref(fixture.successor),
            installedExecutable: fixture.installedExecutable,
            installedExecutableDigest: sha256Ref(fixture.successor),
            installedArtifactRef: sha512Ref(fixture.successor),
        });
        expect(Object.keys(receipt)).not.toContain("windows");
        const healthyState = await readJson<{ state: string; transitions: Array<{ state: string }> }>(fixture.runtime.statePath);
        expect(healthyState.state).toBe("healthy");
        expect(healthyState.transitions.map(entry => entry.state)).toEqual([
            "offered", "downloading", "verified", "apply_pending", "applying", "installing", "relaunched", "healthy",
        ]);
        expect(await exists(fixture.runtime.intentPath)).toBe(false);
        expect(successor.fetchSpy).not.toHaveBeenCalled();
        expect(await readDraft(fixture.userData)).toBe(JSON.stringify({ thread: "synthetic-user-thread", draft: "preserve me" }));
    });

    it("rejects tampered signed release metadata before offering or installing", async () => {
        const fixture = await createScenario();
        vi.stubEnv("APPIMAGE", fixture.installedExecutable);
        await fs.writeFile(fixture.release.metadataPath, JSON.stringify({ ...fixture.feed, version: "1.1.1" }));

        fixture.runtime.desktop.setupAutoUpdater();
        await fixture.runtime.desktop.checkForUpdatesManually();

        expect(dialogTitles()).toContain("Update Check Failed");
        expect(dialogTitles()).not.toContain("Update Available");
        expect(await readJson<{ state: string }>(fixture.runtime.statePath)).toMatchObject({ state: "failed" });
        expect(await exists(fixture.runtime.intentPath)).toBe(false);
        expect(await exists(fixture.runtime.receiptPath)).toBe(false);
        expect(await fs.readFile(fixture.installedExecutable)).toEqual(fixture.predecessor);
        expect(await readDraft(fixture.userData)).toBe(JSON.stringify({ thread: "synthetic-user-thread", draft: "preserve me" }));
        expect(application.relaunch).not.toHaveBeenCalled();
        expect(application.quit).not.toHaveBeenCalled();
        expect(fixture.telemetry.events.map(event => event.event)).not.toContain("update_verified");
    });

    it("rejects substituted release bytes after signed metadata verification without replacing the predecessor", async () => {
        const fixture = await createScenario();
        vi.stubEnv("APPIMAGE", fixture.installedExecutable);
        await fs.writeFile(fixture.release.artifactPath, Buffer.from("unapproved successor bytes"));

        fixture.runtime.desktop.setupAutoUpdater();
        await fixture.runtime.desktop.checkForUpdatesManually();
        expect(dialogTitles()).toContain("Update Available");
        await expect(fixture.runtime.client.download()).rejects.toThrow("signed metadata");
        await vi.waitFor(async () => {
            expect(await readJson<{ state: string }>(fixture.runtime.statePath)).toMatchObject({ state: "failed" });
        }, { timeout: 3000 });

        expect(await exists(fixture.runtime.intentPath)).toBe(false);
        expect(await exists(fixture.runtime.receiptPath)).toBe(false);
        expect(await fs.readFile(fixture.installedExecutable)).toEqual(fixture.predecessor);
        expect(await fs.readdir(fixture.installRoot)).toEqual(["Portal.AppImage"]);
        expect(await readDraft(fixture.userData)).toBe(JSON.stringify({ thread: "synthetic-user-thread", draft: "preserve me" }));
        expect(application.relaunch).not.toHaveBeenCalled();
        expect(application.quit).not.toHaveBeenCalled();
        expect(fixture.telemetry.events.map(event => event.event)).not.toContain("update_verified");
    });

    const identityCases: Array<{ name: string; mutate: (feed: ReleaseFeed) => void; reason: string }> = [
        {
            name: "application identity",
            mutate: feed => { feed.vrooli.applicationId = "com.example.other"; },
            reason: "application identity mismatch",
        },
        {
            name: "channel",
            mutate: feed => { feed.vrooli.channel = "beta"; },
            reason: "update channel mismatch",
        },
        {
            name: "platform",
            mutate: feed => { feed.vrooli.platform = process.platform === "win32" ? "linux" : "win"; },
            reason: "target platform mismatch",
        },
        {
            name: "architecture",
            mutate: feed => { feed.vrooli.architecture = process.arch === "arm64" ? "x64" : "arm64"; },
            reason: "target architecture mismatch",
        },
        {
            name: "artifact binding",
            mutate: feed => { feed.vrooli.artifactRef = "sha512:" + "A".repeat(86) + "=="; },
            reason: "artifact digest mismatch",
        },
        {
            name: "downgrade",
            mutate: feed => {
                feed.version = "0.9.0";
                feed.path = "Portal-0.9.0.AppImage";
                const [file] = feed.files;
                if (file) file.url = feed.path;
            },
            reason: "successor version must be newer than the installed version",
        },
    ];

    for (const testCase of identityCases) {
        it(`rejects a signed ${testCase.name} offer before download or install`, async () => {
            const fixture = await createScenario({ feed: testCase.mutate });
            vi.stubEnv("APPIMAGE", fixture.installedExecutable);

            fixture.runtime.desktop.setupAutoUpdater();
            await fixture.runtime.desktop.checkForUpdatesManually();

            expect(dialogTitles()).toContain("Update Check Failed");
            expect(dialogTitles()).not.toContain("Update Available");
            const state = await readJson<{ state: string; reason?: string }>(fixture.runtime.statePath);
            expect(state).toMatchObject({ state: "failed", reason: testCase.reason });
            expect(await exists(fixture.runtime.intentPath)).toBe(false);
            expect(await exists(fixture.runtime.receiptPath)).toBe(false);
            expect(await fs.readFile(fixture.installedExecutable)).toEqual(fixture.predecessor);
            expect(await readDraft(fixture.userData)).toBe(JSON.stringify({ thread: "synthetic-user-thread", draft: "preserve me" }));
            expect(application.relaunch).not.toHaveBeenCalled();
            expect(application.quit).not.toHaveBeenCalled();
            expect(fixture.telemetry.events.map(event => event.event)).not.toContain("update_verified");
            expect(fixture.telemetry.events.map(event => event.event)).not.toContain("update_apply_requested");
        });
    }

    it("rejects a downgrade or substituted identity in an update-downloaded event before apply", async () => {
        const fixture = await createScenario();
        vi.stubEnv("APPIMAGE", fixture.installedExecutable);
        fixture.runtime.desktop.setupAutoUpdater();
        await fs.mkdir(fixture.downloadDir, { recursive: true });
        const downloadedFile = path.join(fixture.downloadDir, fixture.feed.path);
        await fs.writeFile(downloadedFile, fixture.successor);
        fixture.runtime.client.emit("update-downloaded", {
            ...fixture.feed,
            version: "0.9.0",
            downloadedFile,
        });
        await vi.waitFor(async () => {
            expect(await readJson<{ state: string }>(fixture.runtime.statePath)).toMatchObject({ state: "failed" });
        }, { timeout: 3000 });
        const rejected = fixture.telemetry.events.find(event => event.event === "update_rejected");
        expect(rejected?.details.reason).toBe("successor version must be newer than the installed version");
        expect(await exists(fixture.runtime.intentPath)).toBe(false);
        expect(await fs.readFile(fixture.installedExecutable)).toEqual(fixture.predecessor);
        expect(await readDraft(fixture.userData)).toBe(JSON.stringify({ thread: "synthetic-user-thread", draft: "preserve me" }));
        expect(application.relaunch).not.toHaveBeenCalled();
        expect(application.quit).not.toHaveBeenCalled();
    });

    it("keeps the predecessor and saved file after a forced install failure and records interrupted recovery", async () => {
        const fixture = await createScenario();
        vi.stubEnv("APPIMAGE", fixture.installedExecutable);
        const downloadedPath = path.join(fixture.downloadDir, fixture.feed.path);
        let tampered = false;
        const runtime = createRuntime({
            root: fixture.root, version: fixture.fromVersion, installedExecutable: fixture.installedExecutable,
            downloadDir: fixture.downloadDir, server: fixture.server, telemetry: fixture.telemetry,
            onInstalledDigest: async () => {
                if (tampered) return;
                tampered = true;
                await fs.writeFile(downloadedPath, Buffer.from("corrupted after updater verification"));
            },
        });

        runtime.desktop.setupAutoUpdater();
        await runtime.desktop.checkForUpdatesManually();
        await runtime.client.download();
        await vi.waitFor(() => {
            expect(fixture.telemetry.events.map(event => event.event)).toContain("update_apply_failed");
        }, { timeout: 5000 });
        await vi.waitFor(async () => {
            expect(await readJson<{ state: string }>(runtime.statePath)).toMatchObject({ state: "failed" });
        }, { timeout: 5000 });

        expect(application.relaunch).not.toHaveBeenCalled();
        expect(application.quit).not.toHaveBeenCalled();
        const failedIntent = await readJson<UpdateIntent>(runtime.intentPath);
        expect(failedIntent).toMatchObject({
            state: "applying",
            fromVersion: fixture.fromVersion,
            toVersion: fixture.toVersion,
            fromArtifactRef: sha256Ref(fixture.predecessor),
            toArtifactRef: sha512Ref(fixture.successor),
        });
        expect(await fs.readFile(fixture.installedExecutable)).toEqual(fixture.predecessor);
        expect(await fs.readdir(fixture.installRoot)).toEqual(["Portal.AppImage"]);
        expect(await readDraft(fixture.userData)).toBe(JSON.stringify({ thread: "synthetic-user-thread", draft: "preserve me" }));

        const restartTelemetry = createTelemetry();
        const restarted = createRuntime({
            root: fixture.root, version: fixture.fromVersion, installedExecutable: fixture.installedExecutable,
            downloadDir: fixture.downloadDir, server: fixture.server, telemetry: restartTelemetry,
        });
        await restarted.session.recoverUpdateIntent();
        const receipt = await readJson<InstalledUpdateReceipt>(restarted.receiptPath);
        expect(receipt).toMatchObject({
            schemaVersion: 1,
            outcome: "interrupted",
            health: "failed",
            fromVersion: fixture.fromVersion,
            toVersion: fixture.toVersion,
            installedExecutable: fixture.installedExecutable,
            installedExecutableDigest: sha256Ref(fixture.predecessor),
            installedArtifactRef: sha512Ref(fixture.predecessor),
            reason: "successor did not relaunch",
        });
        expect(await readJson<{ state: string }>(restarted.statePath)).toMatchObject({ state: "recovering" });
        expect(await exists(restarted.intentPath)).toBe(false);
        expect(restartTelemetry.events.map(event => event.event)).toContain("update_recovery_interrupted");
        expect(await fs.readFile(fixture.installedExecutable)).toEqual(fixture.predecessor);
        expect(await readDraft(fixture.userData)).toBe(JSON.stringify({ thread: "synthetic-user-thread", draft: "preserve me" }));
        expect(restarted.fetchSpy).not.toHaveBeenCalled();
    });

    it("rolls back a trial after launch failure while preserving the original AppImage and saved file", async () => {
        const fixture = await createScenario({
            feed: feed => { feed.vrooli.trialId = "7"; },
        });
        vi.stubEnv("APPIMAGE", fixture.installedExecutable);
        const signals: Array<{ event: string; artifact_id: number }> = [];
        const send = vi.fn(async (_url: Parameters<typeof fetch>[0], init?: RequestInit) => {
            signals.push(JSON.parse(String(init?.body)));
            return new Response(null, { status: 204 });
        });
        const trial = createUpdateTrial({
            userData: fixture.userData,
            image: fixture.installedExecutable,
            version: fixture.fromVersion,
            server: SERVER_URL,
            send,
        });
        trial.setEnabled(true);
        const runtime = createRuntime({
            root: fixture.root, version: fixture.fromVersion, installedExecutable: fixture.installedExecutable,
            downloadDir: fixture.downloadDir, server: fixture.server, telemetry: fixture.telemetry, trial,
        });
        runtime.desktop.setupAutoUpdater();
        await runtime.desktop.checkForUpdatesManually();
        await runtime.client.download();
        await vi.waitFor(() => {
            expect(application.relaunch).toHaveBeenCalledTimes(1);
            expect(application.quit).toHaveBeenCalledTimes(1);
        }, { timeout: 5000 });

        const staged = JSON.parse(await fs.readFile(path.join(fixture.userData, "update-trial.json"), "utf8")) as { original: string };
        expect(staged.original).toBe(fixture.installedExecutable);
        expect(await fs.readFile(fixture.installedExecutable)).toEqual(fixture.predecessor);
        const candidate = fixture.installedExecutable + ".trial-7.AppImage";
        expect(await fs.readFile(candidate)).toEqual(fixture.successor);
        expect(application.relaunch).toHaveBeenCalledWith(expect.objectContaining({ execPath: "/bin/sh" }));

        // A failed successor launch returns the original shortcut to service.
        await createUpdateTrial({
            userData: fixture.userData,
            image: fixture.installedExecutable,
            version: fixture.fromVersion,
            server: SERVER_URL,
            send,
        }).finish(false);
        expect(signals).toEqual([
            { event: "applying", artifact_id: 7 },
            { event: "failed", artifact_id: 7 },
        ]);
        expect(await exists(path.join(fixture.userData, "update-trial.json"))).toBe(false);
        expect(await fs.readFile(fixture.installedExecutable)).toEqual(fixture.predecessor);

        const restartTelemetry = createTelemetry();
        const restarted = createRuntime({
            root: fixture.root, version: fixture.fromVersion, installedExecutable: fixture.installedExecutable,
            downloadDir: fixture.downloadDir, server: fixture.server, telemetry: restartTelemetry,
        });
        await restarted.session.recoverUpdateIntent();
        expect(await readJson<InstalledUpdateReceipt>(restarted.receiptPath)).toMatchObject({
            outcome: "interrupted",
            health: "failed",
            toVersion: fixture.toVersion,
            installedExecutableDigest: sha256Ref(fixture.predecessor),
        });
        expect(await exists(restarted.intentPath)).toBe(false);
        expect(await readDraft(fixture.userData)).toBe(JSON.stringify({ thread: "synthetic-user-thread", draft: "preserve me" }));
        expect(restarted.fetchSpy).not.toHaveBeenCalled();
    });
});
