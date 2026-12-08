import { mkdir, writeFile } from "node:fs/promises";
import path from "node:path";
import type { IRuntimeControlClient, RuntimePortsResponse } from "./types";

/** Select the root app's API port from the bundled runtime port inventory. */
export function selectBundledAPIPort(
    services: Record<string, Record<string, number>>,
    uiServiceID: string,
): number | undefined {
    const rootServices = Object.entries(services).filter(([id, ports]) =>
        id !== uiServiceID && !id.includes("--") && (ports.http || ports.api || ports.https));
    const selected = rootServices.find(([id]) => id === "api")
        ?? rootServices.find(([id]) => /api|server|backend/i.test(id))
        ?? rootServices[0];
    const ports = selected?.[1];
    return ports?.http || ports?.api || ports?.https;
}

export async function discoverBundledEndpoints(
    client: Pick<IRuntimeControlClient, "request">,
    config: { uiService: string; uiPortName: string; targetPath: string; appData: string },
) {
    const response = await client.request<RuntimePortsResponse>("/ports");
    const services = typeof response === "string" ? {} : response.services || {};
    const portName = config.uiPortName || "http";
    const rootServiceIDs = Object.keys(services).filter(id => !id.includes("--"));
    const serviceId = config.uiService
        || rootServiceIDs.find(id => /(^|[-_])ui($|[-_])/i.test(id) && Boolean(services[id]?.[portName]))
        || rootServiceIDs.find(id => Boolean(services[id]?.[portName]))
        || rootServiceIDs[0];
    const port = serviceId ? services[serviceId]?.[portName] : undefined;
    if (!serviceId || !port) {
        throw new Error(`Bundled runtime started but did not expose UI port ${portName} for service ${serviceId || "<none>"}`);
    }
    const url = `http://127.0.0.1:${port}/`;
    const apiPort = selectBundledAPIPort(services, serviceId);
    const apiURL = apiPort ? `http://127.0.0.1:${apiPort}` : undefined;
    if (config.targetPath) {
        if (!apiURL) throw new Error("Bundled runtime started but did not expose a private API port");
        await mkdir(path.dirname(config.targetPath), { recursive: true });
        await writeFile(config.targetPath, JSON.stringify({
            renderer_url: url,
            api_url: apiURL,
            isolation: {
                state_root: config.appData,
                socket_path: path.join(config.appData, "runtime", "control.sock"),
                database_path: path.join(config.appData, "storage"),
                adopted_session_count: 0,
                source: "bundled_runtime",
            },
        }), "utf-8");
    }
    return { serviceId, portName, port, url, apiURL };
}
