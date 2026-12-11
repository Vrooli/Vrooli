import fileViewerPreset from "@vrooli/file-viewer/tailwind-preset";
import profile from "./tailwind.profile.json";
import { scenarioTailwindConfig } from "../../../packages/react-component-library/tooling/scenario-tailwind-preset.mjs";

export default scenarioTailwindConfig(profile, { presets: [fileViewerPreset] });
