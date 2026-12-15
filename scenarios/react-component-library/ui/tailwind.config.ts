import theme from "./src/theme/tailwind.theme.json";
import profile from "./tailwind.profile.json";
import { scenarioTailwindConfig } from "../../../packages/react-component-library/tooling/scenario-tailwind-preset.mjs";

export default scenarioTailwindConfig({ ...profile, theme: { ...profile.theme, extend: theme } });
