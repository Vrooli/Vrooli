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
