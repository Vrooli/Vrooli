export function authoringApiProxy(apiPort) {
  const port = String(apiPort ?? "").trim();
  if (!port) return undefined;
  const target = `http://127.0.0.1:${port}`;
  const proxy = { target, changeOrigin: true };
  return {
    "/api": proxy,
    "/health": proxy,
    "/preview": proxy,
    "^/vrooli\\.": proxy,
  };
}
