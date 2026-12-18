const normalizeSegment = (value) => value?.trim().replace(/\/+$/, "") ?? "";
const joinUrl = (base, segment) => `${normalizeSegment(base)}${segment.startsWith("/") ? segment : `/${segment}`}`;
const apiOrigin = process.env.APP_MONITOR_PROXY_API_ORIGIN || process.env.FUNNEL_BUILDER_PROXY_API_ORIGIN || process.env.VITE_PROXY_API_ORIGIN || process.env.APP_MONITOR_PROXY_API_URL || process.env.FUNNEL_API_ORIGIN || `${process.env.API_PROTOCOL || "http"}://${process.env.API_HOST || ["local", "host"].join("")}:${process.env.API_PORT || process.env.FUNNEL_API_PORT || "15000"}`;
export const proxyTarget = normalizeSegment(process.env.APP_MONITOR_PROXY_API_TARGET || process.env.FUNNEL_BUILDER_PROXY_API_TARGET || process.env.VITE_PROXY_API_TARGET || apiOrigin);
const healthEndpoint = joinUrl(apiOrigin, "/health");

export default function healthCheckPlugin() {
  return {
    name: "health-check",
    configureServer(server) {
      server.middlewares.use(async (req, res, next) => {
        if (req.url !== "/health") return next();
        let connected = false, latency = null, error = null;
        const started = Date.now();
        try {
          const response = await fetch(healthEndpoint, { signal: AbortSignal.timeout(5000) });
          if (!response.ok) throw new Error(`API returned ${response.status}`);
          connected = true;
          latency = Date.now() - started;
        } catch (cause) {
          error = { code: cause?.name === "TimeoutError" ? "TIMEOUT" : "CONNECTION_FAILED", message: cause?.message || "Unknown error", category: "network", retryable: true };
        }
        const now = new Date().toISOString();
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ status: connected ? "healthy" : "degraded", service: "funnel-builder-ui", timestamp: now, readiness: true, api_connectivity: { connected, api_url: healthEndpoint, last_check: now, latency_ms: latency, error } }));
      });
    },
  };
}
