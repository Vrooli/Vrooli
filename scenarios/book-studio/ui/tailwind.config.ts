import theme from "./tailwind.theme.json";
import { scenarioTailwindConfig } from "../../../packages/react-component-library/tooling/scenario-tailwind-preset.mjs";

export default scenarioTailwindConfig({ extend: theme, includeLibraryDist: true });
