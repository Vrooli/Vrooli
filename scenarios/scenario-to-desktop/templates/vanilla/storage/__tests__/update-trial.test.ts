import { createHash } from "node:crypto";
import { mkdtemp, writeFile, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createUpdateTrial } from "../update-trial";

const original = process.env.APPIMAGE;
const folders: string[] = [];
afterEach(async () => {
    if (original === undefined) delete process.env.APPIMAGE;
    else process.env.APPIMAGE = original;
    for (const folder of folders.splice(0)) await rm(folder, { recursive: true });
});

async function fixture() {
    const userData = await mkdtemp(path.join(tmpdir(), "desktop-trial-"));
    folders.push(userData);
    const image = path.join(userData, "stable.AppImage");
    const download = path.join(userData, "download");
    const document = path.join(userData, "user-work");
    await writeFile(image, "known good");
    await writeFile(document, "keep me");
    const signals: { event: string; artifact_id: number }[] = [];
    const send = vi.fn(async (_url: Parameters<typeof fetch>[0], init?: RequestInit) => {
        signals.push(JSON.parse(String(init?.body)));
        return new Response(null, { status: 204 });
    });
    const launch = (exe = image, version = "1.0.0") => createUpdateTrial({
        userData, image: exe, version, server: "https://example.invalid/api/v1/updates/demo/stable", send,
    });
    const stage = async (id: number, data: string, version: string) => {
        await writeFile(download, data);
        return launch().stage({ trialId: id, version, downloadedFile: download,
            artifactRef: "sha512:" + createHash("sha512").update(data).digest("base64") });
    };
    return { launch, stage, signals, image, document, send };
}

describe("anonymous Linux update trials", () => {
    it("keeps the shortcut and saved work after a crash, then commits the repaired successor after startup", async () => {
        const { launch, stage, signals, image, document } = await fixture();
        const shell = launch();
        expect(shell.enabled).toBe(false);
        shell.setEnabled(true);
        await stage(12, "crashes before main", "1.0.1");
        // The candidate never returned. The user can still reopen the shortcut.
        expect(await readFile(image, "utf8")).toBe("known good");
        await launch().finish(true);
        const { candidate } = await stage(13, "repaired", "1.0.2");
        expect(await readFile(image, "utf8")).toBe("known good");
        await launch(candidate, "1.0.2").finish(true);
        expect(await readFile(image, "utf8")).toBe("repaired");
        expect(await readFile(document, "utf8")).toBe("keep me");
        expect(signals).toEqual([
            { event: "applying", artifact_id: 12 }, { event: "failed", artifact_id: 12 },
            { event: "applying", artifact_id: 13 }, { event: "applying", artifact_id: 13 }, { event: "opened", artifact_id: 13 },
        ]);
    });
    it("retries a failed launch after an offline recovery and accepts a superseded trial", async () => {
        const { launch, stage, send } = await fixture();
        launch().setEnabled(true);
        await stage(12, "broken", "1.0.1");
        send.mockRejectedValueOnce(new Error("offline"));
        await expect(launch().finish(true)).rejects.toThrow("offline");
        send.mockResolvedValueOnce(new Response(null, { status: 409 }));
        await launch().finish(true);
        await launch().finish(true);
        expect(send.mock.calls.map(([, init]) => JSON.parse(String(init?.body)))).toEqual([
            { event: "applying", artifact_id: 12 },
            { event: "failed", artifact_id: 12 },
            { event: "failed", artifact_id: 12 },
        ]);
        await stage(13, "repaired", "1.0.2");
    });
    it("rejects malformed persisted trial evidence before reporting or replacing files", async () => {
        const { launch, stage, image, send } = await fixture();
        launch().setEnabled(true);
        const { candidate } = await stage(12, "staged", "1.0.1");
        const file = path.join(path.dirname(image), "update-trial.json");
        const raw = JSON.parse(await readFile(file, "utf8"));
        for (const field of [{ id: -1 }, { previous: "unknown" }, { opened: "true" }, { original: "relative" }]) {
            await writeFile(file, JSON.stringify({ ...raw, ...field }));
            await launch(candidate, "1.0.1").finish(true);
        }
        expect(send).toHaveBeenCalledTimes(1);
        expect(await readFile(image, "utf8")).toBe("known good");
    });
    it("keeps other headers and stops reporting when participation is disabled", async () => {
        const { launch, stage, signals } = await fixture();
        const trial = launch();
        const client = { requestHeaders: { keep: "yes" } };
        trial.attach(client);
        trial.setEnabled(true);
        expect(client.requestHeaders).toHaveProperty("X-Vrooli-Trial");
        trial.setEnabled(false);
        expect(client.requestHeaders).toEqual({ keep: "yes" });
        await expect(stage(1, "trial", "1.0.1")).rejects.toThrow();
        expect(signals).toHaveLength(0);
    });
    it("refuses to replace a working installation after a stop", async () => {
        const { launch, stage, image, send } = await fixture();
        launch().setEnabled(true);
        const { candidate } = await stage(2, "candidate", "1.0.1");
        send.mockResolvedValueOnce(new Response(null, { status: 409 }));
        await expect(launch(candidate, "1.0.1").finish(true)).rejects.toThrow("no longer available");
        expect(await readFile(image, "utf8")).toBe("known good");
    });
});
