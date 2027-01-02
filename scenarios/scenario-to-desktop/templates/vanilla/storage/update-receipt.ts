import { createHash } from "node:crypto";
import { artifactRefForStream } from "./artifact-ref";
import type { TelemetryLevel } from "../telemetry/types";
import { writeInstalledUpdateReceipt, type InstalledUpdateReceipt, type UpdateIntent, type UpdateRecoveryFileSystem } from "./update-recovery";

import { WindowsReadback, windowsPlatform, type ApprovedWindowsRelease, type RawFiles } from "./windows-inventory";

interface UpdateReceiptDependencies {
    // No unchecked feed or marker fallback. Remains unset until the
    // authenticated owner and native recovery path are qualified.
    windowsOwner?: {
        files: RawFiles;
        approve(intent: UpdateIntent): Promise<ApprovedWindowsRelease>;
    };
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
    appID, installedExecutable, openExecutable, windowsOwner, recoveryFS, getUpdateReceiptPath, env, fetch, recordTelemetry,
}: UpdateReceiptDependencies) {
    async function executableRef(algorithm: "sha256" | "sha512"): Promise<string | undefined> {
        try {
            return await artifactRefForStream(openExecutable(installedExecutable), algorithm);
        } catch {
            return undefined;
        }
    }

    async function inspectUpdate(intent: UpdateIntent): Promise<{ artifactRef?: string; windows?: WindowsReadback }> {
        if (process.platform !== "win32" && !windowsPlatform(intent.platform)) {
            const artifactRef = await executableRef("sha512");
            return artifactRef === undefined ? {} : { artifactRef };
        }
        if (!windowsOwner || intent.applicationId !== appID || intent.arch !== process.arch) return {};
        try {
            const approved = await windowsOwner.approve({ ...intent });
            const windows = await WindowsReadback.measure(windowsOwner.files, installedExecutable, intent, approved);
            return { windows, artifactRef: windows.inventory.payload };
        } catch {
            return {};
        }
    }

    function clientMessage(receipt: InstalledUpdateReceipt, windows: WindowsReadback | undefined, externalReceipt: string): string {
        const releaseID = env.DEPLOYMENT_MANAGER_RELEASE_ID?.trim();
        const candidateID = env.DEPLOYMENT_MANAGER_CANDIDATE_ID?.trim();
        const targetID = env.DEPLOYMENT_MANAGER_TARGET_ID?.trim();
        return JSON.stringify({
            releaseId: releaseID,
            receipt: {
                candidateId: candidateID,
                predecessorRef: receipt.fromArtifactRef,
                successorDigest: windows?.inventory.installer ?? receipt.toArtifactRef,
                targetId: targetID,
                verifiedVersion: receipt.toVersion,
                outcome: "RECEIPT_OUTCOME_VERIFIED",
                producer: "scenario-to-desktop",
                externalReceipt,
                observedAt: receipt.observedAt,
                windows: windows && {
                    ...windows.inventory,
                    fromVersion: receipt.fromVersion,
                    savedTask: windows.savedTask,
                    reopenedTask: windows.reopenedTask,
                },
            },
        });
    }

    // Deployment Manager deduplicates by release, target and external receipt.
    // A fresh observation must reproduce the original message before the
    // timestamp of an unacknowledged request can be reused after a cold start.
    async function retainObservation(receipt: InstalledUpdateReceipt, intent: UpdateIntent, windows?: WindowsReadback) {
        const sha = (value: string) => createHash("sha256").update(value).digest("hex");
        const key = "update:" + sha(JSON.stringify([appID, intent.nonce, intent.requestedAt]));
        let prior: InstalledUpdateReceipt | undefined;
        try {
            prior = JSON.parse(await recoveryFS.readFile(getUpdateReceiptPath(), "utf-8"));
        } catch (error) {
            if ((error as NodeJS.ErrnoException)?.code !== "ENOENT") throw error;
        }
        const previous = prior?.report?.key === key ? prior : undefined;
        const observedAt = previous ? previous.observedAt : receipt.observedAt;
        const digest = sha(clientMessage({ ...receipt, observedAt }, windows, key));
        if (previous && (previous.report?.digest !== digest || !Number.isFinite(Date.parse(observedAt)) ||
            Date.parse(observedAt) > Date.parse(receipt.observedAt))) {
            throw new Error("update receipt differs from the original observation");
        }
        return { ...receipt, observedAt, report: { key, digest } };
    }

    async function persistUpdateReceipt(receipt: InstalledUpdateReceipt, windows?: WindowsReadback, intent?: UpdateIntent): Promise<boolean> {
        try {
            if (windows && !windows.boundTo(
                env.DEPLOYMENT_MANAGER_RELEASE_ID?.trim() ?? "",
                env.DEPLOYMENT_MANAGER_CANDIDATE_ID?.trim() ?? "",
                env.DEPLOYMENT_MANAGER_TARGET_ID?.trim() ?? "",
            )) throw new Error("Windows release target does not match the verified installation");
            if (intent && env.DEPLOYMENT_MANAGER_RELEASE_ID?.trim() && receipt.outcome === "applied" && receipt.health === "passed") {
                receipt = await retainObservation(receipt, intent, windows);
            }
            await writeInstalledUpdateReceipt(recoveryFS, getUpdateReceiptPath(), receipt, windows);
            await recordTelemetry("update_receipt", receipt, receipt.health === "passed" ? "info" : "warn");
        } catch (error) {
            await recordTelemetry("update_receipt_persist_failed", { error: String(error), outcome: receipt.outcome }, "error");
            return false;
        }
        if (receipt.outcome === "applied" && receipt.health === "passed") {
            try {
                await reportClientUpdateReceipt(receipt, windows);
            } catch (error) {
                await recordTelemetry("update_receipt_report_failed", { error: String(error), outcome: receipt.outcome }, "error");
                return false;
            }
        }
        return true;
    }

    async function reportClientUpdateReceipt(receipt: InstalledUpdateReceipt, windows?: WindowsReadback): Promise<void> {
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
        if (!baseURL || !releaseID || !candidateID || !targetID || !receiptToken || !receipt.fromArtifactRef || !receipt.toArtifactRef ||
            (windows && (!windows.boundTo(releaseID, candidateID, targetID) ||
                !windows.matches(receipt) || !windows.restored))) {
            await recordTelemetry("update_receipt_report_skipped", {
                reason: "release-bound owner receipt route is incomplete; update remains recoverable",
                release_id: releaseID || undefined, target_id: targetID || undefined,
            }, "warn");
            throw new Error("release-bound client update receipt configuration is incomplete");
        }
        const endpoint = new URL("/vrooli.deployment_manager.v1.releases.ReleasesService/RecordClientUpdateReceipt", baseURL).toString();
        const externalReceipt = receipt.report?.key ?? `update:${appID}:${receipt.fromVersion}:${receipt.toVersion}:${targetID}`;
        const response = await fetch(endpoint, {
            method: "POST",
            redirect: "error", credentials: "omit", signal: AbortSignal.timeout(6000),
            headers: { "Content-Type": "application/json", Authorization: `Bearer ${receiptToken}` },
            body: clientMessage(receipt, windows, externalReceipt),
        });
        if (!response.ok) throw new Error(`deployment-manager client receipt rejected (${response.status})`);
        // A successful HTTP exchange alone cannot acknowledge this release.
        // Leave the local receipt and retry marker intact on any mismatch.
        const mediaType = response.headers.get("content-type")?.split(";")[0]?.trim().toLowerCase();
        const ack: unknown = mediaType === "application/json" ? await response.json().catch(() => null) : null;
        if (!ack || typeof ack !== "object" || !("releaseId" in ack) || ack.releaseId !== releaseID ||
            !("accepted" in ack) || ack.accepted !== true) {
            throw new Error("deployment-manager did not acknowledge the client receipt for this release");
        }
        await recordTelemetry("update_receipt_reported", { release_id: releaseID, target_id: targetID, external_receipt: externalReceipt });
    }

    return {
        installedExecutableDigest: () => executableRef("sha256"),
        installedExecutableArtifactRef: () => executableRef("sha512"),
        inspectUpdate, persistUpdateReceipt,
    };
}
