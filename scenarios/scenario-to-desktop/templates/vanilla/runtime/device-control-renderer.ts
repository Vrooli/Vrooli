import { createHmac, randomBytes } from "node:crypto";
import type { OnBeforeSendHeadersListenerDetails, WebContents } from "electron";

export const rendererProofHeader = "X-Vrooli-Desktop-Renderer";
type RequestDetails = Pick<OnBeforeSendHeadersListenerDetails,
    "url" | "method" | "webContentsId" | "frame" | "resourceType" | "requestHeaders">;
type WindowContents = Pick<WebContents, "id" | "mainFrame" | "isDestroyed">;

function header(headers: Record<string, string>, name: string): string | undefined {
    const key = Object.keys(headers).find((candidate) => candidate.toLowerCase() === name);
    return key === undefined ? undefined : headers[key];
}

/** Main process only. The renderer cannot ask for a token or pick a proxy target. */
export class DeviceControlRenderer {
    private readonly key = randomBytes(32);
    private origin = "";

    bind(raw: string): void {
        const target = new URL(raw);
        if (target.protocol !== "http:" || !["127.0.0.1", "localhost"].includes(target.hostname)
            || target.username || target.password || !target.port) {
            throw new Error("Device Control requires its own loopback UI");
        }
        this.origin = target.origin;
    }

    bindSupervisor(environment: Record<string, string | undefined>): void {
        environment.VROOLI_DESKTOP_RENDERER_KEY = this.key.toString("hex");
    }

    authorize(request: RequestDetails, contents: WindowContents | undefined): void {
        const headers = request.requestHeaders;
        // Before every hop, including redirects, discard any proof supplied by
        // a page or left over from an earlier request.
        for (const key of Object.keys(headers)) {
            if (key.toLowerCase() === rendererProofHeader.toLowerCase()) delete headers[key];
        }
        try {
            if (!this.origin || !contents || contents.isDestroyed() || request.webContentsId !== contents.id
                || !request.frame || request.frame !== contents.mainFrame || request.frame.parent
                || !["xhr", "other", "image", "media"].includes(request.resourceType)) return;
            const target = new URL(request.url);
            const source = new URL(request.frame.url);
            if (target.origin !== this.origin || target.username || target.password || source.origin !== this.origin
                || !["/api/v1/", "/vrooli.device_control.v1.", "/browser_automation_studio.v1."].some(
                    prefix => target.pathname.startsWith(prefix))) return;
            const origin = header(headers, "origin");
            if (header(headers, "sec-fetch-site") !== "same-origin" || (origin !== undefined && origin !== this.origin)
                || (!["GET", "HEAD"].includes(request.method) && origin !== this.origin)) return;
            const timestamp = Date.now().toString();
            const nonce = randomBytes(16).toString("hex");
            const message = [timestamp, nonce, request.method, target.host, target.pathname + target.search].join("\n");
            const signature = createHmac("sha256", this.key).update(message).digest("hex");
            headers[rendererProofHeader] = [timestamp, nonce, signature].join(".");
        } catch {
            // Electron may dispose a frame while an asynchronous request is pending.
        }
    }
}
