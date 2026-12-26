// Resolve unpublished components for isolated builds only.
import { fileURLToPath } from "node:url";

// A missing draft should fail explicitly instead of comparing a release to itself.
const button = fileURLToPath(new URL(
  "../../../../react-component-library/library/components/Button/versions/2.2.18-draft.1/Button.tsx", import.meta.url,
));
export const packetDrafts = {
  "@vrooli/react-component-library/Button/2": button,
  "./buttonLabelCompatibility": button,
};

// All fixture bundles run entirely in Chromium. A server/client boundary
// directive has no effect there. Surface every other bundler warning.
export function browserWarning(warning, warn) {
  if (warning.code === "MODULE_LEVEL_DIRECTIVE" && warning.message.includes("use client")) return;
  warn(warning);
}
