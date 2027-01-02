const RCL_SCENARIO_ID = "react-component-library";
const RCL_PROXY_BASE = `/apps/${RCL_SCENARIO_ID}/proxy`;

interface RouterProxyInfo {
  appId?: string;
  targetScenario?: string;
  primary?: { path?: string | null };
}

function normalizeConfiguredBase(raw: string): string {
  const trimmed = raw.trim().replace(/^\.\//, "/").replace(/\/$/, "");
  return trimmed === "" || trimmed === "." ? "/" : trimmed;
}

/** Resolve React Router's route root for standalone and App Monitor proxy mounts. */
export function resolveRouterBasename(
  pathname: string,
  proxyInfo: RouterProxyInfo | null,
  configuredBase = "./",
): string {
  const appId = proxyInfo?.appId?.trim().toLowerCase();
  const targetScenario = proxyInfo?.targetScenario?.trim().toLowerCase();
  const basePath = proxyInfo?.primary?.path?.trim().replace(/\/+$/, "");
  if (
    appId === RCL_SCENARIO_ID
    && targetScenario === RCL_SCENARIO_ID
    && basePath === RCL_PROXY_BASE
    && (pathname === basePath || pathname.startsWith(`${basePath}/`))
  ) {
    return basePath;
  }

  return normalizeConfiguredBase(configuredBase);
}
