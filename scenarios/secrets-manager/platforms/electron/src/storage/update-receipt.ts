import { artifactRefForStream } from "./artifact-ref";
import type { TelemetryLevel } from "../telemetry/types";
import { writeInstalledUpdateReceipt, type InstalledUpdateReceipt, type UpdateRecoveryFileSystem } from "./update-recovery";

interface UpdateReceiptDependencies {
    appID: string;
    installedExecutable: string;
    openExecutable: (path: string) => AsyncIterable<Uint8Array>;
    recoveryFS: UpdateRecoveryFileSystem;
    getUpdateReceiptPath: () => string;
    env: NodeJS.ProcessEnv;
    fetch: typeof fetch;
    recordTelemetry: (event: string, details: Record<string, unknown>, level?: TelemetryLevel) => Promise<void>;
}

export function createUpdateReceiptHandlers({
    appID, installedExecutable, openExecutable, recoveryFS, getUpdateReceiptPath, env, fetch, recordTelemetry,
}: UpdateReceiptDependencies) {
    async function executableRef(algorithm: "sha256" | "sha512"): Promise<string | undefined> {
        try {
            return await artifactRefForStream(openExecutable(installedExecutable), algorithm);
        } catch {
            return undefined;
        }
    }

    async function persistUpdateReceipt(receipt: InstalledUpdateReceipt): Promise<boolean> {
        try {
            if (receipt.outcome === "applied" && receipt.health === "passed" &&
                (!receipt.toArtifactRef || receipt.installedArtifactRef !== receipt.toArtifactRef)) {
                throw new Error("applied update receipt does not match the installed successor artifact");
            }
            await writeInstalledUpdateReceipt(recoveryFS, getUpdateReceiptPath(), receipt);
            await recordTelemetry("update_receipt", receipt, receipt.health === "passed" ? "info" : "warn");
        } catch (error) {
            await recordTelemetry("update_receipt_persist_failed", { error: String(error), outcome: receipt.outcome }, "error");
            return false;
        }
        if (receipt.outcome === "applied" && receipt.health === "passed") {
            try {
                await reportClientUpdateReceipt(receipt);
            } catch (error) {
                await recordTelemetry("update_receipt_report_failed", { error: String(error), outcome: receipt.outcome }, "error");
                return false;
            }
        }
        return true;
    }

    async function reportClientUpdateReceipt(receipt: InstalledUpdateReceipt): Promise<void> {
        const baseURL = env.DEPLOYMENT_MANAGER_URL?.trim() ?? "";
        const releaseID = env.DEPLOYMENT_MANAGER_RELEASE_ID?.trim() ?? "";
        const candidateID = env.DEPLOYMENT_MANAGER_CANDIDATE_ID?.trim() ?? "";
        const targetID = env.DEPLOYMENT_MANAGER_TARGET_ID?.trim() ?? "";
        const receiptToken = env.DEPLOYMENT_MANAGER_RECEIPT_TOKEN?.trim() ?? "";
        const releaseBindingPresent = Boolean(baseURL || releaseID || candidateID || targetID || receiptToken);
        if (!releaseBindingPresent) {
            // Standalone/local updates have no Deployment Manager release to report.
            return;
        }
        if (!baseURL || !releaseID || !candidateID || !targetID || !receiptToken || !receipt.fromArtifactRef || !receipt.toArtifactRef) {
            await recordTelemetry("update_receipt_report_skipped", {
                reason: "release-bound owner receipt route is incomplete; update remains recoverable",
                release_id: releaseID || undefined, target_id: targetID || undefined,
            }, "warn");
            throw new Error("release-bound client update receipt configuration is incomplete");
        }
        const endpoint = new URL("/vrooli.deployment_manager.v1.releases.ReleasesService/RecordClientUpdateReceipt", baseURL).toString();
        const externalReceipt = `update:${appID}:${receipt.fromVersion}:${receipt.toVersion}:${targetID}`;
        const response = await fetch(endpoint, {
            method: "POST",
            headers: { "Content-Type": "application/json", Authorization: `Bearer ${receiptToken}` },
            body: JSON.stringify({
                releaseId: releaseID,
                receipt: {
                    candidateId: candidateID,
                    predecessorRef: receipt.fromArtifactRef,
                    successorDigest: receipt.toArtifactRef,
                    targetId: targetID,
                    verifiedVersion: receipt.toVersion,
                    outcome: "RECEIPT_OUTCOME_VERIFIED",
                    producer: "scenario-to-desktop",
                    externalReceipt,
                    observedAt: receipt.observedAt,
                },
            }),
        });
        if (!response.ok) throw new Error(`deployment-manager client receipt rejected (${response.status})`);
        await recordTelemetry("update_receipt_reported", { release_id: releaseID, target_id: targetID, external_receipt: externalReceipt });
    }

    return {
        installedExecutableDigest: () => executableRef("sha256"),
        installedExecutableArtifactRef: () => executableRef("sha512"),
        persistUpdateReceipt,
    };
}
