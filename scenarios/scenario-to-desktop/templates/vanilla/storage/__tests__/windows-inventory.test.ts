import { createHash } from "node:crypto";
import { promises as fs } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { createUpdateReceiptHandlers } from "../update-receipt";
import {
    classifyUpdateRecovery, createUpdateStateWriter, type InstalledUpdateReceipt, type UpdateIntent,
    type UpdateRecoveryFileSystem, writeUpdateIntent, readUpdateIntent,
} from "../update-recovery";
import { createUpdateSession } from "../update-session";
import {
    type ApprovedWindowsRelease, createRemovalInventory, removalInventory, windowsInventory,
    validWindowsInventory, verifyFinalizedWindowsPayload, verifyWindowsInstallation,
} from "../windows-inventory";

const hash = (s: string) => "sha256:" + createHash("sha256").update(s).digest("hex");
const target = {
    applicationId: "example", channel: "early", arch: process.arch,
    fromVersion: "1.2.0", toVersion: "1.3.0", fromArtifactRef: hash("before"),
};
const setup = "downloaded installer";
const download = "sha512:" + createHash("sha512").update(setup).digest("base64");
const intent: UpdateIntent = {
    ...target, schemaVersion: 1, platform: "win32", toArtifactRef: download,
    nonce: "unique-trial-0", requestedAt: "2026-12-24T12:00:00Z",
};
const files: ReadonlyArray<readonly [name: string, data: string]> = [
    ["Example.exe", "installed shell"],
    ["resources/app.asar", "renderer"],
    ["resources/bin/service.exe", "service"],
    ["resources/runtime.exe", "runtime"],
    ["resources/é.test", "user interface"],
];
const uninstallFile: readonly [name: string, data: string] = ["Uninstall Example.exe", "uninstall"];
const payload = files.map(([name, data]) => [hash(data).slice(7), Buffer.byteLength(data), name].join("\t") + "\n").join("");
const inputs = {
    "windows.executable_sha256": hash("installed shell"),
    "windows.uninstaller_sha256": hash("uninstall"),
    "windows.payload_sha256": hash(payload),
    "windows.payload_bytes": String(files.reduce((n, [, data]) => n + Buffer.byteLength(data), 0)),
    "windows.payload_files": String(files.length),
};
const inventory = windowsInventory(hash(setup), download, Buffer.byteLength(setup), inputs);
let tmp: string, root: string, exe: string, approval: ApprovedWindowsRelease;
beforeEach(async () => {
    tmp = await fs.mkdtemp(join(tmpdir(), "windows-release-"));
    root = join(tmp, "installed");
    exe = join(root, "Example.exe");
    approval = {
        ...target, inventory, releaseId: "release", candidateId: "candidate", targetId: "target",
        installerPath: join(tmp, "installer.exe"), savedTask: hash("saved task"), reopenedTask: hash("saved task"),
    };
    await fs.writeFile(approval.installerPath, setup);
    for (const [name, data] of [...files, uninstallFile]) {
        const path = join(root, name);
        await fs.mkdir(dirname(path), { recursive: true });
        await fs.writeFile(path, data);
    }
});
afterEach(async () => { await fs.rm(tmp, { recursive: true, force: true }); });

function fixture(owner = true) {
    const report = vi.fn<typeof fetch>(async () => Response.json({ releaseId: "release", accepted: true }));
    const receipt: InstalledUpdateReceipt = {
        schemaVersion: 1, ...target, platform: "win32", toArtifactRef: download,
        observedAt: intent.requestedAt, outcome: "applied", health: "passed",
        installedExecutable: exe, installedExecutableDigest: inventory.executable, installedArtifactRef: inventory.payload,
    };
    const file = join(tmp, "result.json");
    const windowsOwner = owner ? { files: fs, approve: async () => approval } : undefined;
    const handlers = createUpdateReceiptHandlers({
        appID: target.applicationId, installedExecutable: exe,
        async *openExecutable() { yield await fs.readFile(exe); },
        ...(windowsOwner ? { windowsOwner } : {}),
        recoveryFS: fs, getUpdateReceiptPath: () => file,
        env: {
            DEPLOYMENT_MANAGER_URL: "https://fixture.invalid", DEPLOYMENT_MANAGER_RELEASE_ID: "release",
            DEPLOYMENT_MANAGER_CANDIDATE_ID: "candidate", DEPLOYMENT_MANAGER_TARGET_ID: "target",
            DEPLOYMENT_MANAGER_RECEIPT_TOKEN: "local-test",
        },
        fetch: report, recordTelemetry: async () => {},
    });
    return { ...handlers, receipt, file, report };
}

it("separates the signed download, installed payload, uninstaller and deployment receipt", async () => {
    const { inspectUpdate, persistUpdateReceipt, receipt, file, report } = fixture();
    const { artifactRef, windows } = await inspectUpdate(intent);
    expect(artifactRef).toBe(hash(payload));
    expect(classifyUpdateRecovery(intent, target.toVersion, artifactRef, windows)).toBe("applied");
    expect(classifyUpdateRecovery(intent, target.fromVersion, artifactRef, windows)).toBe("unknown");
    expect(classifyUpdateRecovery(intent, target.fromVersion, target.fromArtifactRef)).toBe("interrupted");
    expect(classifyUpdateRecovery(intent, target.toVersion, download, windows)).toBe("unknown");
    expect(classifyUpdateRecovery({ ...intent, applicationId: "other" }, target.toVersion, artifactRef, windows)).toBe("unknown");
    await expect(persistUpdateReceipt(receipt, windows)).resolves.toBe(true);
    const encoded = await fs.readFile(file, "utf8");
    expect(JSON.parse(encoded)).toEqual({ ...receipt, windows: inventory });
    expect(encoded).not.toContain(approval.installerPath);
    expect(encoded).not.toContain(approval.savedTask);
    const request = String(report.mock.calls[0]?.[1]?.body);
    const evidence = JSON.parse(request).receipt;
    expect(evidence.observedAt).toEqual(receipt.observedAt);
    expect(evidence.predecessorRef).toBe(target.fromArtifactRef);
    expect(evidence.successorDigest).toBe(hash(setup));
    expect(evidence.windows).toEqual({
        ...inventory, fromVersion: receipt.fromVersion,
        savedTask: hash("saved task"), reopenedTask: hash("saved task"),
    });
    expect(request).not.toContain(approval.installerPath);
    expect(request).not.toContain("saved task");
});

it("never treats local data or a matching executable digest as release authorization", async () => {
    const { inspectUpdate, persistUpdateReceipt, receipt, file, report } = fixture(false);
    const marker = join(tmp, "intent.json");
    const local = { ...intent, inventory, windows: approval };
    await writeUpdateIntent(fs, marker, local);
    expect(await readUpdateIntent(fs, marker)).toEqual(intent);
    expect(await inspectUpdate(local)).toEqual({});
    for (const platform of ["win32", "windows", "win"]) {
        expect(classifyUpdateRecovery({ ...intent, platform }, target.toVersion, download)).toBe("unknown");
        await expect(persistUpdateReceipt({ ...receipt, platform, installedArtifactRef: download })).resolves.toBe(false);
    }
    expect(report).not.toHaveBeenCalled();
    await expect(fs.stat(file)).rejects.toMatchObject({ code: "ENOENT" });
});

it("requires a fresh read of the approved target and the same saved result after readiness", async () => {
    const { inspectUpdate, persistUpdateReceipt, receipt, report } = fixture();
    expect(await inspectUpdate({ ...intent, arch: "wrong" })).toEqual({});
    expect(await inspectUpdate({ ...intent, channel: "other" })).toEqual({});
    expect(await inspectUpdate({ ...intent, fromArtifactRef: hash("other") })).toEqual({});
    approval.reopenedTask = hash("wrong task");
    const result = await inspectUpdate(intent);
    expect(result.windows?.restored).toBe(false);
    await expect(persistUpdateReceipt(receipt, result.windows)).resolves.toBe(false);
    approval.reopenedTask = approval.savedTask;
    approval.targetId = "different target";
    const wrongTarget = await inspectUpdate(intent);
    await expect(persistUpdateReceipt(receipt, wrongTarget.windows)).resolves.toBe(false);
    await fs.appendFile(approval.installerPath, "stale");
    expect(await inspectUpdate(intent)).toEqual({});
    await fs.writeFile(approval.installerPath, setup);
    const valid = await inspectUpdate(intent);
    await expect(persistUpdateReceipt({ ...receipt, installedExecutableDigest: hash("bad") }, valid.windows)).resolves.toBe(false);
    await fs.writeFile(join(root, "resources/runtime.exe"), "changed");
    expect(await inspectUpdate(intent)).toEqual({});
    expect(report).not.toHaveBeenCalled();
});

it.each([...files.map(row => row[0]), "Uninstall Example.exe", "extra.dll"])("refuses a changed or extra %s", async name => {
    await fs.writeFile(join(root, name), "other");
    await expect(verifyWindowsInstallation(fs, exe, inventory)).rejects.toThrow();
});

it("requires exact bounded frozen inputs and distinct hashes", () => {
    for (const key of Object.keys(inputs)) {
        expect(() => windowsInventory(hash(setup), download, setup.length, { ...inputs, [key]: "" })).toThrow();
    }
    for (const change of [{ installer: inventory.executable }, { bytes: 2 ** 34 }, { files: 1.5 }, { extra: "ignored" }]) {
        expect(validWindowsInventory({ ...inventory, ...change })).toBe(false);
    }
});

it("records exact installed children and shares hashes with the canonical file inventory", async () => {
    const uninstaller = join(root, "Uninstall Example.exe");
    await fs.rename(uninstaller, join(tmp, "later.exe"));
    const list = await createRemovalInventory(fs, exe);
    expect(list.toString("utf16le")).toBe([
        "D\t3\t.",
        "D\t5\tresources",
        "D\t1\tresources\\bin",
        ...files.map(([path, content]) =>
            [hash(content).slice(7), Buffer.byteLength(content), path.replace(/\//g, "\\")].join("\t")),
        "END", "",
    ].join("\r\n"));
    await fs.writeFile(join(root, removalInventory), list);
    await fs.rename(join(tmp, "later.exe"), uninstaller);
    const guardHash = createHash("sha256").update(list).digest("hex");
    const lines = [...payload.trimEnd().split("\n"), [guardHash, list.byteLength, removalInventory].join("\t")];
    const linePath = (line: string): string => {
        const path = line.split("\t")[2];
        if (path === undefined) throw new Error("inventory line is missing its path");
        return path;
    };
    lines.sort((a, b) => Buffer.compare(Buffer.from(linePath(a)), Buffer.from(linePath(b))));
    const expected = {
        ...inventory, bytes: inventory.bytes + list.byteLength, files: inventory.files + 1,
        payload: hash(lines.join("\n") + "\n"),
    };
    await expect(verifyWindowsInstallation(fs, exe, expected)).resolves.toBe(expected.payload);
    await fs.mkdir(join(root, "resources", "personal"));
    await expect(verifyWindowsInstallation(fs, exe, expected)).rejects.toThrow();
});

it.each(["Uninstall Example.exe", removalInventory])("cannot adopt a pre-existing %s into a fresh manifest", async name => {
    if (name === removalInventory) {
        await fs.rename(join(root, "Uninstall Example.exe"), join(tmp, "later.exe"));
        await fs.writeFile(join(root, name), "unknown");
    }
    await expect(createRemovalInventory(fs, exe)).rejects.toThrow();
});

it("observes a late archive helper even when it appears after the initial package scan", async () => {
    await fs.rename(join(root, "Uninstall Example.exe"), join(tmp, "later.exe"));
    const list = await createRemovalInventory(fs, exe);
    const pin = createHash("sha256").update(list).digest("hex");
    await fs.writeFile(join(root, removalInventory), list);
    await expect(verifyFinalizedWindowsPayload(fs, exe, pin)).resolves.toBeUndefined();
    await expect(verifyFinalizedWindowsPayload(fs, exe, "a".repeat(64))).rejects.toThrow();
    await fs.writeFile(join(root, "resources/elevate.exe"), "updater helper");
    await expect(verifyFinalizedWindowsPayload(fs, exe, pin)).rejects.toThrow();
});

async function recovery(version = target.toVersion, authorized = true, recoveryFS: UpdateRecoveryFileSystem = fs) {
    const marker = join(tmp, "intent.json");
    const stateFile = join(tmp, "state.json");
    const receipts = fixture(authorized);
    const events: string[] = [];
    await writeUpdateIntent(fs, marker, intent);
    function startup() {
        const writeState = createUpdateStateWriter(fs, stateFile);
        return createUpdateSession({
            version, installedExecutable: () => exe,
            receipts, recoveryFS, getUpdateIntentPath: () => marker,
            persistUpdateState: (state, fields) => writeState({
                ...fields, schemaVersion: 1, state, observedAt: intent.requestedAt,
            }),
            recordTelemetry: async event => { events.push(event); },
        });
    }
    return {
        marker, startup, events, ...receipts,
        result: async () => JSON.parse(await fs.readFile(receipts.file, "utf8")),
        state: async () => JSON.parse(await fs.readFile(stateFile, "utf8")).state,
    };
}

it("requires independent launch and ready measurements of the original saved work", async () => {
    const fixture = await recovery();
    delete approval.reopenedTask;
    const app = fixture.startup();
    await app.recoverUpdateIntent();
    expect(await fixture.state()).toBe("relaunched");
    await expect(fixture.result()).rejects.toMatchObject({ code: "ENOENT" });
    expect(fixture.report).not.toHaveBeenCalled();
    approval.reopenedTask = approval.savedTask;
    await app.finalizeUpdateReceipt();
    expect(await fixture.state()).toBe("healthy");
    expect(await fixture.result()).toMatchObject({ health: "passed", outcome: "applied", windows: inventory });
    expect(await readUpdateIntent(fs, fixture.marker)).toBeNull();
    expect(fixture.report).toHaveBeenCalledOnce();
});

it.each(["work", "release", "payload", "installer"])("refuses changed %s between relaunch and readiness", async change => {
    const fixture = await recovery();
    const app = fixture.startup();
    await app.recoverUpdateIntent();
    expect(await fixture.state()).toBe("relaunched");
    if (change === "work") approval.savedTask = approval.reopenedTask = hash("different work");
    if (change === "release") approval.releaseId = "another";
    if (change === "payload") await fs.writeFile(join(root, "resources/app.asar"), "damaged");
    if (change === "installer") await fs.writeFile(approval.installerPath, "truncated");
    await app.finalizeUpdateReceipt();
    expect(await fixture.state()).toBe("failed");
    expect(await fixture.result()).toMatchObject({ health: "failed", outcome: "unknown" });
    expect(fixture.report).not.toHaveBeenCalled();
});

it("leaves local success pending after a wrong acknowledgement and rechecks on the next start", async () => {
    const fixture = await recovery();
    const first = fixture.startup();
    fixture.report.mockResolvedValueOnce(Response.json({ releaseId: "other", accepted: true }));
    await first.recoverUpdateIntent();
    await first.finalizeUpdateReceipt();
    expect(await fixture.result()).toMatchObject({ health: "passed", outcome: "applied" });
    expect(await fixture.state()).toBe("relaunched");
    expect(await readUpdateIntent(fs, fixture.marker)).toEqual(intent);
    approval.inventory = Object.assign({ ownerOnly: "private value" }, Object.fromEntries(
        Object.entries(approval.inventory).reverse(),
    )) as unknown as typeof inventory;
    const next = fixture.startup();
    await next.recoverUpdateIntent();
    await next.finalizeUpdateReceipt();
    expect(await fixture.state()).toBe("healthy");
    expect(await readUpdateIntent(fs, fixture.marker)).toBeNull();
    expect(fixture.report).toHaveBeenCalledTimes(2);
    const [firstCall, secondCall] = fixture.report.mock.calls;
    expect(firstCall).toBeDefined();
    expect(secondCall).toBeDefined();
    if (!firstCall || !secondCall) throw new Error("report calls missing");
    expect(firstCall[1]?.body).toEqual(secondCall[1]?.body);
    expect(String(secondCall[1]?.body)).not.toContain("private value");
    expect(await fs.readFile(fixture.file, "utf8")).not.toContain("ownerOnly");
});

it("gives independent installations different retry identities without disclosing their nonces", async () => {
    const fixture = await recovery();
    for (const nonce of ["account-first", "account-second"]) {
        await writeUpdateIntent(fs, fixture.marker, { ...intent, nonce });
        // A separate account begins with a fresh state store.
        await fs.rm(join(tmp, "state.json"), { force: true });
        const app = fixture.startup();
        await app.recoverUpdateIntent();
        await app.finalizeUpdateReceipt();
    }
    expect(fixture.report).toHaveBeenCalledTimes(2);
    const bodies = fixture.report.mock.calls.map(call => String(call[1]?.body));
    expect(bodies.join("")).not.toContain("account-");
    const [firstBody, secondBody] = bodies;
    expect(firstBody).toBeDefined();
    expect(secondBody).toBeDefined();
    if (!firstBody || !secondBody) throw new Error("report bodies missing");
    expect(JSON.parse(firstBody).receipt.externalReceipt).not.toBe(JSON.parse(secondBody).receipt.externalReceipt);
});

it("keeps a newer marker if the release context changes while waiting for an acknowledgement", async () => {
    const fixture = await recovery();
    const next = { ...intent, nonce: "another-attempt" };
    fixture.report.mockImplementationOnce(async () => {
        await writeUpdateIntent(fs, fixture.marker, next);
        return Response.json({ releaseId: approval.releaseId, accepted: true });
    });
    const app = fixture.startup();
    await app.recoverUpdateIntent();
    await app.finalizeUpdateReceipt();
    expect(await readUpdateIntent(fs, fixture.marker)).toEqual(next);
    expect(await fixture.state()).toBe("relaunched");
});

it("retains a temporarily unreadable intent without claiming corruption", async () => {
    const fixture = await recovery(target.toVersion, true, {
        writeFile: fs.writeFile, unlink: fs.unlink,
        readFile: async () => { throw Object.assign(new Error("busy"), { code: "EACCES" }); },
    });
    const app = fixture.startup();
    await app.recoverUpdateIntent();
    await app.finalizeUpdateReceipt();
    expect(await readUpdateIntent(fs, fixture.marker)).toEqual(intent);
    expect(fixture.events).toEqual(["update_recovery_unavailable"]);
    expect(fixture.report).not.toHaveBeenCalled();
});

it.each([
    ["before", "recovering", "interrupted"],
    ["different", "failed", "unknown"],
])("measures the returning predecessor executable (%s) before classifying an interrupted update", async (bytes, state, outcome) => {
    const fixture = await recovery(target.fromVersion, false);
    await fs.writeFile(exe, bytes);
    const app = fixture.startup();
    await app.recoverUpdateIntent();
    await app.finalizeUpdateReceipt();
    expect(await fixture.state()).toBe(state);
    expect(await fixture.result()).toMatchObject({ outcome, installedExecutableDigest: hash(bytes), health: "failed" });
    expect(fixture.report).not.toHaveBeenCalled();
});

it("keeps update success unavailable without the approved release owner", async () => {
    const fixture = await recovery(target.toVersion, false);
    const app = fixture.startup();
    await app.recoverUpdateIntent();
    await app.finalizeUpdateReceipt();
    expect(await fixture.state()).toBe("failed");
    expect(await fixture.result()).toMatchObject({ outcome: "unknown", health: "failed" });
    expect(fixture.report).not.toHaveBeenCalled();
});

it.each(["timestamp", "work"])("does not replay a changed observation after a lost reply (%s)", async change => {
    const fixture = await recovery();
    fixture.report.mockRejectedValueOnce(new Error("reply lost"));
    const first = fixture.startup();
    await first.recoverUpdateIntent();
    await first.finalizeUpdateReceipt();
    if (change === "timestamp") {
        const receipt = await fixture.result();
        await fs.writeFile(fixture.file, JSON.stringify({ ...receipt, observedAt: "2000-01-01T00:00:00.000Z" }));
    } else {
        approval.savedTask = approval.reopenedTask = hash("not the original");
    }
    const retry = fixture.startup();
    await retry.recoverUpdateIntent();
    await retry.finalizeUpdateReceipt();
    expect(fixture.report).toHaveBeenCalledOnce();
    expect(await readUpdateIntent(fs, fixture.marker)).toEqual(intent);
    expect(await fixture.state()).toBe("relaunched");
});
