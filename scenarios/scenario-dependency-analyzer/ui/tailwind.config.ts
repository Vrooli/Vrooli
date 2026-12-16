import animatePlugin from "tailwindcss-animate";
import profile from "./tailwind.profile.json";
import { scenarioTailwindConfig } from "../../../packages/react-component-library/tooling/scenario-tailwind-preset.mjs";

export default scenarioTailwindConfig(profile, { plugins: [animatePlugin] });
