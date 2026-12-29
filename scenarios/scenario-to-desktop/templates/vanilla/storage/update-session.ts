import { isDeepStrictEqual } from "node:util";
import type { createDesktopUpdater } from "./desktop-updater";
import type { createUpdateReceiptHandlers } from "./update-receipt";
import {
    classifyUpdateRecovery, clearUpdateIntent, readUpdateMarker, type InstalledUpdateReceipt, type UpdateIntent,
    type UpdateRecoveryFileSystem,
} from "./update-recovery";
import { windowsPlatform, type WindowsReadback } from "./windows-inventory";

type Dependencies = {
    version: string;
    installedExecutable: () => string;
    receipts: ReturnType<typeof createUpdateReceiptHandlers>;
    recoveryFS: UpdateRecoveryFileSystem;
    getUpdateIntentPath: () => string;
    persistUpdateState: ReturnType<typeof createDesktopUpdater>["persistUpdateState"];
    recordTelemetry: Parameters<typeof createUpdateReceiptHandlers>[0]["recordTelemetry"];
};

function target({ applicationId, channel, platform, arch, fromVersion, toVersion }: UpdateIntent) {
    return { applicationId, channel, platform, arch, fromVersion, toVersion };
}

// The app can start on either side of replacement. Keep the initial observation
// in memory and measure again only after the real app has reached readiness.
export function createUpdateSession({
    version, installedExecutable, receipts, recoveryFS, getUpdateIntentPath, persistUpdateState, recordTelemetry,
}: Dependencies) {
    let pending: { intent: UpdateIntent; windows?: WindowsReadback } | undefined;

    async function readMarker() {
        try {
            return await readUpdateMarker(recoveryFS, getUpdateIntentPath());
        } catch {
            await recordTelemetry("update_recovery_unavailable", {}, "warn");
            return null;
        }
    }

    async function finish(intent: UpdateIntent, outcome: InstalledUpdateReceipt["outcome"],
                          observed?: string, reason?: string, windows?: WindowsReadback) {
        const passed = outcome === "applied";
        const receipt: InstalledUpdateReceipt = {
            schemaVersion: 1, outcome, health: passed ? "passed" : "failed", ...target(intent),
            fromArtifactRef: intent.fromArtifactRef, toArtifactRef: intent.toArtifactRef,
            installedExecutable: installedExecutable(),
            installedExecutableDigest: await receipts.installedExecutableDigest(),
            installedArtifactRef: observed, observedAt: new Date().toISOString(), reason,
        };
        // An interrupted or replaced marker cannot authorize a different attempt.
        if (!isDeepStrictEqual(await readMarker(), intent)) return;
        const state = { ...target(intent), artifactRef: intent.toArtifactRef, reason };
        if (!passed) await persistUpdateState(outcome === "interrupted" ? "recovering" : "failed", state);
        if (!await receipts.persistUpdateReceipt(receipt, windows, intent)) return;
        // The release owner may have taken time to acknowledge. Never clear a
        // different offer or discard the marker on a temporary read failure.
        if (!isDeepStrictEqual(await readMarker(), intent)) return;
        if (passed) await persistUpdateState("healthy", state);
        await clearUpdateIntent(recoveryFS, getUpdateIntentPath());
        pending = undefined;
    }

    async function recoverUpdateIntent() {
        pending = undefined;
        const intent = await readMarker();
        if (!intent) return;
        if (intent === "corrupt") {
            await clearUpdateIntent(recoveryFS, getUpdateIntentPath());
            await persistUpdateState("failed", { reason: "update intent was corrupt" });
            await recordTelemetry("update_recovery_corrupt", {}, "warn");
            return;
        }
        const previous = version === intent.fromVersion &&
            (process.platform === "win32" || windowsPlatform(intent.platform));
        const { artifactRef, windows } = previous
            ? { artifactRef: await receipts.installedExecutableDigest(), windows: undefined }
            : await receipts.inspectUpdate(intent);
        const disposition = classifyUpdateRecovery(intent, version, artifactRef, windows);
        await recordTelemetry(`update_recovery_${disposition}`, {
            from_version: intent.fromVersion, to_version: intent.toVersion,
            from_artifact_ref: intent.fromArtifactRef, to_artifact_ref: intent.toArtifactRef,
            requested_at: intent.requestedAt, state: intent.state,
        }, disposition === "applied" ? "info" : "warn");
        if (disposition === "applied") {
            pending = { intent, windows };
            await persistUpdateState("relaunched", { ...target(intent), artifactRef: intent.toArtifactRef });
            return;
        }
        const reason = disposition === "interrupted" ? "successor did not relaunch"
            : version === intent.toVersion && !intent.toArtifactRef ? "successor artifact identity was missing"
                : "installed version or release contents could not be verified";
        await finish(intent, disposition, artifactRef, reason);
    }

    async function finalizeUpdateReceipt() {
        if (!pending) return;
        const { intent, windows: before } = pending;
        const { artifactRef, windows } = await receipts.inspectUpdate(intent);
        if (classifyUpdateRecovery(intent, version, artifactRef, windows) !== "applied" ||
            (before && !windows?.restoredFrom(before))) {
            await finish(intent, "unknown", artifactRef, "could not verify the installed release and restored work");
            return;
        }
        await finish(intent, "applied", artifactRef, undefined, windows);
    }

    return { recoverUpdateIntent, finalizeUpdateReceipt };
}
