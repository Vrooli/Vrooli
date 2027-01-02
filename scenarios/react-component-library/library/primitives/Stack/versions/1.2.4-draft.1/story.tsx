import { Stack } from "./Stack";

// Preview contract exports for the governed Stack draft.
// The declarative story contract owns expectations; this module supplies the
// typed specimen seam for versions whose composition is supplied by a harness.
export function Default() {
  return null;
}

export function NamedSection() {
  return (
    <Stack as="section" aria-labelledby="stack-story-title" measure="narrow">
      <h2 id="stack-story-title">Account summary</h2>
      <p>Review the account details before making changes.</p>
    </Stack>
  );
}

// Fixed-height probes isolate the gap from font metrics. Two touching rows
// measure 32px even when the correct data-gap attribute is present.
export function CompactRows() {
  return (
    <Stack gap="2xs" data-testid="compact-stack">
      <div style={{ height: 16, lineHeight: "16px" }}>Workspace</div>
      <div style={{ height: 16, lineHeight: "16px" }}>Recent sessions</div>
    </Stack>
  );
}
