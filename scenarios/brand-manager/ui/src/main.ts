import { ManualShell } from "./layout/ManualShell";
import { resolveApiBase } from "@vrooli/api-base";
import scripts from "./manual.json";
import "../../../image-tools/core/logo-layers.js";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { strings } from "./consts/strings";
import { i18n } from "./i18n";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";

if (window.parent !== window) initIframeBridgeChild({ appId: "brand-manager" });
const navigation = initSpatialNav();
if (import.meta.hot) import.meta.hot.dispose(() => navigation.dispose());

declare function openLibrary(): Promise<void>;
Object.assign(globalThis, {
  renderNavigation: ManualShell(document.body),
  brandApiBase: resolveApiBase({
    explicitUrl: new URL(".", document.baseURI).href,
  }),
  assetURL: (src: string) => src.replace(/^\/api\//, "api/"),
});

async function start() {
  document.title = i18n.t(strings.app.title);
  const status = document.querySelector("main [role=status]");
  if (status) status.textContent = i18n.t(strings.app.loading);
  await Promise.all(
    scripts.map(
      (name) =>
        new Promise<void>((resolve, reject) => {
          const tag = document.createElement("script");
          tag.async = false;
          tag.src = "./manual/" + name + ".js";
          tag.onload = () => resolve();
          tag.onerror = () => reject(new Error("Could not load " + name));
          document.head.appendChild(tag);
        }),
    ),
  );
  await openLibrary();
}

start().catch((error: unknown) => {
  const main = document.querySelector("main") ?? document.body;
  main.textContent =
    i18n.t(strings.app.error) +
    " " +
    (error instanceof Error ? error.message : String(error)) +
    " ";
  const retry = document.createElement("button");
  retry.className = "btn go";
  retry.textContent = i18n.t(strings.app.retry);
  retry.onclick = () => location.reload();
  main.append(retry);
  document.body.inert = false;
  for (const element of document.querySelectorAll<HTMLElement>("header,.bot"))
    element.inert = true;
  console.error(error);
});

if (
  import.meta.env.DEV &&
  new URLSearchParams(location.search).get("rcl-contract-probe") === "1"
) {
  void Promise.all([
    import("react"),
    import("react-dom/client"),
    import("../dev-probes/RuntimeContractProbe"),
  ]).then(([react, dom, probe]) =>
    dom
      .createRoot(document.body.appendChild(document.createElement("div")))
      .render(react.createElement(probe.RuntimeContractProbe)),
  );
}
