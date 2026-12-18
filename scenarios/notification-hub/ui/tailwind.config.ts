import fileViewerPreset from "@vrooli/file-viewer/tailwind-preset";
import theme from "./tailwind.theme.json";
import profile from "./tailwind.profile.json";
import { scenarioTailwindConfig } from "../../../packages/react-component-library/tooling/scenario-tailwind-preset.mjs";

export default scenarioTailwindConfig({ ...profile, extend: theme }, { presets: [fileViewerPreset] });
