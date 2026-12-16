import { expect, it, vi } from "vitest";
import { createUpdateReceiptHandlers } from "../update-receipt";
import type { InstalledUpdateReceipt } from "../update-recovery";

it("keeps the local receipt and retries reporting when the release owner recovers", async () => {
    const receipt: InstalledUpdateReceipt = {
        schemaVersion: 1, outcome: "applied", health: "passed",
        fromVersion: "1.0.0", toVersion: "1.1.0",
        fromArtifactRef: "sha256:predecessor", toArtifactRef: "sha512:successor",
        installedArtifactRef: "sha512:successor",
        installedExecutable: "/fixture/app", observedAt: "2026-01-01T00:00:00Z",
    };
    const writeFile = vi.fn(async () => {});
    const report = vi.fn<typeof fetch>()
        .mockResolvedValueOnce(new Response(null, { status: 503 }))
        .mockResolvedValueOnce(new Response(null, { status: 204 }));
    const { persistUpdateReceipt } = createUpdateReceiptHandlers({
        appID: "fixture-app",
        installedExecutable: receipt.installedExecutable,
        readFile: async () => Buffer.from("fixture binary"),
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
    expect(writeFile).toHaveBeenCalledWith("/fixture/update-receipt.json", JSON.stringify(receipt), "utf-8");
    await expect(persistUpdateReceipt(receipt)).resolves.toBe(true);
    expect(report.mock.calls[0]).toEqual(report.mock.calls[1]);
    const [endpoint, request] = report.mock.calls[1];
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
    const report = vi.fn<typeof fetch>().mockResolvedValue(new Response(null, { status: 204 }));
    const { persistUpdateReceipt } = createUpdateReceiptHandlers({
        appID: "fixture-app", installedExecutable: receipt.installedExecutable,
        readFile: async () => Buffer.from("fixture binary"),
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
