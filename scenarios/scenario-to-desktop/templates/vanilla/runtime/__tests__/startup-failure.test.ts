import { afterEach, describe, expect, it, vi } from "vitest";
import { StartupFailure, startupReport, waitForRenderer } from "../startup-failure";

describe("startup recovery", () => {
    it.each([
        ["ENOSPC", "START_SPACE"], ["EDQUOT", "START_SPACE"], ["EPERM", "START_ACCESS"], ["EACCES", "START_ACCESS"],
        ["OTHER", "START_UNKNOWN"],
    ])("shows a bounded message for %s even if the cause contains local details", (code, expected) => {
        const error = Object.assign(new Error("/home/owner/settings host:4321 secret-text"), { code });
        const report = startupReport(error);
        expect(report.code).toBe(expected);
        expect(JSON.stringify(report)).not.toMatch(/owner|settings|host|secret-text|4321/);
    });

    it("distinguishes a stopped service, storage refusal and an elapsed deadline", () => {
        expect(startupReport(new Error("failed"), 85).code).toBe("START_SPACE");
        expect(startupReport(new Error("failed"), 86).code).toBe("START_ACCESS");
        expect(startupReport(StartupFailure.fromExit(1)).code).toBe("START_SERVICE");
        expect(startupReport(new StartupFailure("timeout")).code).toBe("START_TIMEOUT");
        expect(startupReport(new Error("no space left on device")).code).toBe("START_UNKNOWN");
    });
});

describe("opening the first window", () => {
    afterEach(() => { vi.useRealTimers(); });

    it("allows Chromium to recover and clears the deadline on load or rejection", async () => {
        vi.useFakeTimers();
        await waitForRenderer(async () => {}, 30000, () => true);
        const stopped = new Error("navigation denied");
        await expect(waitForRenderer(() => Promise.reject(stopped), 30000)).rejects.toBe(stopped);
        expect(vi.getTimerCount()).toBe(0);
    });

    it.each([
        [true, "START_GRAPHICS"],
        [false, "START_WINDOW"],
    ] as const)("offers basic graphics only after a GPU exit and a stalled load (%s)", async (gpu, expected) => {
        vi.useFakeTimers();
        let stopped = false;
        const pending = waitForRenderer(() => new Promise(() => {}), 30000, () => stopped);
        const observed = vi.fn();
        const checked = pending.catch(error => observed(startupReport(error)));
        await vi.advanceTimersByTimeAsync(29999);
        expect(observed).not.toHaveBeenCalled();
        stopped = gpu;
        await vi.advanceTimersByTimeAsync(1);
        await checked;
        expect(observed).toHaveBeenCalledWith(expect.objectContaining({ code: expected }));
        expect(vi.getTimerCount()).toBe(0);
    });
});
