import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";
import { reactComponentLibraryViteProfile } from "./scripts/vite-profile-config";

const [plugins, profile] = reactComponentLibraryViteProfile();
export default scenarioViteConfig(plugins, profile);
