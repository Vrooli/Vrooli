import type { Clipboard, MessageBoxOptions, MessageBoxReturnValue } from "electron";
import type { ITelemetryUploader } from "../telemetry";
import type { IRuntimeControlClient } from "./types";

type RuntimeDiagnosticsDialogOptions = {
    enabled: boolean;
    client: Pick<IRuntimeControlClient, "collectDiagnostics"> | null;
    uploadURLOverride: string;
    dialog: { showMessageBox(options: MessageBoxOptions): Promise<Pick<MessageBoxReturnValue, "response">> };
    clipboard: Pick<Clipboard, "writeText">;
    recordTelemetry(event: string, details: Record<string, unknown>): Promise<void>;
    getTelemetryUploader(): Pick<ITelemetryUploader, "upload"> | null;
};

export async function showRuntimeDiagnostics({
    enabled, client, uploadURLOverride, dialog, clipboard, recordTelemetry, getTelemetryUploader,
}: RuntimeDiagnosticsDialogOptions): Promise<void> {
    if (!enabled) {
        await dialog.showMessageBox({ type: "info", title: "Runtime diagnostics unavailable", message: "Runtime control is disabled for this build." });
        return;
    }
    try {
        if (!client) throw new Error("Runtime control client not initialized");
        const diagnostics = await client.collectDiagnostics();
        const messageLines = [`Ready: ${diagnostics.ready.ready ? "yes" : "no"}`, `Services: ${Object.keys(diagnostics.ports.services || diagnostics.ready.details || {}).length}`];
        const detailLines: string[] = [];
        // Build detail lines (GPU, readiness, ports, logs)
        const gpuInfo = diagnostics.gpu || diagnostics.ready.gpu;
        if (gpuInfo) {
            detailLines.push(`GPU: ${gpuInfo.available ? "available" : "not available"}${gpuInfo.method ? ` via ${gpuInfo.method}` : ""}${gpuInfo.reason ? ` (${gpuInfo.reason})` : ""}`);
        }
        for (const [svc, info] of Object.entries(diagnostics.ready.details || {})) {
            detailLines.push(`- ${svc}: ${info.ready ? "ready" : "not ready"}${info.message || info.reason ? ` (${info.message || info.reason})` : ""}`);
        }
        if (diagnostics.ports.services) {
            detailLines.push("Ports:");
            for (const [svc, svcPorts] of Object.entries(diagnostics.ports.services)) {
                detailLines.push(`- ${svc}: ${Object.entries(svcPorts as Record<string, number>).map(([n, v]) => `${n}=${v}`).join(", ")}`);
            }
        }
        const buttons: string[] = ["Close"];
        const uploadURL = uploadURLOverride || diagnostics.telemetryUploadUrl || "";
        if (diagnostics.telemetryPath) buttons.unshift("Copy telemetry path");
        if (uploadURL && diagnostics.telemetryPath) buttons.unshift("Upload telemetry");
        const result = await dialog.showMessageBox({
            type: diagnostics.ready.ready ? "info" : "warning",
            title: "Bundled runtime diagnostics",
            message: messageLines.join("\n"),
            detail: detailLines.join("\n"),
            buttons,
            defaultId: buttons.length - 1,
        });
        const picked = buttons[result.response];
        if (picked === "Copy telemetry path" && diagnostics.telemetryPath) {
            clipboard.writeText(diagnostics.telemetryPath);
            void recordTelemetry("runtime_diag_copy_path", { path: diagnostics.telemetryPath });
        } else if (picked === "Upload telemetry" && diagnostics.telemetryPath && uploadURL) {
            const telemetryUploader = getTelemetryUploader();
            if (!telemetryUploader) return;
            try {
                await telemetryUploader.upload(diagnostics.telemetryPath, uploadURL, "manual");
                await dialog.showMessageBox({ type: "info", title: "Telemetry uploaded", message: "Runtime telemetry uploaded successfully." });
            } catch (error) {
                await dialog.showMessageBox({ type: "error", title: "Telemetry upload failed", message: String(error) });
            }
        }
    } catch (error) {
        await dialog.showMessageBox({ type: "error", title: "Runtime diagnostics", message: `Failed to query runtime: ${error}` });
    }
}
