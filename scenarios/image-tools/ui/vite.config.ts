import en from "./src/i18n/locales/en.json";
import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen(), {
  name: "product-title",
  transformIndexHtml: (html:string) => html.split("__PRODUCT_NAME__").join(en.app.title),
}], {
  test: { minWorkers: 1, maxWorkers: 4, server: { deps: { inline: [/@vrooli\/api-base/] } } },
  coverageExclude: ["src/**/mocks/**"],
});
