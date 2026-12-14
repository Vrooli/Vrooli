import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";
import { browserAutomationStudioViteProfile } from "./scripts/vite-profile-config";

const [plugins, profile] = browserAutomationStudioViteProfile();
export default scenarioViteConfig(plugins, profile);
