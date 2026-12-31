import { createSaveQueue } from "./features/workspace/saveQueue";
import { saveNotice } from "./features/workspace/saveNotice";
import { createBrandRequest } from "./api/brandRequest";
import { openEditor, loadEditor } from "./layout/startup";
import { ManualShell } from "./layout/ManualShell";
import { resolveApiBase } from "@vrooli/api-base";
import "./styles/base.css";
import "./styles/manual.css";
import "../../../image-tools/core/logo-layers.js";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { strings } from "./consts/strings";
import { i18n } from "./i18n";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";

if (window.parent !== window) initIframeBridgeChild({ appId: "brand-manager" });
const navigation = initSpatialNav();
if (import.meta.hot) import.meta.hot.dispose(() => navigation.dispose());

const brandApiBase = resolveApiBase({
  explicitUrl: new URL(".", document.baseURI).href,
});
const renderNavigation = ManualShell(document.body);
const notice = document.getElementById("save-notice");
if (!notice) throw new Error("Missing workspace status");
const services = {
  renderNavigation,
  createSaveQueue,
  publishSaveStatus: saveNotice(notice),
  brandApiBase,
  brandRequest: createBrandRequest(brandApiBase, window.fetch.bind(window)),
  assetURL: (src: string) => src.replace(/^\/api\//, "api/"),
};

document.title = i18n.t(strings.app.title);
void openEditor(async () => {
  const { startEditor } = await loadEditor(import("virtual:brand-editor"));
  await startEditor(services);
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
