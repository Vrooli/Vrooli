import { createHash } from "node:crypto";
import { expect, it, vi } from "vitest";
import { createUpdateReceiptHandlers } from "../update-receipt";
import type { InstalledUpdateReceipt } from "../update-recovery";

it("streams each executable digest afresh through the installed byte check", async () => {
    let suffix = "first";
    const { installedExecutableDigest, installedExecutableArtifactRef } = createUpdateReceiptHandlers({
        appID: "fixture", installedExecutable: "/fixture/app",
        async *openExecutable() {
            yield Buffer.from("chunk-");
            if (!suffix) throw new Error("fixture read interrupted");
            yield Buffer.from(suffix);
        },
        recoveryFS: { readFile: vi.fn(), writeFile: vi.fn() },
        getUpdateReceiptPath: () => "/fixture/receipt", env: {}, fetch: vi.fn(), recordTelemetry: vi.fn(),
    });
    await expect(installedExecutableDigest()).resolves.toBe("sha256:" + createHash("sha256").update("chunk-first").digest("hex"));
    suffix = "second";
    await expect(installedExecutableArtifactRef()).resolves.toBe("sha512:" + createHash("sha512").update("chunk-second").digest("base64"));
    suffix = "";
    await expect(installedExecutableArtifactRef()).resolves.toBeUndefined();
});

it.each([
    ["owner offline", new Response(null, { status: 503 })],
    ["empty", new Response(null, { status: 204 })],
    ["web page", new Response("<html>Sign in</html>")],
    ["invalid JSON", new Response("invalid", { headers: { "Content-Type": "application/json" } })],
    ["incomplete", Response.json({ releaseId: "release" })],
    ["unbound", Response.json({ accepted: true })],
    ["declined", Response.json({ releaseId: "release", accepted: false })],
    ["mistyped", Response.json({ releaseId: "release", accepted: "true" })],
    ["another release", Response.json({ releaseId: "other", accepted: true })],
] as const)("keeps the applied receipt and retries after a failed acknowledgement (%s)", async (_, failure) => {
    const receipt: InstalledUpdateReceipt = {
        schemaVersion: 1, outcome: "applied", health: "passed",
        fromVersion: "1.0.0", toVersion: "1.1.0",
        fromArtifactRef: "sha256:predecessor", toArtifactRef: "sha512:successor",
        installedArtifactRef: "sha512:successor",
        installedExecutable: "/fixture/app", observedAt: "2026-01-01T00:00:00Z",
    };
    const writeFile = vi.fn(async () => {});
    const recordTelemetry = vi.fn(async () => {});
    const report = vi.fn<typeof fetch>()
        .mockResolvedValueOnce(failure)
        .mockResolvedValueOnce(Response.json({ releaseId: "release", accepted: true }));
    const { persistUpdateReceipt } = createUpdateReceiptHandlers({
        appID: "fixture-app",
        installedExecutable: receipt.installedExecutable,
        async *openExecutable() { yield Buffer.from("fixture binary"); },
        recoveryFS: { writeFile, readFile: async () => "" },
        getUpdateReceiptPath: () => "/fixture/update-receipt.json",
        env: {
            DEPLOYMENT_MANAGER_URL: "https://fixture.invalid",
            DEPLOYMENT_MANAGER_RELEASE_ID: "release",
            DEPLOYMENT_MANAGER_CANDIDATE_ID: "candidate",
            DEPLOYMENT_MANAGER_TARGET_ID: "target",
            DEPLOYMENT_MANAGER_RECEIPT_TOKEN: "fixture-token",
        },
        fetch: report, recordTelemetry,
    });
    await expect(persistUpdateReceipt(receipt)).resolves.toBe(false);
    expect(writeFile).toHaveBeenCalledWith("/fixture/update-receipt.json", JSON.stringify(receipt), "utf-8");
    expect(recordTelemetry).toHaveBeenCalledWith("update_receipt", receipt, "info");
    expect(recordTelemetry).toHaveBeenLastCalledWith("update_receipt_report_failed", expect.any(Object), "error");
    expect(recordTelemetry).not.toHaveBeenCalledWith("update_receipt_reported", expect.anything());
    await expect(persistUpdateReceipt(receipt)).resolves.toBe(true);
    expect(recordTelemetry).toHaveBeenLastCalledWith("update_receipt_reported", expect.objectContaining({ release_id: "release" }));
    const submissions = report.mock.calls.map(([url, options]) => {
        expect(options?.signal).toBeInstanceOf(AbortSignal);
        expect(options?.redirect).toBe("error");
        expect(options?.credentials).toBe("omit");
        return { url, method: options?.method, headers: options?.headers, body: options?.body };
    });
    expect(submissions[0]).toEqual(submissions[1]);
    const retry = report.mock.calls[1];
    if (!retry) throw new Error("Expected a second receipt submission");
    const [endpoint, request] = retry;
    expect(String(endpoint)).toMatch(/\/RecordClientUpdateReceipt$/);
    expect(JSON.parse(String(request?.body))).toMatchObject({
        releaseId: "release",
        receipt: { externalReceipt: "update:fixture-app:1.0.0:1.1.0:target" },
    });
});

it("does not persist or report an applied receipt whose installed bytes differ from the candidate", async () => {
    const receipt: InstalledUpdateReceipt = {
        schemaVersion: 1, outcome: "applied", health: "passed",
        fromVersion: "1.0.0", toVersion: "1.1.0",
        toArtifactRef: "sha512:successor", installedArtifactRef: "sha512:other",
        installedExecutable: "/fixture/app", observedAt: "2026-01-01T00:00:00Z",
    };
    const writeFile = vi.fn(async () => {});
    const report = vi.fn<typeof fetch>();
    const { persistUpdateReceipt } = createUpdateReceiptHandlers({
        appID: "fixture-app", installedExecutable: receipt.installedExecutable,
        async *openExecutable() { yield Buffer.from("fixture binary"); },
        recoveryFS: { writeFile, readFile: async () => "" },
        getUpdateReceiptPath: () => "/fixture/update-receipt.json",
        env: {
            DEPLOYMENT_MANAGER_URL: "https://fixture.invalid",
            DEPLOYMENT_MANAGER_RELEASE_ID: "release",
            DEPLOYMENT_MANAGER_CANDIDATE_ID: "candidate",
            DEPLOYMENT_MANAGER_TARGET_ID: "target",
            DEPLOYMENT_MANAGER_RECEIPT_TOKEN: "fixture-token",
        },
        fetch: report,
        recordTelemetry: async () => {},
    });
    await expect(persistUpdateReceipt(receipt)).resolves.toBe(false);
    expect(writeFile).not.toHaveBeenCalled();
    expect(report).not.toHaveBeenCalled();
});
