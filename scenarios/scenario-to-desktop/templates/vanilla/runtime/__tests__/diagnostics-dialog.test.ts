import { expect, it, vi } from "vitest";
import { showRuntimeDiagnostics } from "../diagnostics-dialog";

it("uploads only when selected and prefers the configured destination", async () => {
    const upload = vi.fn(async () => {});
    const showMessageBox = vi.fn()
        .mockImplementationOnce(async ({ buttons }) => ({ response: buttons.indexOf("Close") }))
        .mockImplementationOnce(async ({ buttons }) => ({ response: buttons.indexOf("Upload telemetry") }))
        .mockResolvedValueOnce({ response: 0 });
    const options = {
        enabled: true,
        client: {
            collectDiagnostics: async () => ({
                ready: { ready: true },
                ports: {},
                logs: {},
                telemetryPath: "/fixture/runtime.jsonl",
                telemetryUploadUrl: "https://runtime.example.invalid",
            }),
        },
        uploadURLOverride: "https://configured.example.invalid",
        dialog: { showMessageBox },
        clipboard: { writeText: vi.fn() },
        recordTelemetry: vi.fn(async () => {}),
        getTelemetryUploader: () => ({ upload }),
    };

    await showRuntimeDiagnostics(options);
    expect(upload).not.toHaveBeenCalled();
    await showRuntimeDiagnostics(options);
    expect(upload).toHaveBeenCalledTimes(1);
    expect(upload).toHaveBeenCalledWith(
        "/fixture/runtime.jsonl", "https://configured.example.invalid", "manual",
    );
    expect(showMessageBox).toHaveBeenLastCalledWith(expect.objectContaining({ title: "Telemetry uploaded" }));
});
