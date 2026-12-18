import { fetchRuntimeConfig } from "@vrooli/api-base";

// Resolve on demand so a lifecycle port change doesn't require a new bundle.
export async function resolveLocalUiUrl(path: string): Promise<string | undefined> {
  const config = await fetchRuntimeConfig({ endpoint: "/config" });
  const port = config?.uiPort;
  if (config?.service !== "web-console" || !port || !/^[1-9]\d{0,4}$/.test(port) ||
      Number(port) > 65535) return;
  const origin = `http://localhost:${port}`;
  const url = new URL(path, origin);
  if (url.origin === new URL(origin).origin) return url.href;
}
