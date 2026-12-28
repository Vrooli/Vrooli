import { randomBytes } from "node:crypto";
import { constants, createReadStream, readFileSync, writeFileSync, rmSync } from "node:fs";
import { access, rename, unlink, writeFile } from "node:fs/promises";
import path from "node:path";
import type { OutgoingHttpHeaders } from "node:http";
import { installVerifiedAppImage } from "./appimage-install";
import { artifactRefForStream } from "./artifact-ref";
import type { VerifiedUpdate } from "./update-apply";

type Marker = { id: number; version: string; original: string; previous: string; digest: string; opened?: boolean };
type Client = { requestHeaders?: OutgoingHttpHeaders | null };
const digest = (file: string) => artifactRefForStream(createReadStream(file), "sha512");
const sibling = (original: string, id: number) => original + ".trial-" + String(id) + ".AppImage";

const validRef = (value: unknown) => typeof value === "string" && /^sha512:[A-Za-z0-9+/]{86}==$/.test(value);

function isMarker(raw: unknown): raw is Marker {
    if (raw === null || typeof raw !== "object") return false;
    const value = raw as Partial<Marker>;
    return typeof value.id === "number" && Number.isSafeInteger(value.id) && value.id > 0 &&
        typeof value.original === "string" && path.isAbsolute(value.original) &&
        typeof value.version === "string" && value.version.length > 0 &&
        validRef(value.digest) && validRef(value.previous) &&
        (value.opened === undefined || typeof value.opened === "boolean");
}

// The original shortcut remains usable even if the successor dies before Node
// starts. Only an acknowledged, visibly ready candidate can replace it.
export function createUpdateTrial(options: {
    userData: string; image: string; version: string; server: string; send?: typeof fetch;
}) {
    const { userData, version, server, send = fetch } = options;
    let image = options.image;
    let awaitingCommit = false;
    const tokenPath = path.join(userData, "update-trial.token");
    const pending = path.join(userData, "update-trial.json");
    let token = "";
    try {
        const saved = readFileSync(tokenPath, "utf8");
        if (/^[a-f0-9]{64}$/.test(saved)) token = saved;
    } catch { /* Participation defaults to off. */ }
    let client: Client | undefined;

    function setHeaders() {
        if (!client) return;
        const headers = { ...client.requestHeaders };
        delete headers["X-Vrooli-Trial"];
        delete headers["X-Vrooli-Version"];
        if (token) {
            headers["X-Vrooli-Trial"] = token;
            headers["X-Vrooli-Version"] = version;
        }
        client.requestHeaders = headers;
    }
    function setEnabled(enabled: boolean) {
        if (enabled && !token) {
            const next = randomBytes(32).toString("hex");
            writeFileSync(tokenPath, next, { mode: 0o600, flag: "wx" });
            token = next;
        } else if (!enabled) {
            token = "";
            setHeaders();
            rmSync(tokenPath, { force: true });
        }
        setHeaders();
    }

    async function report(id: number, event: "applying" | "opened" | "failed") {
        if (!token) throw new Error("Trial participation is disabled");
        const response = await send(server.replace(/\/$/, "") + "/trial", {
            method: "POST", redirect: "error", credentials: "omit", signal: AbortSignal.timeout(6000),
            headers: { "Content-Type": "application/json", "X-Vrooli-Trial": token },
            body: JSON.stringify({ event, artifact_id: id }),
        });
        if (response.status === 409 && event !== "applying") return; // Owner already moved to another release.
        if (response.status !== 204) throw new Error("Trial is no longer available");
    }

    async function stage(update: VerifiedUpdate) {
        const id = update.trialId;
        if (!token || !id || !update.downloadedFile) throw new Error("Trial installation unavailable");
        // Do not exit the running version if the supervisor cannot start.
        await Promise.all(["/bin/sh", "/usr/bin/sha512sum"].map(file => access(file, constants.X_OK)));
        const marker: Marker = { id, original: image, previous: await digest(image), digest: update.artifactRef, version: update.version };
        const candidate = sibling(image, id);
        await installVerifiedAppImage({ currentPath: candidate, downloadedFile: update.downloadedFile, artifactRef: update.artifactRef });
        // Recheck membership immediately before attempting a downloaded update.
        await report(id, "applying");
        await writeFile(pending, JSON.stringify(marker), { mode: 0o600, flag: "wx" });
        return { candidate, original: image, previous: marker.previous, digest: marker.digest };
    }

    async function finish(ready: boolean) {
        let marker: unknown;
        try { marker = JSON.parse(readFileSync(pending, "utf8")); } catch { return; }
        if (!isMarker(marker)) return;
        const candidate = sibling(marker.original, marker.id);
        if (image !== marker.original && image !== candidate) return;
        awaitingCommit = image === candidate;
        const launched = ready && version === marker.version && (image === candidate || marker.opened) && await digest(image) === marker.digest;
        if (launched && image === candidate && token && await digest(marker.original) === marker.previous) {
            await report(marker.id, "applying");
            // A crash after rename but before the outcome POST is retryable.
            marker.opened = true;
            await writeFile(pending, JSON.stringify(marker), { mode: 0o600 });
            await rename(candidate, marker.original);
            image = marker.original;
            awaitingCommit = false;
        } else if (!(launched && marker.opened && image === marker.original)) {
            // Preserve the pending outcome across an offline recovery. A later
            // start retries until the owner acknowledges it or closes the trial.
            if (token) await report(marker.id, "failed");
            await unlink(pending);
            if (image === candidate) throw new Error("The new version could not replace the verified predecessor");
            return;
        }
        if (token) await report(marker.id, "opened");
        await unlink(pending);
    }

    return {
        stage, finish, setEnabled,
        get awaitingCommit() { return awaitingCommit; },
        get installedPath() { return image; }, get enabled() { return !!token; },
        attach(updater: Client) { client = updater; setHeaders(); },
    };
}

export type UpdateTrial = ReturnType<typeof createUpdateTrial>;
